package app

import (
	"context"
	"sort"
	"strconv"
	"strings"

	"github.com/csturiale/shellvane/core/environments"
	"github.com/csturiale/shellvane/core/errs"
	"github.com/csturiale/shellvane/core/hosts"
	"github.com/csturiale/shellvane/core/plugins"
	"github.com/csturiale/shellvane/core/tunnel"
)

// Generators lists the environment generators.
func (s *EnvironmentService) Generators(ctx context.Context) ([]environments.Generator, error) {
	return s.repo.Generators().List(ctx)
}

// GeneratorFrom starts a generator from environment envID: each of values
// (parameter → the value it has in that environment) becomes {{parameter}}
// wherever it stands; params gives their order. Its SOCKS tunnel, if it has
// one, becomes the tunnel made for each row. The environment is the first
// row, already linked: generating does not make it again.
func (s *EnvironmentService) GeneratorFrom(ctx context.Context, envID string, params []string, values map[string]string) (environments.Generator, error) {
	e, err := s.repo.Get(ctx, envID)
	if err != nil {
		return environments.Generator{}, err
	}
	form := environments.ExportForm(e, func(kind, id string) string { return s.name(ctx, kind, id) },
		func(id string) *plugins.Requirement { return PluginRequirement(s.plugins, ctx, id) })
	row := map[string]string{}
	for _, p := range params {
		row[p] = strings.TrimSpace(values[p])
	}
	g := environments.Generator{
		Name:     e.Name,
		Template: environments.Parametrize(form, row),
		Params:   params,
		Rows:     []map[string]string{row},
		Links:    map[string]environments.GeneratedLink{e.Name: {Environment: e.ID}},
	}
	for _, id := range append(append([]string{}, e.TunnelIDs...), e.LocalKube.TunnelID) {
		p, err := s.tunnels.Get(ctx, id)
		if err != nil || p.Kind != tunnel.Dynamic {
			continue
		}
		g.Tunnel = &environments.GeneratorTunnel{
			Host: environments.ParametrizeText(s.name(ctx, "host", p.HostID), row),
			Port: environments.ParametrizeText(strconv.Itoa(p.BindPort), row),
			Name: environments.ParametrizeText(p.Name, row),
		}
		g.Links[e.Name] = environments.GeneratedLink{Environment: e.ID, Tunnel: p.ID}
		break
	}
	return g, nil
}

// GeneratorPresets are the models to generate environments from: the
// built-in ones, then those of the installed plugins.
func (s *EnvironmentService) GeneratorPresets() []environments.GeneratorPreset {
	out := environments.Presets()
	if s.plugins != nil {
		out = append(out, s.plugins.environmentModels()...)
	}
	return out
}

// GeneratorModelText is g as a model file, to share or put in a plugin:
// its first row is the example, so its values should be made up.
func (s *EnvironmentService) GeneratorModelText(g environments.Generator) (string, error) {
	return environments.ModelText(environments.ModelOf(g))
}

// GeneratorFromModel is a new generator from a model file.
func (s *EnvironmentService) GeneratorFromModel(text string) (environments.Generator, error) {
	m, err := environments.ParseModel(text)
	if err != nil {
		return environments.Generator{}, err
	}
	return m.Generator(), nil
}

// GeneratorTemplateText is a generator's model as YAML, to change by hand.
func (s *EnvironmentService) GeneratorTemplateText(g environments.Generator) (string, error) {
	return environments.TemplateText(g.Template)
}

// GeneratorWithTemplate replaces g's model with one written as YAML; the
// {{names}} it brings that are not its variables become parameters.
func (s *EnvironmentService) GeneratorWithTemplate(g environments.Generator, text string) (environments.Generator, error) {
	t, err := environments.ParseTemplate(text)
	if err != nil {
		return environments.Generator{}, err
	}
	g.Template = t
	g.Params = environments.TemplateParams(t, g.Params)
	return g, nil
}

// SaveGenerator saves a generator without generating.
func (s *EnvironmentService) SaveGenerator(ctx context.Context, g environments.Generator) (environments.Generator, error) {
	return s.repo.Generators().Save(ctx, g)
}

// DeleteGenerator removes a generator; the environments it made stay.
func (s *EnvironmentService) DeleteGenerator(ctx context.Context, id string) error {
	return s.repo.Generators().Delete(ctx, id)
}

// PlanGenerator tells what Generate would do.
func (s *EnvironmentService) PlanGenerator(ctx context.Context, g environments.Generator) (environments.GeneratorPlan, error) {
	if err := g.Check(); err != nil {
		return environments.GeneratorPlan{}, err
	}
	list, err := s.repo.List(ctx)
	if err != nil {
		return environments.GeneratorPlan{}, err
	}
	if err := s.checkHosts(ctx, g); err != nil {
		return environments.GeneratorPlan{}, err
	}
	plan := g.Plan(list)
	if g.Host != nil {
		seen := map[string]bool{}
		for _, row := range g.Rows {
			h := g.HostOf(row)
			if !seen[strings.ToLower(h.Name)] && s.idOf(ctx, "host", h.Name) == "" {
				plan.Hosts = append(plan.Hosts, h.Name)
			}
			seen[strings.ToLower(h.Name)] = true
		}
	}
	return plan, nil
}

// checkHosts: a row whose host this computer does not have must give its
// address, to save it; one it has is used as it is.
func (s *EnvironmentService) checkHosts(ctx context.Context, g environments.Generator) error {
	if g.Host == nil {
		return nil
	}
	for i, row := range g.Rows {
		h := g.HostOf(row)
		if h.Address == "" && s.idOf(ctx, "host", h.Name) == "" {
			return errs.New(environments.ErrGeneratorInvalid, errs.Params{"field": "hostAddress", "row": i + 1, "name": h.Name})
		}
	}
	return nil
}

// Generate saves the generator and makes or updates an environment (and
// its tunnel) per row. An environment of the same name not made by it is
// taken over in place. Those of rows taken out are deleted with their
// tunnel when deleteRemoved is set, else only no longer followed.
func (s *EnvironmentService) Generate(ctx context.Context, g environments.Generator, deleteRemoved bool) (environments.Generator, error) {
	if err := g.Check(); err != nil {
		return environments.Generator{}, err
	}
	if err := s.checkHosts(ctx, g); err != nil {
		return environments.Generator{}, err
	}
	existing, err := s.repo.List(ctx)
	if err != nil {
		return environments.Generator{}, err
	}
	byName, byID := map[string]environments.Environment{}, map[string]bool{}
	for _, e := range existing {
		byName[strings.ToLower(e.Name)] = e
		byID[e.ID] = true
	}
	old := g.Links
	links := map[string]environments.GeneratedLink{}
	linkOf := func(name string) environments.GeneratedLink {
		for n, l := range old {
			if strings.EqualFold(n, name) {
				return l
			}
		}
		return environments.GeneratedLink{}
	}
	for _, row := range g.Rows {
		form := g.Render(row)
		name := strings.TrimSpace(form.Name)
		link := linkOf(name)
		if g.Host != nil {
			if err := s.generatedHost(ctx, g.HostOf(row)); err != nil {
				return environments.Generator{}, err
			}
		}
		tunnelName, tunnelID := "", ""
		if g.Tunnel != nil {
			tunnelName, tunnelID = s.generatedTunnel(ctx, g, row, link.Tunnel)
		}
		lookup := func(kind, n string) string {
			if kind == "tunnel" && tunnelID != "" && strings.EqualFold(n, tunnelName) {
				return tunnelID
			}
			return s.idOf(ctx, kind, n)
		}
		e, err := environments.FromExportForm(form, lookup, func(r plugins.Requirement) string { return MatchPluginRequirement(s.plugins, ctx, r) })
		if err != nil {
			return environments.Generator{}, err
		}
		switch {
		case link.Environment != "" && byID[link.Environment]:
			e.ID = link.Environment
		default:
			if had, ok := byName[strings.ToLower(name)]; ok {
				e.ID = had.ID // taken over: the values given to it stay
			}
		}
		saved, err := s.repo.Save(ctx, e)
		if err != nil {
			return environments.Generator{}, err
		}
		links[name] = environments.GeneratedLink{Environment: saved.ID, Tunnel: tunnelID}
	}
	var gone []string
	for name := range old {
		if _, ok := links[name]; !ok {
			gone = append(gone, name)
		}
	}
	sort.Strings(gone)
	for _, name := range gone {
		l := old[name]
		if deleteRemoved && byID[l.Environment] {
			if err := s.repo.Delete(ctx, l.Environment); err != nil {
				return environments.Generator{}, err
			}
			if l.Tunnel != "" {
				s.tunnels.Delete(ctx, l.Tunnel)
			}
		}
	}
	g.Links = links
	return s.repo.Generators().Save(ctx, g)
}

// generatedHost saves the row's host when this computer has none of that
// name. One that exists is left as it is: its keys and settings are the
// user's.
func (s *EnvironmentService) generatedHost(ctx context.Context, h environments.GeneratorHost) error {
	if s.idOf(ctx, "host", h.Name) != "" {
		return nil
	}
	in := hosts.HostInput{Name: h.Name, Hostname: h.Address}
	if h.User != "" {
		in.Settings.User = &h.User
	}
	if port, err := strconv.Atoi(h.Port); err == nil && port > 0 {
		in.Settings.Port = &port
	}
	_, err := s.hosts.CreateHost(ctx, in)
	return err
}

// generatedTunnel makes or updates the SOCKS tunnel of a row: the one made
// before (id), else one of the same name, else a new one. It returns its
// name and ID ("" when the row's jump host is not on this computer: the
// environment then says the tunnel is missing).
func (s *EnvironmentService) generatedTunnel(ctx context.Context, g environments.Generator, row map[string]string, id string) (string, string) {
	host, port, name := g.TunnelOf(row)
	hostID := s.idOf(ctx, "host", host)
	if hostID == "" {
		return name, ""
	}
	in := tunnel.Input{HostID: hostID, Name: name, Spec: tunnel.Spec{Kind: tunnel.Dynamic, BindAddr: "127.0.0.1", BindPort: port}}
	if id == "" {
		id = s.idOf(ctx, "tunnel", name)
	}
	if id != "" {
		if p, err := s.tunnels.Get(ctx, id); err == nil {
			in.Autostart = p.Autostart
			if in.Spec.BindAddr = p.BindAddr; in.Spec.BindAddr == "" {
				in.Spec.BindAddr = "127.0.0.1"
			}
			if p, err := s.tunnels.Update(ctx, id, in); err == nil {
				return name, p.ID
			}
		}
	}
	p, err := s.tunnels.Create(ctx, in)
	if err != nil {
		return name, ""
	}
	return name, p.ID
}

// environmentModels are the model files the installed plugins bring; one
// that is not valid is left out.
func (s *PluginService) environmentModels() []environments.GeneratorPreset {
	if s.root == "" {
		return nil
	}
	list, _ := plugins.LoadAll(s.root)
	var out []environments.GeneratorPreset
	for _, p := range list {
		man := p.Manifest()
		if s.builtIn[man.ID] {
			continue
		}
		files := p.EnvironmentModels()
		for _, f := range man.EnvironmentModels {
			text, ok := files[f]
			if !ok {
				continue
			}
			m, err := environments.ParseModel(text)
			if err != nil {
				continue
			}
			id := m.ID
			if id == "" {
				id = f
			}
			out = append(out, environments.GeneratorPreset{ID: man.ID + "/" + id, Generator: m.Generator(),
				Name: m.Name, Description: m.Description, Source: man.Name})
		}
	}
	return out
}
