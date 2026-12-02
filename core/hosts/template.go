package hosts

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/csturiale/shellvane/core/errs"
	"github.com/csturiale/shellvane/core/settings"
)

// ErrTemplateInvalid is returned for text that is not a group export.
const ErrTemplateInvalid errs.Code = "hosts.templateInvalid"

// TemplateKind marks a group export.
const TemplateKind = "shellvane-group-template"

// Template is a tree of groups with their settings and, optionally, their
// hosts, to share a set of connections with colleagues. It never holds
// secrets: no vault keys, passwords, notes or knock sequences.
type Template struct {
	Kind    string          `json:"kind"`
	Version int             `json:"version"`
	Groups  []TemplateGroup `json:"groups"`
}

// TemplateGroup is a group of an export.
type TemplateGroup struct {
	Name     string            `json:"name"`
	Color    string            `json:"color,omitempty"`
	Settings settings.Settings `json:"settings"`
	// Jumps names the jump hosts (settings keep host IDs, which mean
	// nothing on another computer).
	Jumps  []string        `json:"jumps,omitempty"`
	Hosts  []TemplateHost  `json:"hosts,omitempty"`
	Groups []TemplateGroup `json:"groups,omitempty"`
	// PersonalUsers: the user names are left out, each member keeps their
	// own (set on the top group of a shared group).
	PersonalUsers bool `json:"personalUsers,omitempty"`
	// NoLogins: the team logins set on its hosts are left out, each member
	// keeps their own credentials (set on the top group of a shared group).
	NoLogins bool `json:"noLogins,omitempty"`
}

// WithoutUsers returns g with the user names of its groups and hosts
// removed, at every level.
func (g TemplateGroup) WithoutUsers() TemplateGroup {
	g.Settings.User = nil
	hs := make([]TemplateHost, len(g.Hosts))
	for i, h := range g.Hosts {
		h.Settings.User = nil
		hs[i] = h
	}
	g.Hosts = hs
	gs := make([]TemplateGroup, len(g.Groups))
	for i, c := range g.Groups {
		gs[i] = c.WithoutUsers()
	}
	g.Groups = gs
	return g
}

// TemplateHost is a host of an export.
type TemplateHost struct {
	Name     string            `json:"name"`
	Hostname string            `json:"hostname"`
	Tags     []string          `json:"tags,omitempty"`
	Settings settings.Settings `json:"settings"`
	Jumps    []string          `json:"jumps,omitempty"`
}

// TemplateResult tells what an import did.
type TemplateResult struct {
	Created int `json:"created"`
	// Reused counts groups that already existed with the same name in the
	// same place: they are kept as they are.
	Reused int `json:"reused"`
	// HostsCreated and HostsSkipped count hosts; a host is skipped when its
	// group already has one with the same name and address.
	HostsCreated int `json:"hostsCreated"`
	HostsSkipped int `json:"hostsSkipped"`
	// CommandsLeftOut lists the commands of the export not imported.
	CommandsLeftOut []string `json:"commandsLeftOut"`
}

// templateSettings drops what only makes sense on this computer or is a
// secret: vault keys, jump host IDs (exported by name), local themes, the
// Wake-on-LAN address and the knock sequence.
func templateSettings(s settings.Settings) settings.Settings {
	s.IdentityID = nil
	s.CredentialPlugin = nil // a configuration of this computer
	s.JumpChain = nil
	s.TerminalThemeID = nil
	s.MACAddress = nil
	s.WakeBroadcast = nil
	s.KnockSequence = nil
	return s
}

// ExportTemplate returns the group groupID and its subgroups, or every
// group when groupID is empty; withHosts adds their hosts.
func ExportTemplate(inv Inventory, groupID string, withHosts bool) (Template, error) {
	return ExportTemplateKeeping(inv, groupID, withHosts, nil)
}

// NeedPrefix starts a credential reference to a plugin configuration that
// the computer receiving it may not have: the rest is what it needs (the
// plugin, the configuration's name, its shareable settings, as JSON). Its
// broker fails with what to set up; a receiving computer that has such a
// configuration replaces the reference with it.
const NeedPrefix = "need:"

// CredentialRefs maps a credential reference of this computer to the one an
// export carries: "" leaves it out.
type CredentialRefs func(ref string) string

// ExportTemplateKeeping is ExportTemplate with the credential settings that
// refs gives (team logins, valid on every member's computer, or a plugin
// configuration described by what it needs).
func ExportTemplateKeeping(inv Inventory, groupID string, withHosts bool, refs CredentialRefs) (Template, error) {
	clean := func(s settings.Settings) settings.Settings {
		cred := s.CredentialPlugin
		s = templateSettings(s)
		s.CredentialPlugin = mapRef(cred, refs)
		return s
	}
	children := map[string][]Group{}
	hostsIn := map[string][]Host{}
	names := map[string]string{}
	found := groupID == ""
	for _, g := range inv.Groups {
		children[g.ParentID] = append(children[g.ParentID], g)
		if g.ID == groupID {
			found = true
		}
	}
	for _, h := range inv.Hosts {
		hostsIn[h.GroupID] = append(hostsIn[h.GroupID], h)
		names[h.ID] = h.Name
	}
	if !found {
		return Template{}, errs.New(ErrGroupNotFound, errs.Params{"id": groupID})
	}
	jumps := func(chain []string) []string {
		var out []string
		for _, id := range chain {
			if n, ok := names[id]; ok {
				out = append(out, n)
			}
		}
		return out
	}
	var build func(g Group) TemplateGroup
	build = func(g Group) TemplateGroup {
		tg := TemplateGroup{Name: g.Name, Color: g.Color, Settings: clean(g.Settings), Jumps: jumps(g.Settings.JumpChain)}
		if withHosts {
			for _, h := range hostsIn[g.ID] {
				tg.Hosts = append(tg.Hosts, TemplateHost{
					Name: h.Name, Hostname: h.Hostname, Tags: h.Tags,
					Settings: clean(h.Settings), Jumps: jumps(h.Settings.JumpChain),
				})
			}
		}
		for _, c := range children[g.ID] {
			tg.Groups = append(tg.Groups, build(c))
		}
		return tg
	}
	t := Template{Kind: TemplateKind, Version: 1, Groups: []TemplateGroup{}}
	for _, g := range inv.Groups {
		if (groupID == "" && g.ParentID == "") || g.ID == groupID {
			t.Groups = append(t.Groups, build(g))
		}
	}
	return t, nil
}

// MarshalTemplate renders an export as indented JSON.
func MarshalTemplate(t Template) string {
	b, _ := json.MarshalIndent(t, "", "  ")
	return string(b) + "\n"
}

// ParseTemplate reads an export made by MarshalTemplate.
func ParseTemplate(text string) (Template, error) {
	var t Template
	if err := json.Unmarshal([]byte(strings.TrimSpace(text)), &t); err != nil || t.Kind != TemplateKind || t.Version != 1 {
		return Template{}, errs.New(ErrTemplateInvalid, nil)
	}
	var check func(gs []TemplateGroup) bool
	check = func(gs []TemplateGroup) bool {
		for _, g := range gs {
			if strings.TrimSpace(g.Name) == "" || !check(g.Groups) {
				return false
			}
			for _, h := range g.Hosts {
				if strings.TrimSpace(h.Name) == "" || strings.TrimSpace(h.Hostname) == "" {
					return false
				}
			}
		}
		return true
	}
	if len(t.Groups) == 0 || !check(t.Groups) {
		return Template{}, errs.New(ErrTemplateInvalid, nil)
	}
	return t, nil
}

// ImportTemplate creates the export's groups and hosts under parentID
// (empty for the top level). A group whose name is already used in the
// same place is reused, settings untouched, and receives what it lacks; a
// host already in its group with the same name and address is skipped.
// Jump hosts are linked by name once every host exists.
func (r *Repo) ImportTemplate(ctx context.Context, parentID string, t Template) (TemplateResult, error) {
	var res TemplateResult
	if err := r.requireGroup(ctx, parentID); err != nil {
		return res, err
	}
	inv, err := r.List(ctx)
	if err != nil {
		return res, err
	}
	existing := map[string]map[string]string{} // parent → lower name → id
	for _, g := range inv.Groups {
		if existing[g.ParentID] == nil {
			existing[g.ParentID] = map[string]string{}
		}
		existing[g.ParentID][strings.ToLower(g.Name)] = g.ID
	}
	hostKey := func(group, name, hostname string) string {
		return group + "\x00" + strings.ToLower(name) + "\x00" + strings.ToLower(hostname)
	}
	haveHost := map[string]bool{}
	byName := map[string]string{} // lower host name → id, for jump hosts
	for _, h := range inv.Hosts {
		haveHost[hostKey(h.GroupID, h.Name, h.Hostname)] = true
		byName[strings.ToLower(h.Name)] = h.ID
	}

	// Created items that name jump hosts, linked at the end.
	type pendingGroup struct {
		g     Group
		jumps []string
	}
	type pendingHost struct {
		h     Host
		jumps []string
	}
	var groupJumps []pendingGroup
	var hostJumps []pendingHost

	var add func(parent string, gs []TemplateGroup) error
	add = func(parent string, gs []TemplateGroup) error {
		for _, tg := range gs {
			id, ok := existing[parent][strings.ToLower(strings.TrimSpace(tg.Name))]
			if ok {
				res.Reused++
			} else {
				g, err := r.CreateGroup(ctx, GroupInput{ParentID: parent, Name: tg.Name, Color: tg.Color, Settings: templateSettings(tg.Settings)})
				if err != nil {
					return err
				}
				id = g.ID
				res.Created++
				if len(tg.Jumps) > 0 {
					groupJumps = append(groupJumps, pendingGroup{g, tg.Jumps})
				}
			}
			for _, th := range tg.Hosts {
				k := hostKey(id, strings.TrimSpace(th.Name), strings.TrimSpace(th.Hostname))
				if haveHost[k] {
					res.HostsSkipped++
					continue
				}
				h, err := r.CreateHost(ctx, HostInput{GroupID: id, Name: th.Name, Hostname: th.Hostname, Tags: th.Tags, Settings: templateSettings(th.Settings)})
				if err != nil {
					return err
				}
				haveHost[k] = true
				byName[strings.ToLower(h.Name)] = h.ID
				res.HostsCreated++
				if len(th.Jumps) > 0 {
					hostJumps = append(hostJumps, pendingHost{h, th.Jumps})
				}
			}
			if err := add(id, tg.Groups); err != nil {
				return err
			}
		}
		return nil
	}
	if err := add(parentID, t.Groups); err != nil {
		return res, err
	}

	chain := func(names []string, self string) []string {
		var ids []string
		for _, n := range names {
			if id, ok := byName[strings.ToLower(n)]; ok && id != self {
				ids = append(ids, id)
			}
		}
		return ids
	}
	for _, p := range groupJumps {
		if ids := chain(p.jumps, ""); len(ids) > 0 {
			p.g.Settings.JumpChain = ids
			if _, err := r.UpdateGroup(ctx, p.g.ID, GroupInput{ParentID: p.g.ParentID, Name: p.g.Name, Color: p.g.Color, Settings: p.g.Settings}); err != nil {
				return res, err
			}
		}
	}
	for _, p := range hostJumps {
		if ids := chain(p.jumps, p.h.ID); len(ids) > 0 {
			p.h.Settings.JumpChain = ids
			if _, err := r.UpdateHost(ctx, p.h.ID, HostInput{GroupID: p.h.GroupID, Name: p.h.Name, Hostname: p.h.Hostname, Tags: p.h.Tags, Settings: p.h.Settings}); err != nil {
				return res, err
			}
		}
	}
	return res, nil
}

// ExportHosts returns the hosts ids and the jump hosts they go through
// (set on them or on their groups, at any depth), as template hosts with
// their effective settings: hosts shared without their groups, for
// something that needs them on another computer (an environment shared
// with a team). As in a template, secrets and settings of this computer
// are left out, and so are user names (each person has their own); keep
// gives the credential settings (see ExportTemplateKeeping).
func (r *Repo) ExportHosts(ctx context.Context, ids []string, refs CredentialRefs) ([]TemplateHost, error) {
	inv, err := r.List(ctx)
	if err != nil {
		return nil, err
	}
	byID := map[string]Host{}
	for _, h := range inv.Hosts {
		byID[h.ID] = h
	}
	var out []TemplateHost
	seen := map[string]bool{}
	queue := append([]string{}, ids...)
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		h, ok := byID[id]
		if !ok || seen[id] {
			continue
		}
		seen[id] = true
		chain, err := r.Chain(ctx, h.GroupID)
		if err != nil {
			return nil, err
		}
		// The host's and its groups' values, not the built-in defaults.
		s := settings.Resolve(append([]settings.Level{{ID: h.ID, Settings: h.Settings}}, chain[:len(chain)-1]...)...).Settings
		var jumps []string
		for _, j := range s.JumpChain {
			if jh, ok := byID[j]; ok && j != id {
				jumps = append(jumps, jh.Name)
				queue = append(queue, j)
			}
		}
		cred := s.CredentialPlugin
		s = templateSettings(s)
		s.CredentialPlugin = mapRef(cred, refs)
		s.User = nil
		out = append(out, TemplateHost{Name: h.Name, Hostname: h.Hostname, Tags: h.Tags, Settings: s, Jumps: jumps})
	}
	return out, nil
}

// KeepLocalSettings returns shared settings with what stays this
// computer's kept from old: the user name, the key, the credential plugin
// (when the shared one sets none), the theme, Wake-on-LAN and knocking.
func KeepLocalSettings(old, shared settings.Settings) settings.Settings {
	shared.User = old.User
	shared.IdentityID = old.IdentityID
	if shared.CredentialPlugin == nil {
		shared.CredentialPlugin = old.CredentialPlugin
	}
	shared.TerminalThemeID = old.TerminalThemeID
	shared.MACAddress = old.MACAddress
	shared.WakeBroadcast = old.WakeBroadcast
	shared.KnockSequence = old.KnockSequence
	return shared
}

func mapRef(ref *string, refs CredentialRefs) *string {
	if ref == nil || refs == nil {
		return nil
	}
	if out := refs(*ref); out != "" {
		return &out
	}
	return nil
}

// MapCredentialRefs returns g with the credential references of its
// settings, hosts and subgroups replaced by fn (a receiving computer
// resolving NeedPrefix references to its own configurations).
func (g TemplateGroup) MapCredentialRefs(fn func(ref string) string) TemplateGroup {
	g.Settings = mapSettingsRef(g.Settings, fn)
	hs := make([]TemplateHost, len(g.Hosts))
	for i, h := range g.Hosts {
		h.Settings = mapSettingsRef(h.Settings, fn)
		hs[i] = h
	}
	g.Hosts = hs
	gs := make([]TemplateGroup, len(g.Groups))
	for i, sub := range g.Groups {
		gs[i] = sub.MapCredentialRefs(fn)
	}
	g.Groups = gs
	return g
}

// MapHostCredentialRefs is MapCredentialRefs for hosts alone.
func MapHostCredentialRefs(list []TemplateHost, fn func(ref string) string) []TemplateHost {
	out := make([]TemplateHost, len(list))
	for i, h := range list {
		h.Settings = mapSettingsRef(h.Settings, fn)
		out[i] = h
	}
	return out
}

func mapSettingsRef(s settings.Settings, fn func(string) string) settings.Settings {
	if s.CredentialPlugin != nil && fn != nil {
		ref := fn(*s.CredentialPlugin)
		s.CredentialPlugin = &ref
	}
	return s
}
