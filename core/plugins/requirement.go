package plugins

import "strings"

// Requirement is a plugin configuration that something shared needs (an
// environment's login password, a host group's credentials): the plugin,
// the configuration's name, and the settings that can go to someone else.
// Secrets, paths of this computer and personal values (a user name, an
// e-mail) never do: whoever receives it adds their own.
type Requirement struct {
	Plugin   string            `json:"plugin" yaml:"plugin"`
	Name     string            `json:"name" yaml:"name"`
	Settings map[string]string `json:"settings,omitempty" yaml:"settings,omitempty"`
}

// Shareable tells whether a setting may go with a shared configuration.
func (s Setting) Shareable() bool {
	return !s.Secret && !s.Personal && s.Kind == ""
}

// RequirementOf is what cfg, a configuration of plugin m, can share.
func RequirementOf(cfg Config, m Manifest) Requirement {
	r := Requirement{Plugin: cfg.PluginID, Name: cfg.Name}
	for _, st := range m.Settings {
		if v := strings.TrimSpace(cfg.Settings[st.Key]); v != "" && st.Shareable() {
			if r.Settings == nil {
				r.Settings = map[string]string{}
			}
			r.Settings[st.Key] = v
		}
	}
	return r
}

// Clean keeps only the settings m declares as shareable: a requirement
// comes from someone else and must not set a secret, a path or a value of
// this person.
func (r Requirement) Clean(m Manifest) Requirement {
	out := Requirement{Plugin: r.Plugin, Name: strings.TrimSpace(r.Name)}
	for _, st := range m.Settings {
		if v := strings.TrimSpace(r.Settings[st.Key]); v != "" && st.Shareable() {
			if out.Settings == nil {
				out.Settings = map[string]string{}
			}
			out.Settings[st.Key] = v
		}
	}
	return out
}

// Matches tells whether cfg can serve r: the same plugin, and either the
// same name or the same shared settings (a colleague may have named it
// otherwise).
func (r Requirement) Matches(cfg Config, m Manifest) bool {
	if cfg.PluginID != r.Plugin {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(cfg.Name), strings.TrimSpace(r.Name)) {
		return true
	}
	mine := RequirementOf(cfg, m).Settings
	if len(r.Settings) == 0 || len(mine) != len(r.Settings) {
		return false
	}
	for k, v := range r.Settings {
		if mine[k] != v {
			return false
		}
	}
	return true
}
