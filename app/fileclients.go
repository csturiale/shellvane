package app

import (
	"context"
	"encoding/json"
	"log"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/csturiale/shellvane/core/audit"
	"github.com/csturiale/shellvane/core/errs"
	"github.com/csturiale/shellvane/core/files"
	"github.com/csturiale/shellvane/core/hosts"
)

// Events of the file clients service.
const (
	// EventFileClientRequest asks the user to let an app open a host's
	// files (FileClientRequest).
	EventFileClientRequest = "fileclient:request"
	// EventFileClientClosed tells that a request was answered or expired (its ID).
	EventFileClientClosed = "fileclient:closed"
)

// Error codes of the file clients service.
const (
	ErrFileClientBadRequest   errs.Code = "fileClients.badRequest"
	ErrFileClientHostNotFound errs.Code = "fileClients.hostNotFound"
	ErrFileClientDenied       errs.Code = "fileClients.denied"
	ErrFileClientTimeout      errs.Code = "fileClients.timeout"
	ErrFileClientNotYours     errs.Code = "fileClients.notYours"
)

// fileClientApproval is how long a request waits for the user.
const fileClientApproval = 2 * time.Minute

// HostSummary is a saved host as other programs see it ("shellvane-cli
// list --json" and file managers): no settings, no credentials.
type HostSummary struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Group   string `json:"group"`   // group path, e.g. "shop/shop-prd"
	Address string `json:"address"` // user@host:port, the port only when not 22
}

// HostSummaries lists the saved hosts, sorted by group path and name.
func HostSummaries(ctx context.Context, repo *hosts.Repo) ([]HostSummary, error) {
	inv, err := repo.List(ctx)
	if err != nil {
		return nil, err
	}
	groups := map[string]hosts.Group{}
	for _, g := range inv.Groups {
		groups[g.ID] = g
	}
	path := func(id string) string {
		var parts []string
		for seen := 0; id != "" && seen < 64; seen++ {
			g := groups[id]
			parts = append([]string{g.Name}, parts...)
			id = g.ParentID
		}
		return strings.Join(parts, "/")
	}
	out := []HostSummary{}
	for _, h := range inv.Hosts {
		res, err := repo.Resolve(ctx, h)
		if err != nil {
			return nil, err
		}
		addr := h.Hostname
		if p := res.Settings.Port; p != nil && *p != 22 {
			addr += ":" + strconv.Itoa(*p)
		}
		if u := res.Settings.User; u != nil && *u != "" {
			addr = *u + "@" + addr
		}
		out = append(out, HostSummary{ID: h.ID, Name: h.Name, Group: path(h.GroupID), Address: addr})
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i].Group+"/"+out[i].Name), strings.ToLower(out[j].Group+"/"+out[j].Name)
		return a < b
	})
	return out, nil
}

// FileClientRequest is an app asking to open a host's files, shown for approval.
type FileClientRequest struct {
	ID      string `json:"id"`
	Client  string `json:"client"` // the app's name, as it gave it
	HostID  string `json:"hostId"`
	Host    string `json:"host"`
	Group   string `json:"group"`
	Address string `json:"address"`
	// Expires is when the request is denied unanswered (RFC 3339).
	Expires string `json:"expires"`
}

type pendingFileClient struct {
	req    FileClientRequest
	answer chan bool
}

// fileProvider is what FilesService offers to file clients.
type fileProvider interface {
	Connect(ctx context.Context, hostID string) (RemoteFSInfo, error)
	Disconnect(id string)
	Home(fsID string) (string, error)
	List(fsID, dir string) ([]files.Entry, error)
	Mkdir(fsID, path string) error
	Rename(fsID, oldPath, newPath string) error
	Remove(fsID, path string) error
	Preview(fsID, path string) (files.Preview, error)
	Transfer(fromID, src, toID, dstDir string, opts files.Options) (string, error)
	CancelTransfer(id string)
	Transfers() []TransferStatus
}

type clientFS struct {
	client string
	host   string
}

// FileClientService lets other apps on this computer, such as a file
// manager, browse the files of saved hosts through Shellvane's own
// connections (docs/adr/0008-file-clients.md). The first time an app opens a
// host, the user is asked; the answer holds until Shellvane quits. Apps never
// see credentials, and only reach the file systems they opened.
type FileClientService struct {
	hosts *hosts.Repo
	files fileProvider
	audit *audit.Log
	emit  Emitter

	mu      sync.Mutex
	granted map[string]bool // client + "\x00" + host ID
	owned   map[string]clientFS
	jobs    map[string]string // transfer ID → client
	pending map[string]*pendingFileClient
}

// NewFileClientService returns a service serving files through fs.
func NewFileClientService(h *hosts.Repo, fs *FilesService, log *audit.Log, emit Emitter) *FileClientService {
	s := &FileClientService{hosts: h, audit: log, emit: emit}
	if fs != nil {
		s.files = fs
	}
	s.reset()
	return s
}

func (s *FileClientService) reset() {
	s.granted = map[string]bool{}
	s.owned = map[string]clientFS{}
	s.jobs = map[string]string{}
	s.pending = map[string]*pendingFileClient{}
}

// Pending returns the requests waiting for an answer (a reloaded window).
func (s *FileClientService) Pending() []FileClientRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []FileClientRequest{}
	for _, p := range s.pending {
		out = append(out, p.req)
	}
	return out
}

// Answer allows or denies a request; an unknown or closed one is ignored.
func (s *FileClientService) Answer(id string, allow bool) {
	s.mu.Lock()
	p := s.pending[id]
	s.mu.Unlock()
	if p == nil {
		return
	}
	select {
	case p.answer <- allow:
	default: // already answered
	}
}

// FileClientHandler answers the file requests relayed by the control
// channel (Control.Files); a package function, so the UI gets no binding.
func FileClientHandler(s *FileClientService) func(ctx context.Context, client, op string, args json.RawMessage) (json.RawMessage, error) {
	return s.call
}

// fileClientArgs are the fields of every operation; each uses some.
type fileClientArgs struct {
	Host     string `json:"host"` // connect: name or ID
	FS       string `json:"fs"`   // a file system ID, or "local" for transfers
	Path     string `json:"path"`
	To       string `json:"to"`   // rename: the new path; transfer: the destination file system
	Dest     string `json:"dest"` // transfer: the destination folder
	Conflict string `json:"conflict"`
	ID       string `json:"id"` // cancel: a transfer ID
}

func (s *FileClientService) call(ctx context.Context, client, op string, raw json.RawMessage) (json.RawMessage, error) {
	client = strings.TrimSpace(client)
	if client == "" || len(client) > 64 {
		return nil, errs.New(ErrFileClientBadRequest, errs.Params{"field": "client"})
	}
	var a fileClientArgs
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, errs.Wrap(err, ErrFileClientBadRequest, nil)
		}
	}
	var out any
	var err error
	switch op {
	case "hosts":
		out, err = HostSummaries(ctx, s.hosts)
	case "connect":
		out, err = s.connect(ctx, client, a.Host)
	case "disconnect":
		if err = s.mine(client, a.FS); err == nil {
			s.files.Disconnect(a.FS)
			s.mu.Lock()
			delete(s.owned, a.FS)
			s.mu.Unlock()
		}
	case "home":
		if err = s.mine(client, a.FS); err == nil {
			out, err = s.files.Home(a.FS)
		}
	case "list":
		if err = s.mine(client, a.FS); err == nil {
			out, err = s.files.List(a.FS, a.Path)
		}
	case "preview":
		if err = s.mine(client, a.FS); err == nil {
			out, err = s.files.Preview(a.FS, a.Path)
		}
	case "mkdir":
		if err = s.mine(client, a.FS); err == nil {
			err = s.files.Mkdir(a.FS, a.Path)
			s.record("files.client.mkdir", a.FS, client, a.Path, err)
		}
	case "rename":
		if err = s.mine(client, a.FS); err == nil {
			err = s.files.Rename(a.FS, a.Path, a.To)
			s.record("files.client.rename", a.FS, client, a.Path+" → "+a.To, err)
		}
	case "remove":
		if err = s.mine(client, a.FS); err == nil {
			err = s.files.Remove(a.FS, a.Path)
			s.record("files.client.remove", a.FS, client, a.Path, err)
		}
	case "transfer":
		out, err = s.transfer(client, a)
	case "transfers":
		out = s.transfers(client)
	case "cancel":
		s.mu.Lock()
		yours := s.jobs[a.ID] == client
		s.mu.Unlock()
		if !yours {
			err = errs.New(ErrFileClientNotYours, nil)
		} else {
			s.files.CancelTransfer(a.ID)
		}
	default:
		err = errs.New(ErrFileClientBadRequest, errs.Params{"op": op})
	}
	if err != nil {
		return nil, err
	}
	if out == nil {
		return json.RawMessage("null"), nil
	}
	return json.Marshal(out)
}

// mine checks that the client opened fsID.
func (s *FileClientService) mine(client, fsID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if o, ok := s.owned[fsID]; ok && o.client == client {
		return nil
	}
	return errs.New(ErrFileClientNotYours, nil)
}

func (s *FileClientService) connect(ctx context.Context, client, target string) (RemoteFSInfo, error) {
	target = strings.TrimSpace(target)
	if target == "" {
		return RemoteFSInfo{}, errs.New(ErrFileClientBadRequest, errs.Params{"field": "host"})
	}
	list, err := HostSummaries(ctx, s.hosts)
	if err != nil {
		return RemoteFSInfo{}, err
	}
	var host *HostSummary
	for i, h := range list {
		if h.ID == target || strings.EqualFold(h.Name, target) {
			host = &list[i]
			break
		}
	}
	if host == nil {
		return RemoteFSInfo{}, errs.New(ErrFileClientHostNotFound, errs.Params{"host": target})
	}
	key := client + "\x00" + host.ID
	s.mu.Lock()
	allowed := s.granted[key]
	s.mu.Unlock()
	if !allowed {
		if err := s.ask(ctx, client, *host); err != nil {
			return RemoteFSInfo{}, err
		}
		s.mu.Lock()
		s.granted[key] = true
		s.mu.Unlock()
	}
	info, err := s.files.Connect(ctx, host.ID)
	if err != nil {
		return RemoteFSInfo{}, err
	}
	s.mu.Lock()
	s.owned[info.ID] = clientFS{client: client, host: host.Name}
	s.mu.Unlock()
	return info, nil
}

// ask waits for the user to allow client on host.
func (s *FileClientService) ask(ctx context.Context, client string, host HostSummary) error {
	p := &pendingFileClient{answer: make(chan bool, 1), req: FileClientRequest{
		ID: uuid.NewString(), Client: client, HostID: host.ID, Host: host.Name, Group: host.Group,
		Address: host.Address, Expires: time.Now().Add(fileClientApproval).UTC().Format(time.RFC3339),
	}}
	s.mu.Lock()
	s.pending[p.req.ID] = p
	s.mu.Unlock()
	s.emit(EventFileClientRequest, p.req)
	timer := time.NewTimer(fileClientApproval)
	allow, expired := false, false
	select {
	case allow = <-p.answer:
	case <-timer.C:
		expired = true
	case <-ctx.Done():
	}
	timer.Stop()
	s.mu.Lock()
	delete(s.pending, p.req.ID)
	s.mu.Unlock()
	s.emit(EventFileClientClosed, p.req.ID)
	switch {
	case allow:
		s.recordHost("files.client.allowed", host.Name, client, "")
		return nil
	case expired:
		s.recordHost("files.client.denied", host.Name, client, "not answered")
		return errs.New(ErrFileClientTimeout, nil)
	default:
		s.recordHost("files.client.denied", host.Name, client, "")
		return errs.New(ErrFileClientDenied, nil)
	}
}

func (s *FileClientService) transfer(client string, a fileClientArgs) (map[string]string, error) {
	if a.FS == LocalFS && a.To == LocalFS {
		return nil, errs.New(ErrFileClientBadRequest, errs.Params{"field": "to"})
	}
	for _, id := range []string{a.FS, a.To} {
		if id == LocalFS {
			continue
		}
		if err := s.mine(client, id); err != nil {
			return nil, err
		}
	}
	switch a.Conflict {
	case "", files.ConflictOverwrite, files.ConflictSkip, files.ConflictRename, files.ConflictNewer, files.ConflictResume:
	default:
		return nil, errs.New(ErrFileClientBadRequest, errs.Params{"field": "conflict"})
	}
	id, err := s.files.Transfer(a.FS, a.Path, a.To, a.Dest, files.Options{Conflict: a.Conflict})
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.jobs[id] = client
	s.mu.Unlock()
	fsID := a.To
	if fsID == LocalFS {
		fsID = a.FS
	}
	s.record("files.client.transfer", fsID, client, a.Path+" → "+a.Dest, nil)
	return map[string]string{"id": id}, nil
}

// transfers lists the client's transfers.
func (s *FileClientService) transfers(client string) []TransferStatus {
	out := []TransferStatus{}
	all := s.files.Transfers()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range all {
		if s.jobs[t.ID] == client {
			out = append(out, t)
		}
	}
	return out
}

// record logs a change made by a client on a file system it opened.
func (s *FileClientService) record(kind, fsID, client, detail string, err error) {
	s.mu.Lock()
	host := s.owned[fsID].host
	s.mu.Unlock()
	if err != nil {
		detail = "failed: " + detail
	}
	s.recordHost(kind, host, client, detail)
}

func (s *FileClientService) recordHost(kind, host, client, detail string) {
	if s.audit == nil {
		return
	}
	if err := s.audit.Add(context.Background(), kind, host, client, detail); err != nil {
		log.Printf("audit: %v", err)
	}
}
