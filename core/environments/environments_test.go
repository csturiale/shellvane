package environments

import (
	"context"
	"strings"
	"testing"

	"github.com/csturiale/shellvane/core/errs"
	"github.com/csturiale/shellvane/core/plugins"
	"github.com/csturiale/shellvane/core/store"
)

func TestRepoAndYAML(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	r := New(db)
	e, err := r.Save(ctx, Environment{
		Name:      " GKE prod ",
		Variables: []Variable{{Name: "project", Default: "acme-prod"}},
		Login:     LocalLogin{Check: "gcloud auth print-access-token", Login: "gcloud auth login"},
		Remote:    Remote{HostID: "h1", Terminal: true, Script: []string{"gcloud config set project {{project}}"}},
		TunnelIDs: []string{"t1"},
		LocalKube: LocalKube{Context: "gke_prod", TunnelID: "t1", Terminals: 1},
	})
	if err != nil || e.ID == "" || e.Name != "GKE prod" {
		t.Fatalf("save = %+v, %v", e, err)
	}
	if _, err := r.Save(ctx, Environment{Name: "gke PROD"}); errs.CodeOf(err) != ErrDuplicate {
		t.Fatalf("duplicate: %v", err)
	}
	got, _ := r.Get(ctx, e.ID)
	if got.Remote.Script[0] != "gcloud config set project {{project}}" || got.LocalKube.TunnelID != "t1" {
		t.Fatalf("get = %+v", got)
	}

	names := map[string]string{"h1": "bastion", "t1": "gke-socks"}
	text, err := Export(got, func(_, id string) string { return names[id] })
	if err != nil || !strings.Contains(text, "host: bastion") || !strings.Contains(text, "- gke-socks") {
		t.Fatalf("yaml:\n%s", text)
	}
	ids := map[string]string{"bastion": "h9", "gke-socks": "t9"}
	in, err := Import(text, func(_, n string) string { return ids[n] })
	if err != nil || in.ID != "" || in.Remote.HostID != "h9" || in.TunnelIDs[0] != "t9" || in.LocalKube.TunnelID != "t9" {
		t.Fatalf("import = %+v, %v", in, err)
	}
	if err := r.Delete(ctx, e.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := Import("name: [", nil); errs.CodeOf(err) != ErrInvalid {
		t.Fatal("bad yaml accepted")
	}
}

func TestExpand(t *testing.T) {
	got := Expand("gcloud --project {{project}} {{ zone }} {{other}}", map[string]string{"project": "p1", "zone": "z1"})
	if got != "gcloud --project p1 z1 {{other}}" {
		t.Fatal(got)
	}
}

// The login secret's plugin configuration travels by name, the gcloud
// profile as it is; the profile is cleaned for use as a folder name.
func TestLoginSecretAndGcloudProfile(t *testing.T) {
	e := normalize(Environment{Name: "prod", Gcloud: " ../prod admin ",
		Login: LocalLogin{Secret: LoginSecret{Source: "cfg-1", Address: "accounts.google.com", User: "alice@example.com"}}})
	if e.Gcloud != "prod-admin" {
		t.Fatalf("profile = %q", e.Gcloud)
	}
	text, err := Export(e, func(kind, id string) string {
		if kind == "plugin" && id == "cfg-1" {
			return "CyberArk prod"
		}
		return ""
	})
	if err != nil || !strings.Contains(text, "source: CyberArk prod") || !strings.Contains(text, "gcloud: prod-admin") {
		t.Fatalf("yaml:\n%s", text)
	}
	in, err := Import(text, func(kind, name string) string {
		if kind == "plugin" && name == "CyberArk prod" {
			return "cfg-9"
		}
		return ""
	})
	// The account's user is one person's own: a personal variable.
	if err != nil || in.Login.Secret.Source != "cfg-9" || in.Login.Secret.User != "{{user}}" || strings.Contains(text, "alice@example.com") || in.Gcloud != "prod-admin" {
		t.Fatalf("import = %+v, %v", in, err)
	}
	for in, want := range map[string]string{"": "", "dev": "dev", "a/b": "a-b", "...": ""} {
		if got := GcloudProfile(in); got != want {
			t.Errorf("GcloudProfile(%q) = %q, want %q", in, got, want)
		}
	}
}

// Personal variables travel without a value: each person has their own.
func TestPersonalVariablesAreNotExported(t *testing.T) {
	e := normalize(Environment{Name: "prod", Variables: []Variable{
		{Name: "googleEmail", Default: "alice@example.com", Personal: true},
		{Name: "region", Default: "europe-west8"},
	}})
	text, err := Export(e, func(string, string) string { return "" })
	if err != nil || strings.Contains(text, "alice@example.com") || !strings.Contains(text, "personal: true") || !strings.Contains(text, "europe-west8") {
		t.Fatalf("yaml:\n%s", text)
	}
	if e.Variables[0].Default != "alice@example.com" {
		t.Fatal("export changed the environment")
	}
	in, err := Import(text, func(string, string) string { return "" })
	if err != nil || !in.Variables[0].Personal || in.Variables[0].Default != "" {
		t.Fatalf("import = %+v, %v", in.Variables, err)
	}
}

func TestImportKeepsWhatThisComputerLacks(t *testing.T) {
	text := "name: Shop\nremote:\n  host: jump\n  terminal: true\ntunnels:\n  - db\n  - api\nlocalKube:\n  context: shop-prd\n  tunnel: api\n  terminals: 1\n"
	have := map[string]string{"tunnel/db": "t-db"}
	e, err := Import(text, func(kind, name string) string { return have[kind+"/"+name] })
	if err != nil {
		t.Fatal(err)
	}
	want := []MissingRef{{Kind: MissingHost, Name: "jump"}, {Kind: MissingTunnel, Name: "api"}, {Kind: MissingKubeTunnel, Name: "api"}}
	if len(e.TunnelIDs) != 1 || e.TunnelIDs[0] != "t-db" || len(e.Missing) != 3 {
		t.Fatalf("imported %+v, missing %+v", e.TunnelIDs, e.Missing)
	}
	for i, m := range want {
		if e.Missing[i] != m {
			t.Fatalf("missing[%d] = %+v, want %+v", i, e.Missing[i], m)
		}
	}
	// Exported again, the missing ones go on by name.
	out, _ := Export(e, func(kind, id string) string {
		if id == "t-db" {
			return "db"
		}
		return ""
	})
	again, _ := Import(out, func(kind, name string) string { return have[kind+"/"+name] })
	if len(again.Missing) != 3 {
		t.Fatalf("re-export lost them: %s", out)
	}
	// Choosing a host in the editor clears that one.
	e.Remote.HostID = "h-1"
	if n := normalize(e); len(n.Missing) != 2 {
		t.Fatalf("after choosing the host: %+v", n.Missing)
	}
}

// The login password's plugin configuration travels with its shareable
// settings: a computer that has one serving it links it (by name or by the
// same settings), another one keeps what it needs to set one up.
func TestPluginRequirementTravels(t *testing.T) {
	e := Environment{Name: "Shop", Login: LocalLogin{Secret: LoginSecret{Source: "cfg-1", User: "a123456"}}}
	req := &plugins.Requirement{Plugin: "cyberark", Name: "CyberArk shop", Settings: map[string]string{"url": "https://vault.example.com", "authMethod": "SAML"}}
	text, err := ExportWith(e, func(kind, id string) string {
		if kind == "plugin" && id == "cfg-1" {
			return "CyberArk shop"
		}
		return ""
	}, func(id string) *plugins.Requirement { return req })
	if err != nil || !strings.Contains(text, "requires:") || !strings.Contains(text, "authMethod: SAML") {
		t.Fatalf("export:\n%s", text)
	}

	// Another name here, same settings: linked.
	got, err := ImportWith(text, func(string, string) string { return "" }, func(r plugins.Requirement) string {
		if r.Plugin == "cyberark" && r.Settings["url"] == "https://vault.example.com" {
			return "mine"
		}
		return ""
	})
	if err != nil || got.Login.Secret.Source != "mine" || len(got.Missing) != 0 || got.Login.Secret.Requires != nil {
		t.Fatalf("matched: %+v, missing %+v", got.Login.Secret, got.Missing)
	}

	// Nothing here: missing, with what it takes to set it up.
	got, _ = ImportWith(text, func(string, string) string { return "" }, func(plugins.Requirement) string { return "" })
	if len(got.Missing) != 1 || got.Missing[0].Kind != MissingPlugin || got.Missing[0].Plugin == nil || got.Missing[0].Plugin.Settings["authMethod"] != "SAML" {
		t.Fatalf("missing: %+v", got.Missing)
	}
	// Exported again from there, the requirement goes on.
	again, _ := ExportWith(got, func(string, string) string { return "" }, nil)
	if !strings.Contains(again, "source: CyberArk shop") || !strings.Contains(again, "url: https://vault.example.com") {
		t.Fatalf("re-export:\n%s", again)
	}
}

// A Safe written as a value is one person's own: the export asks each
// person for theirs instead of sharing it.
func TestExportMakesTheSafePersonal(t *testing.T) {
	none := func(string, string) string { return "" }
	e := Environment{Name: "Shop", Variables: []Variable{{Name: "safe", Default: "x"}},
		Login: LocalLogin{Secret: LoginSecret{Source: "cfg", User: "a123456", Safe: "ADM_a123456"}}}
	text, err := Export(e, none)
	if err != nil || strings.Contains(text, "a123456") || !strings.Contains(text, "safe: '{{safe2}}'") || !strings.Contains(text, "user: '{{user}}'") {
		t.Fatalf("export:\n%s", text)
	}
	got, err := Import(text, none)
	if err != nil || got.Login.Secret.Safe != "{{safe2}}" || got.Login.Secret.User != "{{user}}" {
		t.Fatalf("import: %+v, %v", got.Login.Secret, err)
	}
	personal := 0
	for _, v := range got.Variables {
		if (v.Name == "safe2" || v.Name == "user") && v.Personal && v.Default == "" {
			personal++
		}
	}
	if personal != 2 {
		t.Fatalf("no personal variable: %+v", got.Variables)
	}
	if e.Login.Secret.Safe != "ADM_a123456" {
		t.Fatal("the author's own environment changed")
	}
	// Already a variable: as it is.
	e.Login.Secret.Safe = "{{team_safe}}"
	if text, _ := Export(e, none); !strings.Contains(text, "{{team_safe}}") || strings.Contains(text, "safe2") {
		t.Fatalf("variable safe:\n%s", text)
	}
}
