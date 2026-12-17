package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/csturiale/shellvane/core/automation"
	"github.com/csturiale/shellvane/core/errs"
	"github.com/csturiale/shellvane/core/guard"
	"github.com/csturiale/shellvane/core/kube"
	"github.com/csturiale/shellvane/core/localshell"
	"github.com/csturiale/shellvane/core/netproxy"
	"github.com/csturiale/shellvane/core/shellenv"
	"github.com/csturiale/shellvane/core/sshengine"
)

// ErrNoLocalShell reports that no shell was found on this computer.
const ErrNoLocalShell errs.Code = "local.noShell"

// kubectlTimeout bounds kubectl calls (listing contexts, reading one).
const kubectlTimeout = 20 * time.Second

// terminalProcess is what a pane talks to: an SSH shell or a local one.
type terminalProcess interface {
	io.ReadWriter
	Resize(cols, rows int) error
	Wait() int
	Close() error
}

// KubeInfo is a pane's kubectl context. Live means it can be switched
// without reopening the pane.
type KubeInfo struct {
	Context   string `json:"context"`
	Namespace string `json:"namespace"`
	Live      bool   `json:"live"`
}

// kubeState is the pane's kubectl file: a path for local shells, a name
// under ~/.kube/shellvane on servers.
type kubeState struct {
	name string // remote
	file string // local
	sel  kube.Selection
}

// LocalOptions describe a local terminal.
type LocalOptions struct {
	// Program is a Programs ID; "" is the first one (the login shell).
	Program string `json:"program"`
	// Dir is the starting directory; "" is the home directory.
	Dir string `json:"dir"`
	// Persist names the pane (its kubectl file).
	Persist string          `json:"persist"`
	Kube    *kube.Selection `json:"kube,omitempty"`
	// Script is typed after the shell starts (e.g. a login command).
	Script []string `json:"script,omitempty"`
	// Gcloud is a gcloud profile: the shell's gcloud (and kubectl's GKE
	// plugin) use its configuration folder; "" is gcloud's own.
	Gcloud string `json:"gcloud,omitempty"`
	// Browser is how the tools of the shell that open a browser (gcloud,
	// az, aws sso) open it: which browser, a private window (BROWSER).
	Browser *BrowserChoice `json:"browser,omitempty"`
	// OpenLinks opens the sign-in links the terminal prints (OAuth,
	// device code, SAML) in that browser, for tools that do not read
	// BROWSER (e.g. with their --no-browser option).
	OpenLinks bool `json:"openLinks,omitempty"`
	// App is the app that asked for the pane (a file manager): it can
	// move the pane to its folder later (followFolder).
	App string `json:"app,omitempty"`

	// program runs instead of a shell (Mosh); env is added to it.
	program *localshell.Program
	env     []string
}

// EnableLocal sets where local panes keep their kubectl files. It is not a
// method so that Wails does not expose it as a binding.
func EnableLocal(s *SessionService, dataDir string) {
	s.dataDir = dataDir
}

// RemoveStaleKubeFiles deletes the kubectl files that panes and port
// forwards left in dataDir/kube when the app did not close them (a crash,
// a forced quit). It runs when the services start (KubeForwardService's
// ServiceStartup): in the one running instance (a second launch exits
// before), before any window, pane or forward opens; those restored write
// theirs again. Only files Shellvane wrote (their first line says so) are
// removed.
func RemoveStaleKubeFiles(dataDir string) {
	dir := filepath.Join(dataDir, "kube")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		data, err := os.ReadFile(path)
		if err == nil && strings.HasPrefix(string(data), kube.OverlayHeader) {
			os.Remove(path)
		}
	}
}

// LocalShells lists the shells of this computer.
func (s *SessionService) LocalShells() []localshell.Program {
	list := localshell.Programs()
	if list == nil {
		list = []localshell.Program{}
	}
	return list
}

// OpenLocal starts a shell of this computer. Every local pane gets its own
// KUBECONFIG file, so its kubectl context can be switched at any time.
func (s *SessionService) OpenLocal(ctx context.Context, cols, rows int, opts LocalOptions) (SessionInfo, error) {
	programs := localshell.Programs()
	if len(programs) == 0 {
		return SessionInfo{}, errs.New(ErrNoLocalShell, nil)
	}
	program := programs[0]
	for _, p := range programs {
		if p.ID == opts.Program {
			program = p
		}
	}
	if opts.program != nil {
		program = *opts.program
	}
	name := opts.Persist
	if name == "" {
		name = uuid.NewString()
	}
	sel := kube.Selection{}
	if opts.Kube != nil {
		sel = *opts.Kube
	}
	file := filepath.Join(s.kubeDir(), kube.SafeName(name)+".yaml")
	env := append([]string(nil), opts.env...)
	if dir, err := gcloudDir(s.dataDir, opts.Gcloud); err != nil {
		return SessionInfo{}, err
	} else if dir != "" {
		env = append(env, "CLOUDSDK_CONFIG="+dir)
	}
	if opts.Browser != nil {
		if b := browserEnv(*opts.Browser); b != "" {
			env = append(env, "BROWSER="+b)
		}
	}
	if file = s.ensureLocalKube(ctx, file, sel); file != "" {
		env = append(env, "KUBECONFIG="+kube.Env(file, kube.Original()))
	}

	sessCtx, cancel := context.WithCancel(context.Background())
	sess := &session{id: uuid.NewString(), ctx: sessCtx, cancel: cancel, ready: make(chan struct{}), flow: newFlowGate(),
		cols: cols, rows: rows, local: true, kube: kubeState{file: file, sel: sel}, gcloud: opts.Gcloud, capture: &capture{name: program.Name},
		app: opts.App, program: program}
	highlights, active := splitRules(s.loadRules(ctx, resolvedHost{}))
	sess.auto = &automationState{
		host:      program.Name,
		matcher:   automation.NewMatcher(active),
		responses: map[string][]time.Time{},
		watchers:  map[int]func([]byte){},
	}
	if opts.OpenLinks {
		choice := BrowserChoice{}
		if opts.Browser != nil {
			choice = *opts.Browser
		}
		sess.auto.watch(newLinkWatcher(func(link string) { openLink(choice, link) }).feed)
	}
	s.mu.Lock()
	s.sessions[sess.id] = sess
	if opts.App != "" {
		if s.appTerminals == nil {
			s.appTerminals = map[string]string{}
		}
		s.appTerminals[opts.App] = sess.id
	}
	s.mu.Unlock()

	s.emit(EventSessionState, SessionState{ID: sess.id, State: StateConnecting})
	go func() {
		defer guard.Recover("local terminal")
		defer close(sess.ready)
		sh, err := localshell.Start(localshell.Options{Program: program, Dir: opts.Dir, Env: env, Cols: cols, Rows: rows})
		if err != nil {
			sess.err = err
			p := errs.ToPayload(err)
			s.emit(EventSessionState, SessionState{ID: sess.id, State: StateFailed, Error: &p})
			s.forget(sess.id)
			return
		}
		sess.shell = sh
		s.emit(EventSessionState, SessionState{ID: sess.id, State: StateConnected})
		if len(opts.Script) > 0 {
			go s.runScript(sess, opts.Script)
		}
	}()

	host, _ := os.Hostname()
	who := "me"
	if u, err := user.Current(); err == nil {
		who = filepath.Base(u.Username) // Windows: DOMAIN\user
	}
	info := SessionInfo{
		ID: sess.id, Title: program.Name, Target: sshengine.Target{User: who, Host: host},
		Group: []string{}, Via: []string{}, Highlights: highlights, Local: true,
	}
	if file != "" {
		info.Kube = &KubeInfo{Context: sel.Context, Namespace: sel.Namespace, Live: true}
	}
	return info, nil
}

// KubeContexts lists the kubectl contexts where the pane runs: this
// computer or the server.
func (s *SessionService) KubeContexts(ctx context.Context, id string) ([]string, error) {
	sess, err := s.get(id)
	if err != nil {
		return nil, err
	}
	out, err := s.kubectl(ctx, sess, "config", "get-contexts", "-o", "name")
	if err != nil {
		return nil, err
	}
	return kube.ParseContexts(out), nil
}

// SetKube switches the pane's kubectl context and namespace by rewriting
// its file; programs started afterwards use the new context.
func (s *SessionService) SetKube(ctx context.Context, id string, sel kube.Selection) error {
	sess, err := s.get(id)
	if err != nil {
		return err
	}
	switch {
	case sess.local && sess.kube.file != "":
		err = s.writeLocalKube(ctx, sess.kube.file, sel)
	case !sess.local && sess.kube.name != "" && sess.client != nil:
		_, err = runRemote(ctx, sess, kube.RemoteWrite(sess.kube.name, sel))
	default:
		return errs.New(kube.ErrOverlayDisabled, nil)
	}
	if err == nil {
		s.withSession(id, func(sess *session) { sess.kube.sel = sel })
	}
	return err
}

func (s *SessionService) kubeDir() string {
	dir := s.dataDir
	if dir == "" {
		dir, _ = os.UserConfigDir()
		dir = filepath.Join(dir, "Shellvane")
	}
	return filepath.Join(dir, "kube")
}

// ensureLocalKube writes a local pane's file and returns it, "" when no
// file can be written at all. The pane always gets its own file, even
// when the full one cannot be written yet (at startup kubectl or its PATH
// may not be ready, the context may come with the environment's login):
// a later SetKube rewrites it, which a pane started without it could
// never take.
func (s *SessionService) ensureLocalKube(ctx context.Context, file string, sel kube.Selection) string {
	err := s.writeLocalKube(ctx, file, sel)
	if err == nil {
		return file
	}
	log.Printf("local kube overlay %s: %v (context only for now)", filepath.Base(file), err)
	if os.MkdirAll(filepath.Dir(file), 0o700) != nil || os.WriteFile(file, kube.Overlay(kube.Selection{Context: sel.Context}, kube.ContextDef{}), 0o600) != nil {
		return ""
	}
	return file
}

// CheckKube asks the cluster of a local pane for its version through the
// pane's own kubeconfig (its context, namespace and the environment's
// route): an environment checks that a restored terminal reaches it.
func (s *SessionService) CheckKube(ctx context.Context, id string) error {
	sess, err := s.get(id)
	if err != nil {
		return err
	}
	if !sess.local || sess.kube.file == "" {
		return errs.New(kube.ErrOverlayDisabled, nil)
	}
	shellenv.Wait(ctx)
	ctx, cancel := context.WithTimeout(ctx, kubectlTimeout)
	defer cancel()
	kubeconfig := kube.Env(sess.kube.file, kube.Original())
	env := append(append(os.Environ(), netproxy.ChildEnv()...), "KUBECONFIG="+kubeconfig)
	if dir, err := gcloudDir(s.dataDir, sess.gcloud); err == nil && dir != "" {
		env = append(env, "CLOUDSDK_CONFIG="+dir)
	}
	cmd := exec.CommandContext(ctx, "kubectl", "get", "--raw", "/version", "--request-timeout=10s")
	cmd.Env = env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return errs.Wrap(err, kube.ErrNotInstalled, nil)
		}
		detail := orString(lastLine(stderr.String()), err.Error())
		// kubectl without a usable context falls back to localhost:8080:
		// say which context is missing and which ones the files have.
		if strings.Contains(detail, "localhost:8080") {
			if missing := missingContext(ctx, env, sess.kube.sel.Context, kubeconfig); missing != nil {
				return missing
			}
		}
		return errs.Wrap(err, kube.ErrKubectl, errs.Params{"detail": detail})
	}
	return nil
}

// missingContext tells why kubectl has no cluster: the pane's context is
// not in the kubeconfig files it reads (nil when it is).
func missingContext(ctx context.Context, env []string, want, kubeconfig string) error {
	cmd := exec.CommandContext(ctx, "kubectl", "config", "get-contexts", "-o", "name")
	cmd.Env = env
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	var names []string
	for _, n := range strings.Fields(string(out)) {
		if n == want {
			return nil
		}
		names = append(names, n)
	}
	sort.Strings(names)
	available := strings.Join(names, ", ")
	if available == "" {
		available = "—"
	}
	files := strings.Join(filepath.SplitList(kubeconfig)[1:], ", ") // the pane's own file is first
	if files == "" {
		files = "~/.kube/config"
	}
	return errs.New(kube.ErrContextMissing, errs.Params{"context": orString(want, "—"), "files": files, "available": available})
}

// writeLocalKube writes a local pane's file; a namespace needs the
// context's cluster and user from the user's kubeconfig.
func (s *SessionService) writeLocalKube(ctx context.Context, file string, sel kube.Selection) error {
	var def kube.ContextDef
	if (sel.Namespace != "" || sel.Route != nil) && sel.Context != "" {
		var err error
		def, err = kube.Lookup(ctx, localKubectl, sel.Context)
		if err == nil && sel.Route != nil {
			def, err = kube.LookupCluster(ctx, localKubectl, def)
		}
		if err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	return os.WriteFile(file, kube.Overlay(sel, def), 0o600)
}

// kubectl runs kubectl where the session runs, with the user's own
// kubeconfig (never the pane's file).
func (s *SessionService) kubectl(ctx context.Context, sess *session, args ...string) ([]byte, error) {
	if sess.local {
		return localKubectl(ctx, args...)
	}
	if sess.client == nil {
		return nil, errs.New(ErrSessionNotFound, errs.Params{"id": sess.id})
	}
	cmd := "kubectl"
	for _, a := range args {
		cmd += " " + kube.ShellQuote(a)
	}
	return runRemote(ctx, sess, `KUBECONFIG="${KUBECONFIG:-$HOME/.kube/config}" `+cmd)
}

func localKubectl(ctx context.Context, args ...string) ([]byte, error) {
	// At startup, restored panes ask before the login shell's PATH (where
	// kubectl usually is) has been read.
	shellenv.Wait(ctx)
	ctx, cancel := context.WithTimeout(ctx, kubectlTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "kubectl", args...)
	cmd.Env = append(append(os.Environ(), netproxy.ChildEnv()...), "KUBECONFIG="+kube.Original())
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, errs.Wrap(err, kube.ErrNotInstalled, nil)
		}
		detail := firstLine(stderr.String())
		if detail == "" {
			detail = err.Error()
		}
		return nil, errs.Wrap(err, kube.ErrKubectl, errs.Params{"detail": detail})
	}
	return out, nil
}

// runRemote runs a command on the session's server, on its own channel.
func runRemote(ctx context.Context, sess *session, command string) ([]byte, error) {
	ch, err := sess.client.NewSession()
	if err != nil {
		return nil, errs.Wrap(err, kube.ErrKubectl, nil)
	}
	defer ch.Close()
	var stdout, stderr bytes.Buffer
	ch.Stdout, ch.Stderr = &stdout, &stderr
	done := make(chan error, 1)
	go func() { done <- ch.Run(command) }()
	select {
	case err = <-done:
	case <-time.After(kubectlTimeout):
		err = context.DeadlineExceeded
	case <-ctx.Done():
		err = ctx.Err()
	}
	if err != nil {
		detail := firstLine(stderr.String())
		if notFound(detail) {
			return nil, errs.Wrap(err, kube.ErrNotInstalled, nil)
		}
		return nil, errs.Wrap(err, kube.ErrKubectl, errs.Params{"detail": detail})
	}
	return stdout.Bytes(), nil
}

// notFound recognizes a shell's "command not found" for kubectl.
func notFound(detail string) bool {
	d := strings.ToLower(detail)
	return strings.Contains(d, "kubectl") && (strings.Contains(d, "not found") || strings.Contains(d, "no such file"))
}

func firstLine(s string) string {
	s = string(bytes.TrimSpace([]byte(s)))
	if i := bytes.IndexByte([]byte(s), '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}

// withSession changes a session under the service lock.
func (s *SessionService) withSession(id string, fn func(*session)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sess, ok := s.sessions[id]; ok {
		fn(sess)
	}
}
