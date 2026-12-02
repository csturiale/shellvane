// Package environments stores environments: everything needed to work on
// a system (cloud login, jump host, commands, tunnels, kubectl contexts,
// layout), started in order with one click.
package environments

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"gopkg.in/yaml.v3"

	"github.com/csturiale/shellvane/core/errs"
	"github.com/csturiale/shellvane/core/plugins"
)

// Error codes returned by this package.
const (
	ErrNameRequired errs.Code = "environments.nameRequired"
	ErrNotFound     errs.Code = "environments.notFound"
	ErrDuplicate    errs.Code = "environments.duplicate"
	ErrInvalid      errs.Code = "environments.invalid"
)

// Variable is asked when the environment starts; {{name}} is replaced in
// every command.
type Variable struct {
	Name    string   `json:"name" yaml:"name"`
	Default string   `json:"default" yaml:"default,omitempty"`
	Choices []string `json:"choices" yaml:"choices,omitempty"`
	// Personal values belong to each person (a sign-in email, a vault
	// user): asked once and remembered on that computer, never stored in
	// the environment, so exports and team shares carry only the name.
	Personal bool `json:"personal,omitempty" yaml:"personal,omitempty"`
}

// LocalLogin checks a login on this computer and logs in when the check
// fails, e.g. `gcloud auth print-access-token` / `gcloud auth login`.
type LocalLogin struct {
	Check string `json:"check" yaml:"check,omitempty"`
	Login string `json:"login" yaml:"login,omitempty"`
	// Prepare runs on this computer once logged in, without a terminal,
	// e.g. `gcloud container clusters get-credentials …` so that the
	// kubectl context exists locally.
	Prepare string `json:"prepare" yaml:"prepare,omitempty"`
	// Secret is a password copied to the clipboard just before the login
	// command runs, to paste in the sign-in page it opens.
	Secret LoginSecret `json:"secret,omitempty" yaml:"secret,omitempty"`
	// PrivateBrowser opens the sign-in page of the login in a private
	// (incognito) window, so a session already open in the browser does
	// not sign in with another account.
	PrivateBrowser bool `json:"privateBrowser,omitempty" yaml:"privateBrowser,omitempty"`
	// Browser opens the sign-in page in this browser ("chrome", "edge",
	// "brave", "chromium", "firefox", "safari"); "" uses the one chosen in
	// the settings.
	Browser string `json:"browser,omitempty" yaml:"browser,omitempty"`
	// OpenLinks opens the sign-in links printed in the login terminal in
	// that browser, for tools that do not open it themselves (e.g. with
	// --no-browser or --no-launch-browser).
	OpenLinks bool `json:"openLinks,omitempty" yaml:"openLinks,omitempty"`
}

// LoginSecret names an account of a credential plugin (CyberArk, Conjur…):
// its password is read when the login runs, never stored. {{variables}}
// apply to Address, User and Safe.
type LoginSecret struct {
	// Source is the plugin configuration's ID (its name in exports).
	Source  string `json:"source" yaml:"source,omitempty"`
	Address string `json:"address" yaml:"address,omitempty"`
	User    string `json:"user" yaml:"user,omitempty"`
	// Safe replaces the configuration's safe or folder when set.
	Safe string `json:"safe" yaml:"safe,omitempty"`
	// Requires, in exports only, is the plugin configuration Source names
	// with its shareable settings, for a computer that has none to set it up.
	Requires *plugins.Requirement `json:"-" yaml:"requires,omitempty"`
}

// Remote is the jump host and what runs there.
type Remote struct {
	HostID string `json:"hostId" yaml:"host,omitempty"`
	// Terminal opens a pane; without it the connection serves the tunnels.
	Terminal bool `json:"terminal" yaml:"terminal"`
	// Script runs after the host's own startup script.
	Script        []string `json:"script" yaml:"script,omitempty"`
	KubeContext   string   `json:"kubeContext" yaml:"kubeContext,omitempty"`
	KubeNamespace string   `json:"kubeNamespace" yaml:"kubeNamespace,omitempty"`
}

// LocalKube opens local terminals whose kubectl context reaches the
// cluster through a tunnel of the environment.
type LocalKube struct {
	Context   string `json:"context" yaml:"context,omitempty"`
	Namespace string `json:"namespace" yaml:"namespace,omitempty"`
	// TunnelID is a dynamic (SOCKS) tunnel used as proxy-url, or a local
	// forward to the API server that replaces its address.
	TunnelID string `json:"tunnelId" yaml:"tunnel,omitempty"`
	// Terminals is how many local panes to open (0 = none).
	Terminals int `json:"terminals" yaml:"terminals"`
}

// Environment is a saved environment.
type Environment struct {
	ID          string     `json:"id" yaml:"-"`
	Name        string     `json:"name" yaml:"name"`
	Description string     `json:"description" yaml:"description,omitempty"`
	Variables   []Variable `json:"variables" yaml:"variables,omitempty"`
	Login       LocalLogin `json:"login" yaml:"login,omitempty"`
	Remote      Remote     `json:"remote" yaml:"remote,omitempty"`
	TunnelIDs   []string   `json:"tunnelIds" yaml:"tunnels,omitempty"`
	LocalKube   LocalKube  `json:"localKube" yaml:"localKube,omitempty"`
	// WorkspaceID opens a saved workspace at the end.
	WorkspaceID string `json:"workspaceId" yaml:"workspace,omitempty"`
	// Gcloud is the gcloud profile of the environment: its login checks,
	// commands and local terminals use their own gcloud configuration
	// folder (account, project, application default credentials), so
	// environments can use different Google accounts at the same time.
	// Environments with the same profile share it; "" is gcloud's own.
	Gcloud string `json:"gcloud,omitempty" yaml:"gcloud,omitempty"`
	// Missing are the references an import or a team share named and this
	// computer has nothing for: the environment says so when it starts,
	// instead of going on without them (and exports them again by name).
	Missing []MissingRef `json:"missing,omitempty" yaml:"-"`
}

// MissingRef is a host, tunnel, workspace or plugin an environment names
// but this computer does not have.
type MissingRef struct {
	// Kind: "host" (the remote step's), "tunnel", "kubeTunnel" (the one
	// local kubectl goes through), "workspace" or "plugin" (the login
	// password's).
	Kind string `json:"kind"`
	Name string `json:"name"`
	// Plugin is, for a missing plugin configuration, what it needs: which
	// plugin, and the settings the environment's author shared, so that it
	// can be set up here in one step.
	Plugin *plugins.Requirement `json:"plugin,omitempty"`
}

// Missing kinds.
const (
	MissingHost       = "host"
	MissingTunnel     = "tunnel"
	MissingKubeTunnel = "kubeTunnel"
	MissingWorkspace  = "workspace"
	MissingPlugin     = "plugin"
)

var unsafeProfile = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// GcloudProfile cleans a profile name for use as a folder name.
func GcloudProfile(name string) string {
	p := strings.Trim(unsafeProfile.ReplaceAllString(strings.TrimSpace(name), "-"), ".-")
	if len(p) > 64 {
		p = p[:64]
	}
	return p
}

// Repo stores environments.
type Repo struct {
	db  *sql.DB
	now func() time.Time
}

// New returns a Repo over a migrated database.
func New(db *sql.DB) *Repo { return &Repo{db: db, now: time.Now} }

// List returns every environment sorted by name.
func (r *Repo) List(ctx context.Context) ([]Environment, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, data FROM environments ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Environment{}
	for rows.Next() {
		var id, data string
		if err := rows.Scan(&id, &data); err != nil {
			return nil, err
		}
		var e Environment
		if err := json.Unmarshal([]byte(data), &e); err != nil {
			continue
		}
		e.ID = id
		out = append(out, normalize(e))
	}
	return out, rows.Err()
}

// Get returns one environment.
func (r *Repo) Get(ctx context.Context, id string) (Environment, error) {
	var data string
	if err := r.db.QueryRowContext(ctx, `SELECT data FROM environments WHERE id = ?`, id).Scan(&data); err != nil {
		return Environment{}, errs.New(ErrNotFound, errs.Params{"id": id})
	}
	var e Environment
	if err := json.Unmarshal([]byte(data), &e); err != nil {
		return Environment{}, errs.Wrap(err, ErrInvalid, nil)
	}
	e.ID = id
	return normalize(e), nil
}

// Save creates (empty ID) or replaces an environment.
func (r *Repo) Save(ctx context.Context, e Environment) (Environment, error) {
	e = normalize(e)
	if e.Name == "" {
		return Environment{}, errs.New(ErrNameRequired, nil)
	}
	if e.ID == "" {
		e.ID = uuid.NewString()
	}
	data, _ := json.Marshal(e)
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO environments (id, name, data, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET name = excluded.name, data = excluded.data, updated_at = excluded.updated_at`,
		e.ID, e.Name, string(data), r.now().UTC().Format(time.RFC3339))
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return Environment{}, errs.New(ErrDuplicate, errs.Params{"name": e.Name})
	}
	return e, err
}

// Generators is the store of generators, in the same database.
func (r *Repo) Generators() *GeneratorRepo { return NewGenerators(r.db) }

// Delete removes an environment.
func (r *Repo) Delete(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM environments WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errs.New(ErrNotFound, errs.Params{"id": id})
	}
	return nil
}

// Export renders an environment as YAML to share. Host, tunnel and
// workspace references are replaced by their names (resolve maps an ID to
// a name), since IDs mean nothing on another computer.
func Export(e Environment, resolve func(kind, id string) string) (string, error) {
	return ExportWith(e, resolve, nil)
}

// ExportWith is Export with requirement, which describes the plugin
// configuration of the login password (nil when it cannot).
func ExportWith(e Environment, resolve func(kind, id string) string, requirement func(configID string) *plugins.Requirement) (string, error) {
	x := ExportForm(e, resolve, requirement)
	b, err := yaml.Marshal(x)
	return "# Shellvane environment\n" + string(b), err
}

// ExportForm is e as an export holds it: hosts, tunnels, layout and plugin
// configuration named instead of their IDs, personal values left out.
func ExportForm(e Environment, resolve func(kind, id string) string, requirement func(configID string) *plugins.Requirement) Environment {
	x := e
	// A personal variable's default could be someone's own value.
	x.Variables = nil
	for _, v := range e.Variables {
		if v.Personal {
			v.Default = ""
		}
		x.Variables = append(x.Variables, v)
	}
	x.Remote.HostID = resolve("host", e.Remote.HostID)
	x.TunnelIDs = nil
	for _, id := range e.TunnelIDs {
		x.TunnelIDs = append(x.TunnelIDs, resolve("tunnel", id))
	}
	x.LocalKube.TunnelID = resolve("tunnel", e.LocalKube.TunnelID)
	x.WorkspaceID = resolve("workspace", e.WorkspaceID)
	x.Login.Secret.Source = resolve("plugin", e.Login.Secret.Source)
	x.Login.Secret.Safe, x.Variables = personalValue(e.Login.Secret.Safe, "safe", x.Variables)
	x.Login.Secret.User, x.Variables = personalValue(e.Login.Secret.User, "user", x.Variables)
	x.Login.Secret.Requires = nil
	if e.Login.Secret.Source != "" && requirement != nil {
		x.Login.Secret.Requires = requirement(e.Login.Secret.Source)
	}
	// What this computer does not have goes on by name.
	for _, m := range e.Missing {
		switch m.Kind {
		case MissingHost:
			if x.Remote.HostID == "" {
				x.Remote.HostID = m.Name
			}
		case MissingTunnel:
			x.TunnelIDs = append(x.TunnelIDs, m.Name)
		case MissingKubeTunnel:
			if x.LocalKube.TunnelID == "" {
				x.LocalKube.TunnelID = m.Name
			}
		case MissingWorkspace:
			if x.WorkspaceID == "" {
				x.WorkspaceID = m.Name
			}
		case MissingPlugin:
			if x.Login.Secret.Source == "" {
				x.Login.Secret.Source = m.Name
				x.Login.Secret.Requires = m.Plugin
			}
		}
	}
	x.Missing = nil
	return x
}

// Import reads an exported environment; lookup maps names back to IDs
// ("" when nothing has that name).
func Import(text string, lookup func(kind, name string) string) (Environment, error) {
	return ImportWith(text, lookup, nil)
}

// ImportWith is Import with match, which finds a plugin configuration of
// this computer that serves a requirement ("" when none does).
func ImportWith(text string, lookup func(kind, name string) string, match func(plugins.Requirement) string) (Environment, error) {
	var e Environment
	if err := yaml.Unmarshal([]byte(text), &e); err != nil {
		return Environment{}, errs.Wrap(err, ErrInvalid, nil)
	}
	return FromExportForm(e, lookup, match)
}

// FromExportForm turns an environment in export form (names) into one of
// this computer (IDs), keeping what it has nothing for as missing.
func FromExportForm(e Environment, lookup func(kind, name string) string, match func(plugins.Requirement) string) (Environment, error) {
	e.Missing = nil
	// A name this computer has nothing for is kept as missing, not dropped.
	find := func(kind, missingKind, name string) string {
		if name == "" {
			return ""
		}
		id := lookup(kind, name)
		if id == "" {
			e.Missing = append(e.Missing, MissingRef{Kind: missingKind, Name: name})
		}
		return id
	}
	e.Remote.HostID = find("host", MissingHost, e.Remote.HostID)
	var tunnels []string
	for _, n := range e.TunnelIDs {
		if id := find("tunnel", MissingTunnel, n); id != "" {
			tunnels = append(tunnels, id)
		}
	}
	e.TunnelIDs = tunnels
	e.LocalKube.TunnelID = find("tunnel", MissingKubeTunnel, e.LocalKube.TunnelID)
	e.WorkspaceID = find("workspace", MissingWorkspace, e.WorkspaceID)
	if name, req := e.Login.Secret.Source, e.Login.Secret.Requires; name != "" {
		id := lookup("plugin", name)
		if id == "" && req != nil && match != nil {
			id = match(*req)
		}
		if id == "" {
			e.Missing = append(e.Missing, MissingRef{Kind: MissingPlugin, Name: name, Plugin: req})
		}
		e.Login.Secret.Source = id
	}
	e.Login.Secret.Requires = nil
	e.ID = ""
	e = normalize(e)
	if e.Name == "" {
		return Environment{}, errs.New(ErrNameRequired, nil)
	}
	return e, nil
}

func normalize(e Environment) Environment {
	e.Name = strings.TrimSpace(e.Name)
	e.Gcloud = GcloudProfile(e.Gcloud)
	if e.Variables == nil {
		e.Variables = []Variable{}
	}
	if e.TunnelIDs == nil {
		e.TunnelIDs = []string{}
	}
	if e.Remote.Script == nil {
		e.Remote.Script = []string{}
	}
	// A reference chosen since (in the editor) is no longer missing.
	var missing []MissingRef
	for _, m := range e.Missing {
		switch {
		case m.Kind == MissingHost && e.Remote.HostID != "",
			m.Kind == MissingKubeTunnel && e.LocalKube.TunnelID != "",
			m.Kind == MissingWorkspace && e.WorkspaceID != "",
			m.Kind == MissingPlugin && e.Login.Secret.Source != "",
			m.Name == "":
			continue
		}
		missing = append(missing, m)
	}
	e.Missing = missing
	return e
}

var varRef = regexp.MustCompile(`\{\{\s*([\w.-]+)\s*\}\}`)

// Expand replaces {{name}} with the values; unknown names stay.
func Expand(s string, values map[string]string) string {
	return varRef.ReplaceAllStringFunc(s, func(m string) string {
		name := varRef.FindStringSubmatch(m)[1]
		if v, ok := values[name]; ok {
			return v
		}
		return m
	})
}

// personalValue makes a value of the login password's account (its Safe,
// its user), when written as a value, a personal variable of the export
// named after base: they are usually one person's own, so whoever receives
// the environment gives theirs (asked at the first start, like any
// personal value). A value made of variables already goes as it is.
func personalValue(value, base string, vars []Variable) (string, []Variable) {
	value = strings.TrimSpace(value)
	if value == "" || varRef.MatchString(value) {
		return value, vars
	}
	name := base
	for i := 2; hasVariable(vars, name); i++ {
		name = fmt.Sprintf("%s%d", base, i)
	}
	return "{{" + name + "}}", append(append([]Variable(nil), vars...), Variable{Name: name, Personal: true})
}

func hasVariable(vars []Variable, name string) bool {
	for _, v := range vars {
		if v.Name == name {
			return true
		}
	}
	return false
}
