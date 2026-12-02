package environments

import (
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/csturiale/shellvane/core/errs"
)

// ErrModelInvalid: a model file that cannot be used (detail says why).
const ErrModelInvalid errs.Code = "environments.modelInvalid"

// ModelFormat is the version of the model file format.
const ModelFormat = 1

// maxModel bounds a model file.
const maxModel = 256 << 10

// Model is a generator without its rows and links, to share as a file or
// in a plugin: a model, its parameters with an example row, and the
// tunnel and host made for each row. Example values must be made up: a
// model is meant to be published.
type Model struct {
	Format      int               `yaml:"shellvaneModel"`
	ID          string            `yaml:"id,omitempty"`
	Name        string            `yaml:"name"`
	Description string            `yaml:"description,omitempty"`
	Params      []string          `yaml:"params"`
	Example     map[string]string `yaml:"example"`
	Tunnel      *GeneratorTunnel  `yaml:"tunnel,omitempty"`
	Host        *GeneratorHost    `yaml:"host,omitempty"`
	Template    Environment       `yaml:"template"`
}

// ModelOf is g as a model: its first row is the example.
func ModelOf(g Generator) Model {
	m := Model{Format: ModelFormat, Name: g.Name, Params: g.Params, Tunnel: g.Tunnel, Host: g.Host, Template: g.Template}
	if len(g.Rows) > 0 {
		m.Example = g.Rows[0]
	}
	return m
}

// Generator is a new generator from the model, its example as first row.
func (m Model) Generator() Generator {
	row := map[string]string{}
	for _, p := range m.Params {
		row[p] = m.Example[p]
	}
	return Generator{Name: m.Name, Template: m.Template, Params: m.Params, Rows: []map[string]string{row}, Tunnel: m.Tunnel, Host: m.Host}
}

// ModelText writes a model file.
func ModelText(m Model) (string, error) {
	m.Format = ModelFormat
	b, err := yaml.Marshal(m)
	return string(b), err
}

// ParseModel reads and checks a model file.
func ParseModel(text string) (Model, error) {
	bad := func(detail string) (Model, error) {
		return Model{}, errs.New(ErrModelInvalid, errs.Params{"detail": detail})
	}
	if len(text) > maxModel {
		return bad("size")
	}
	var m Model
	if err := yaml.Unmarshal([]byte(text), &m); err != nil {
		return Model{}, errs.Wrap(err, ErrModelInvalid, errs.Params{"detail": "yaml"})
	}
	switch {
	case m.Format != ModelFormat:
		return bad("shellvaneModel")
	case strings.TrimSpace(m.Name) == "":
		return bad("name")
	}
	m.Name = strings.TrimSpace(m.Name)
	if err := m.Generator().Check(); err != nil {
		return Model{}, err
	}
	return m, nil
}
