package environments

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"gopkg.in/yaml.v3"

	"github.com/csturiale/shellvane/core/errs"
)

// Error codes of generators.
const (
	ErrGeneratorNotFound  errs.Code = "environments.generatorNotFound"
	ErrGeneratorDuplicate errs.Code = "environments.generatorDuplicate" // param name
	ErrGeneratorInvalid   errs.Code = "environments.generatorInvalid"   // params field, row, name
)

// Generator makes several environments from one model: the parts that
// change from one to another are parameters ({{name}}), and each row gives
// their values for one environment. Generating again updates the
// environments it made (linked by name), makes those of new rows and,
// when asked, deletes those of rows taken out.
type Generator struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Template is the model as an export holds it (ExportForm): hosts,
	// tunnels, layout and plugin configuration by name, {{param}} where a
	// row's value goes. Other {{variables}} stay variables, asked when the
	// environment starts.
	Template Environment `json:"template"`
	Params   []string    `json:"params"`
	// Rows give the values of Params, one environment each.
	Rows []map[string]string `json:"rows"`
	// Tunnel, when set, is a SOCKS tunnel made for each row.
	Tunnel *GeneratorTunnel `json:"tunnel,omitempty"`
	// Host, when set, is the host each row goes through (its jump host),
	// saved when this computer has none of that name. One that exists is
	// never changed: its keys and settings are the user's.
	Host *GeneratorHost `json:"host,omitempty"`
	// Links are what was generated, by environment name.
	Links map[string]GeneratedLink `json:"links,omitempty"`
}

// GeneratorTunnel is the SOCKS tunnel of each row: through host Host, on
// local port Port, called Name (all with {{params}}).
type GeneratorTunnel struct {
	Host string `json:"host"`
	Port string `json:"port"`
	Name string `json:"name"`
}

// GeneratorHost is the host of each row: Name, its address, and the user
// and port when not the defaults (all with {{params}}). A row whose host
// already exists on this computer uses it: its address may be empty.
type GeneratorHost struct {
	Name    string `json:"name"`
	Address string `json:"address"`
	User    string `json:"user,omitempty"`
	Port    string `json:"port,omitempty"`
}

// GeneratedLink is an environment made by a generator and its tunnel.
type GeneratedLink struct {
	Environment string `json:"environment"`
	Tunnel      string `json:"tunnel,omitempty"`
}

// GeneratorPlan tells what generating would do, by environment name.
type GeneratorPlan struct {
	Create []string `json:"create"`
	Update []string `json:"update"`
	// Adopt are environments that exist with a row's name but were not
	// made by this generator: they are updated in place (keeping their ID,
	// so the values each person gave them).
	Adopt  []string `json:"adopt"`
	Delete []string `json:"delete"`
	// Hosts are the hosts that will be saved, missing on this computer.
	Hosts []string `json:"hosts"`
}

var paramName = regexp.MustCompile(`^[A-Za-z_][\w.-]*$`)

// Check validates the generator: parameter names, a value for each in
// every row, and one distinct environment name per row.
func (g Generator) Check() error {
	bad := func(field string, p errs.Params) error {
		if p == nil {
			p = errs.Params{}
		}
		p["field"] = field
		return errs.New(ErrGeneratorInvalid, p)
	}
	if strings.TrimSpace(g.Name) == "" {
		return bad("name", nil)
	}
	if len(g.Params) == 0 {
		return bad("params", nil)
	}
	seen := map[string]bool{}
	for _, v := range g.Template.Variables {
		seen[v.Name] = true
	}
	for _, p := range g.Params {
		if !paramName.MatchString(p) {
			return bad("param", errs.Params{"name": p})
		}
		if seen[p] {
			return errs.New(ErrGeneratorDuplicate, errs.Params{"name": p})
		}
		seen[p] = true
	}
	if len(g.Rows) == 0 {
		return bad("rows", nil)
	}
	names := map[string]bool{}
	optional := g.hostOnlyParams()
	for i, row := range g.Rows {
		for _, p := range g.Params {
			if strings.TrimSpace(row[p]) == "" && !optional[p] {
				return bad("value", errs.Params{"row": i + 1, "name": p})
			}
		}
		n := strings.TrimSpace(g.Render(row).Name)
		if n == "" || names[strings.ToLower(n)] {
			return bad("environmentName", errs.Params{"row": i + 1, "name": n})
		}
		names[strings.ToLower(n)] = true
		if g.Tunnel != nil {
			port, err := strconv.Atoi(fill(g.Tunnel.Port, row))
			if err != nil || port <= 0 || port > 65535 {
				return bad("port", errs.Params{"row": i + 1})
			}
		}
		if g.Host != nil {
			h := g.HostOf(row)
			// The address is needed only for a host to save: one this
			// computer has already is used as it is (checked by the app).
			if h.Name == "" {
				return bad("host", errs.Params{"row": i + 1})
			}
			if h.Port != "" {
				if port, err := strconv.Atoi(h.Port); err != nil || port <= 0 || port > 65535 {
					return bad("hostPort", errs.Params{"row": i + 1})
				}
			}
		}
	}
	return nil
}

// Render is the environment of one row, in export form.
func (g Generator) Render(row map[string]string) Environment {
	return mapStrings(g.Template, func(s string) string { return fill(s, row) })
}

// hostOnlyParams are the parameters used only for the host to save (its
// address, user, port): empty in a row whose host already exists.
func (g Generator) hostOnlyParams() map[string]bool {
	out := map[string]bool{}
	if g.Host == nil {
		return out
	}
	used := map[string]bool{}
	mark := func(s string) string {
		for _, m := range varRef.FindAllStringSubmatch(s, -1) {
			used[m[1]] = true
		}
		return s
	}
	mapStrings(g.Template, mark)
	if g.Tunnel != nil {
		mark(g.Tunnel.Host)
		mark(g.Tunnel.Port)
		mark(g.Tunnel.Name)
	}
	mark(g.Host.Name)
	for _, s := range []string{g.Host.Address, g.Host.User, g.Host.Port} {
		for _, m := range varRef.FindAllStringSubmatch(s, -1) {
			if !used[m[1]] {
				out[m[1]] = true
			}
		}
	}
	return out
}

// HostOf is the row's host, its fields filled and trimmed.
func (g Generator) HostOf(row map[string]string) GeneratorHost {
	if g.Host == nil {
		return GeneratorHost{}
	}
	f := func(s string) string { return strings.TrimSpace(fill(s, row)) }
	return GeneratorHost{Name: f(g.Host.Name), Address: f(g.Host.Address), User: f(g.Host.User), Port: f(g.Host.Port)}
}

// TemplateParams adds to params the {{names}} the template uses that are
// neither parameters already nor its variables: a model changed by hand
// can bring new ones. Order: params first, then new ones as they appear.
func TemplateParams(t Environment, params []string) []string {
	known := map[string]bool{}
	for _, v := range t.Variables {
		known[v.Name] = true
	}
	out := append([]string{}, params...)
	for _, p := range params {
		known[p] = true
	}
	mapStrings(t, func(s string) string {
		for _, m := range varRef.FindAllStringSubmatch(s, -1) {
			if !known[m[1]] {
				known[m[1]] = true
				out = append(out, m[1])
			}
		}
		return s
	})
	return out
}

// TemplateText is the model as YAML, as an export writes an environment.
func TemplateText(t Environment) (string, error) {
	b, err := yaml.Marshal(t)
	return string(b), err
}

// ParseTemplate reads a model written as YAML.
func ParseTemplate(text string) (Environment, error) {
	var e Environment
	if err := yaml.Unmarshal([]byte(text), &e); err != nil {
		return Environment{}, errs.Wrap(err, ErrInvalid, nil)
	}
	if strings.TrimSpace(e.Name) == "" {
		return Environment{}, errs.New(ErrNameRequired, nil)
	}
	return e, nil
}

// TunnelOf is the row's tunnel: host name, port and tunnel name.
func (g Generator) TunnelOf(row map[string]string) (host string, port int, name string) {
	if g.Tunnel == nil {
		return "", 0, ""
	}
	port, _ = strconv.Atoi(fill(g.Tunnel.Port, row))
	return fill(g.Tunnel.Host, row), port, fill(g.Tunnel.Name, row)
}

// Plan tells what generating would do, given the environments there are.
func (g Generator) Plan(existing []Environment) GeneratorPlan {
	plan := GeneratorPlan{Create: []string{}, Update: []string{}, Adopt: []string{}, Delete: []string{}, Hosts: []string{}}
	byName := map[string]Environment{}
	byID := map[string]bool{}
	for _, e := range existing {
		byName[strings.ToLower(e.Name)] = e
		byID[e.ID] = true
	}
	rendered := map[string]bool{}
	for _, row := range g.Rows {
		name := strings.TrimSpace(g.Render(row).Name)
		rendered[strings.ToLower(name)] = true
		if l, ok := g.linkOf(name); ok && byID[l.Environment] {
			plan.Update = append(plan.Update, name)
		} else if _, ok := byName[strings.ToLower(name)]; ok {
			plan.Adopt = append(plan.Adopt, name)
		} else {
			plan.Create = append(plan.Create, name)
		}
	}
	for name, l := range g.Links {
		if !rendered[strings.ToLower(name)] && byID[l.Environment] {
			plan.Delete = append(plan.Delete, name)
		}
	}
	sort.Strings(plan.Delete)
	return plan
}

func (g Generator) linkOf(name string) (GeneratedLink, bool) {
	for n, l := range g.Links {
		if strings.EqualFold(n, name) {
			return l, true
		}
	}
	return GeneratedLink{}, false
}

// Parametrize turns an environment in export form into a model: each
// value of values (by parameter) becomes {{parameter}} wherever it stands
// as a whole word (a value is not replaced inside a longer word); longer
// values first, so "shop-prd-001" is taken before "shop".
func Parametrize(e Environment, values map[string]string) Environment {
	type pair struct{ value, param string }
	var pairs []pair
	for p, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			pairs = append(pairs, pair{v, p})
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		if len(pairs[i].value) != len(pairs[j].value) {
			return len(pairs[i].value) > len(pairs[j].value)
		}
		return pairs[i].param < pairs[j].param
	})
	return mapStrings(e, func(s string) string {
		for _, p := range pairs {
			s = replaceWhole(s, p.value, "{{"+p.param+"}}")
		}
		return s
	})
}

// ParametrizeText is Parametrize for one text.
func ParametrizeText(s string, values map[string]string) string {
	e := Parametrize(Environment{Name: s}, values)
	return e.Name
}

// fill replaces the {{params}} of row in s; other {{names}} stay.
func fill(s string, row map[string]string) string {
	return varRef.ReplaceAllStringFunc(s, func(m string) string {
		if v, ok := row[varRef.FindStringSubmatch(m)[1]]; ok {
			return v
		}
		return m
	})
}

// replaceWhole replaces from where it is not part of a longer word (letters
// and digits; "_", "-" and "." separate, as in gke_project_zone).
func replaceWhole(s, from, to string) string {
	var b strings.Builder
	for {
		i := strings.Index(s, from)
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		end := i + len(from)
		if (i == 0 || !alnum(s[i-1])) && (end == len(s) || !alnum(s[end])) && !insideParam(s, i) {
			b.WriteString(s[:i])
			b.WriteString(to)
		} else {
			b.WriteString(s[:end])
		}
		s = s[end:]
	}
}

// insideParam tells whether position i of s is within a {{name}} already
// put there (a shorter value must not be replaced inside it).
func insideParam(s string, i int) bool {
	open := strings.LastIndex(s[:i], "{{")
	return open >= 0 && !strings.Contains(s[open:i], "}}")
}

func alnum(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// mapStrings applies f to every text of an environment in export form:
// its name and description, variables' defaults and choices, commands,
// login account, names of the host, tunnels, layout and plugin
// configuration, kubectl contexts and namespaces, gcloud profile.
func mapStrings(e Environment, f func(string) string) Environment {
	e.Name, e.Description = f(e.Name), f(e.Description)
	vars := make([]Variable, len(e.Variables))
	for i, v := range e.Variables {
		v.Default = f(v.Default)
		v.Choices = mapList(v.Choices, f)
		vars[i] = v
	}
	e.Variables = vars
	l := &e.Login
	l.Check, l.Login, l.Prepare = f(l.Check), f(l.Login), f(l.Prepare)
	l.Secret.Source, l.Secret.Address, l.Secret.User, l.Secret.Safe = f(l.Secret.Source), f(l.Secret.Address), f(l.Secret.User), f(l.Secret.Safe)
	if l.Secret.Requires != nil {
		r := *l.Secret.Requires
		r.Name = f(r.Name)
		settings := map[string]string{}
		for k, v := range r.Settings {
			settings[k] = f(v)
		}
		r.Settings = settings
		l.Secret.Requires = &r
	}
	e.Remote.HostID = f(e.Remote.HostID)
	e.Remote.Script = mapList(e.Remote.Script, f)
	e.Remote.KubeContext, e.Remote.KubeNamespace = f(e.Remote.KubeContext), f(e.Remote.KubeNamespace)
	e.TunnelIDs = mapList(e.TunnelIDs, f)
	e.LocalKube.Context, e.LocalKube.Namespace, e.LocalKube.TunnelID = f(e.LocalKube.Context), f(e.LocalKube.Namespace), f(e.LocalKube.TunnelID)
	e.WorkspaceID = f(e.WorkspaceID)
	e.Gcloud = f(e.Gcloud)
	return e
}

func mapList(list []string, f func(string) string) []string {
	if list == nil {
		return nil
	}
	out := make([]string, len(list))
	for i, s := range list {
		out[i] = f(s)
	}
	return out
}

// GeneratorRepo stores generators.
type GeneratorRepo struct {
	db  *sql.DB
	now func() time.Time
}

// NewGenerators returns the store of generators.
func NewGenerators(db *sql.DB) *GeneratorRepo { return &GeneratorRepo{db: db, now: time.Now} }

// List returns the generators by name.
func (r *GeneratorRepo) List(ctx context.Context) ([]Generator, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT data FROM environment_generators ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Generator{}
	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		var g Generator
		if json.Unmarshal([]byte(data), &g) == nil {
			out = append(out, g)
		}
	}
	return out, rows.Err()
}

// Get returns one generator.
func (r *GeneratorRepo) Get(ctx context.Context, id string) (Generator, error) {
	var data string
	err := r.db.QueryRowContext(ctx, `SELECT data FROM environment_generators WHERE id = ?`, id).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return Generator{}, errs.New(ErrGeneratorNotFound, nil)
	}
	if err != nil {
		return Generator{}, err
	}
	var g Generator
	if err := json.Unmarshal([]byte(data), &g); err != nil {
		return Generator{}, err
	}
	return g, nil
}

// Save creates or replaces a generator (checked first).
func (r *GeneratorRepo) Save(ctx context.Context, g Generator) (Generator, error) {
	g.Name = strings.TrimSpace(g.Name)
	if err := g.Check(); err != nil {
		return Generator{}, err
	}
	if g.ID == "" {
		g.ID = uuid.NewString()
	}
	data, _ := json.Marshal(g)
	_, err := r.db.ExecContext(ctx, `INSERT INTO environment_generators (id, name, data, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET name = excluded.name, data = excluded.data, updated_at = excluded.updated_at`,
		g.ID, g.Name, string(data), r.now().UTC().Format(time.RFC3339))
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return Generator{}, errs.New(ErrDuplicate, errs.Params{"name": g.Name})
	}
	return g, err
}

// Delete removes a generator (not the environments it made).
func (r *GeneratorRepo) Delete(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM environment_generators WHERE id = ?`, id)
	return err
}
