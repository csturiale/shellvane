package environments

import (
	"context"
	"strings"
	"testing"

	"github.com/csturiale/shellvane/core/errs"
	"github.com/csturiale/shellvane/core/store"
)

// An environment as an export holds it, like those a team writes by hand
// for its clusters.
func shopPrd() Environment {
	return Environment{
		Name:        "GKE shop prd",
		Description: "GKE cluster shop (prd) in shop-prd-001, through bastion-a",
		Variables:   []Variable{{Name: "googleEmail", Personal: true}},
		Gcloud:      "prd",
		Login: LocalLogin{
			Check:   "gcloud auth print-access-token",
			Login:   "gcloud auth login {{googleEmail}}",
			Prepare: `gcloud container clusters get-credentials "$n" --project shop-prd-001 && kubectl config set-context shop-prd --cluster="gke_shop-prd-001_europe_$n"`,
		},
		Remote:    Remote{HostID: "bastion-a"},
		TunnelIDs: []string{"bastion-a SOCKS 10900"},
		LocalKube: LocalKube{Context: "shop-prd", TunnelID: "bastion-a SOCKS 10900", Terminals: 1},
	}
}

func TestParametrizeAndRender(t *testing.T) {
	values := map[string]string{"app": "shop", "stage": "prd", "project": "shop-prd-001", "jump": "bastion-a", "port": "10900"}
	tpl := Parametrize(shopPrd(), values)
	if tpl.Name != "GKE {{app}} {{stage}}" {
		t.Fatalf("name %q", tpl.Name)
	}
	if want := `--project {{project}} && kubectl config set-context {{app}}-{{stage}} --cluster="gke_{{project}}_europe_$n"`; !strings.Contains(tpl.Login.Prepare, want) {
		t.Fatalf("prepare %q", tpl.Login.Prepare)
	}
	if tpl.Remote.HostID != "{{jump}}" || tpl.TunnelIDs[0] != "{{jump}} SOCKS {{port}}" || tpl.Gcloud != "{{stage}}" {
		t.Fatalf("names: %q %q %q", tpl.Remote.HostID, tpl.TunnelIDs, tpl.Gcloud)
	}
	if tpl.Login.Login != "gcloud auth login {{googleEmail}}" {
		t.Fatalf("a variable must stay: %q", tpl.Login.Login)
	}

	g := Generator{Name: "GKE", Template: tpl, Params: []string{"app", "stage", "project", "jump", "port"},
		Rows: []map[string]string{
			values,
			{"app": "pay", "stage": "qat", "project": "prj-pay-qat-002", "jump": "bastion-b", "port": "10910"},
		},
		Tunnel: &GeneratorTunnel{Host: "{{jump}}", Port: "{{port}}", Name: "{{jump}} SOCKS {{port}}"}}
	if err := g.Check(); err != nil {
		t.Fatal(err)
	}
	pay := g.Render(g.Rows[1])
	if pay.Name != "GKE pay qat" || pay.Gcloud != "qat" || pay.LocalKube.Context != "pay-qat" || pay.TunnelIDs[0] != "bastion-b SOCKS 10910" ||
		!strings.Contains(pay.Login.Prepare, "--project prj-pay-qat-002") || pay.Login.Login != "gcloud auth login {{googleEmail}}" {
		t.Fatalf("pay qat: %+v", pay)
	}
	// The first row gives back the environment it came from.
	if back := g.Render(g.Rows[0]); back.Login.Prepare != shopPrd().Login.Prepare || back.Description != shopPrd().Description {
		t.Fatalf("round trip: %q", back.Login.Prepare)
	}
	if host, port, name := g.TunnelOf(g.Rows[1]); host != "bastion-b" || port != 10910 || name != "bastion-b SOCKS 10910" {
		t.Fatalf("tunnel %q %d %q", host, port, name)
	}
}

func TestGeneratorCheck(t *testing.T) {
	tpl := Parametrize(shopPrd(), map[string]string{"app": "shop"})
	ok := Generator{Name: "G", Template: tpl, Params: []string{"app"}, Rows: []map[string]string{{"app": "shop"}, {"app": "pay"}}}
	if err := ok.Check(); err != nil {
		t.Fatal(err)
	}
	for name, g := range map[string]Generator{
		"no value":       {Name: "G", Template: tpl, Params: []string{"app"}, Rows: []map[string]string{{"app": ""}}},
		"same name":      {Name: "G", Template: tpl, Params: []string{"app"}, Rows: []map[string]string{{"app": "shop"}, {"app": "shop"}}},
		"bad param":      {Name: "G", Template: tpl, Params: []string{"a b"}, Rows: []map[string]string{{"a b": "x"}}},
		"variable clash": {Name: "G", Template: tpl, Params: []string{"googleEmail"}, Rows: []map[string]string{{"googleEmail": "x"}}},
		"bad port": {Name: "G", Template: tpl, Params: []string{"app"}, Rows: []map[string]string{{"app": "shop"}},
			Tunnel: &GeneratorTunnel{Host: "bastion-a", Port: "{{app}}", Name: "t"}},
	} {
		if err := g.Check(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestGeneratorPlan(t *testing.T) {
	tpl := Parametrize(shopPrd(), map[string]string{"app": "shop"})
	g := Generator{Name: "G", Template: tpl, Params: []string{"app"},
		Rows:  []map[string]string{{"app": "shop"}, {"app": "pay"}, {"app": "cart"}},
		Links: map[string]GeneratedLink{"GKE shop prd": {Environment: "e1"}, "GKE old prd": {Environment: "e9"}}}
	existing := []Environment{{ID: "e1", Name: "GKE shop prd"}, {ID: "e2", Name: "GKE pay prd"}, {ID: "e9", Name: "GKE old prd"}}
	p := g.Plan(existing)
	if strings.Join(p.Update, ",") != "GKE shop prd" || strings.Join(p.Adopt, ",") != "GKE pay prd" ||
		strings.Join(p.Create, ",") != "GKE cart prd" || strings.Join(p.Delete, ",") != "GKE old prd" {
		t.Fatalf("plan %+v", p)
	}
}

func TestGeneratorRepo(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	r := NewGenerators(db)
	g := Generator{Name: "GKE", Template: Parametrize(shopPrd(), map[string]string{"app": "shop"}), Params: []string{"app"}, Rows: []map[string]string{{"app": "shop"}}}
	saved, err := r.Save(ctx, g)
	if err != nil || saved.ID == "" {
		t.Fatalf("save: %+v, %v", saved, err)
	}
	got, err := r.Get(ctx, saved.ID)
	if err != nil || got.Template.Name != "GKE {{app}} prd" {
		t.Fatalf("get: %+v, %v", got.Template.Name, err)
	}
	if _, err := r.Save(ctx, Generator{Name: "gke", Template: g.Template, Params: g.Params, Rows: g.Rows}); errs.CodeOf(err) != ErrDuplicate {
		t.Fatalf("duplicate name: %v", err)
	}
	if list, _ := r.List(ctx); len(list) != 1 {
		t.Fatalf("list %d", len(list))
	}
	r.Delete(ctx, saved.ID)
	if _, err := r.Get(ctx, saved.ID); errs.CodeOf(err) != ErrGeneratorNotFound {
		t.Fatalf("deleted: %v", err)
	}
}

// Every built-in model is valid as it comes, its example row included.
func TestPresetsAreValid(t *testing.T) {
	for _, p := range Presets() {
		if err := p.Generator.Check(); err != nil {
			t.Errorf("%s: %v", p.ID, err)
		}
		row := p.Generator.Rows[0]
		if n := p.Generator.Render(row).Name; strings.Contains(n, "{{") {
			t.Errorf("%s: name %q", p.ID, n)
		}
		if got := TemplateParams(p.Generator.Template, nil); len(got) == 0 {
			t.Errorf("%s: no parameters in the model", p.ID)
		}
	}
}

// A host needs a name in every row (an address only to be saved).
func TestGeneratorHostCheck(t *testing.T) {
	g := Generator{Name: "g", Template: Environment{Name: "{{s}}"}, Params: []string{"s"},
		Rows: []map[string]string{{"s": "a"}}, Host: &GeneratorHost{Name: "{{s}}", Address: "", Port: "22"}}
	if err := g.Check(); err != nil {
		t.Fatalf("an existing host needs no address: %v", err)
	}
	g.Host.Name = ""
	if err := g.Check(); err == nil {
		t.Fatal("a host without name must be refused")
	}
	g.Host.Name = "{{s}}"
	g.Host.Address = "10.0.0.12"
	g.Host.Port = "x"
	if err := g.Check(); err == nil {
		t.Fatal("a bad port must be refused")
	}
	g.Host.Port = ""
	if err := g.Check(); err != nil {
		t.Fatal(err)
	}
}

// A generator written as a model file and read back is the same model,
// its first row as the example.
func TestModelRoundTrip(t *testing.T) {
	g := Presets()[0].Generator
	g.Rows = append(g.Rows, map[string]string{"stage": "qat"})
	g.Links = map[string]GeneratedLink{"x": {Environment: "e1"}}
	text, err := ModelText(ModelOf(g))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text, "e1") || !strings.Contains(text, "shellvaneModel: 1") {
		t.Fatalf("model text:\n%s", text)
	}
	m, err := ParseModel(text)
	if err != nil {
		t.Fatal(err)
	}
	back := m.Generator()
	if len(back.Rows) != 1 || back.Rows[0]["project"] != "shop-prd" || back.Host == nil || back.Tunnel == nil || back.Template.LocalKube.Context != g.Template.LocalKube.Context {
		t.Fatalf("back: %+v", back)
	}
	for _, bad := range []string{"name: x\n", "shellvaneModel: 2\nname: x\n", "shellvaneModel: 1\nname: x\nparams: [a]\nexample: {}\ntemplate: {name: \"{{a}}\"}\n", "shellvaneModel: [\n"} {
		if _, err := ParseModel(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
