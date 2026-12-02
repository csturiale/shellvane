package app

import (
	"context"
	"strings"
	"testing"

	"github.com/csturiale/shellvane/core/environments"
	"github.com/csturiale/shellvane/core/errs"
	"github.com/csturiale/shellvane/core/hosts"
	"github.com/csturiale/shellvane/core/plugins"
	"github.com/csturiale/shellvane/core/store"
	"github.com/csturiale/shellvane/core/tunnel"
	"github.com/csturiale/shellvane/core/vault"
	"github.com/csturiale/shellvane/core/workspaces"
)

// pamFake is a credential plugin with each kind of setting.
type pamFake struct{ plugins.Base }

func (pamFake) Manifest() plugins.Manifest {
	return plugins.Manifest{ID: "pam", Name: "PAM", BuiltIn: true, Capabilities: []string{plugins.CapCredentials},
		Settings: []plugins.Setting{
			{Key: "url"}, {Key: "authMethod"},
			{Key: "username", Personal: true},
			{Key: "password", Secret: true},
			{Key: "clientCert", Kind: "file"},
		}}
}

// A shared environment's login needs a plugin configuration this computer
// lacks: it is set up from the shared settings (never personal values,
// secrets or paths) and linked to the environments that wait for it.
func TestPluginRequirementSetUpAndLink(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	v := vault.New(db, vault.KDFParams{Time: 1, Memory: 1024, Threads: 1})
	configs := plugins.NewConfigs(db)
	ps := NewPluginService(plugins.NewRegistry(pamFake{}), configs, hosts.New(db), v, "")
	envs := NewEnvironmentService(environments.New(db), hosts.New(db), tunnel.NewRepo(db), workspaces.New(db))
	EnableEnvironmentLogin(envs, nil, configs, t.TempDir())
	EnablePluginRequirements(envs, ps)

	// The author's side: what its configuration shares.
	if err := ps.Install(ctx, "pam"); err != nil {
		t.Fatal(err)
	}
	mine, err := configs.Save(ctx, plugins.Config{PluginID: "pam", Name: "PAM shop", Settings: map[string]string{
		"url": "https://vault.example.com", "authMethod": "SAML", "username": "a123456", "clientCert": "/Users/alice/c.pem"}})
	if err != nil {
		t.Fatal(err)
	}
	req := PluginRequirement(ps, ctx, mine.ID)
	if req == nil || req.Settings["url"] != "https://vault.example.com" || req.Settings["username"] != "" || req.Settings["clientCert"] != "" {
		t.Fatalf("shared: %+v", req)
	}
	env, _ := envs.repo.Save(ctx, environments.Environment{Name: "Shop", Login: environments.LocalLogin{Secret: environments.LoginSecret{Source: mine.ID, User: "a123456"}}})
	text, err := envs.Export(ctx, env.ID)
	if err != nil || !strings.Contains(text, "requires:") || strings.Contains(text, "/Users/alice") {
		t.Fatalf("export:\n%s %v", text, err)
	}

	// The other computer: no configuration. (Same database here, so the
	// author's one goes first.)
	if err := configs.Delete(ctx, mine.ID); err != nil {
		t.Fatal(err)
	}
	if err := envs.repo.Delete(ctx, env.ID); err != nil {
		t.Fatal(err)
	}
	imported, err := envs.Import(ctx, text)
	if err != nil || len(imported.Missing) != 1 || imported.Missing[0].Plugin == nil {
		t.Fatalf("import: %+v, %v", imported.Missing, err)
	}
	// A requirement may not set what is not shareable, whatever it says.
	r := *imported.Missing[0].Plugin
	r.Settings["password"], r.Settings["username"] = "x", "someone-else"
	cfg, err := ps.SetUpRequirement(ctx, r)
	if err != nil || cfg.Name != "PAM shop" || cfg.Settings["url"] != "https://vault.example.com" || cfg.Settings["username"] != "" || len(cfg.SecretsSet) != 0 {
		t.Fatalf("set up: %+v, %v", cfg, err)
	}
	if again, err := ps.SetUpRequirement(ctx, r); err != nil || again.ID != cfg.ID {
		t.Fatalf("set up twice: %+v, %v", again, err)
	}
	n, err := envs.LinkPlugin(ctx, "PAM shop", cfg.ID)
	if err != nil || n != 1 {
		t.Fatalf("link: %d, %v", n, err)
	}
	linked, _ := envs.repo.Get(ctx, imported.ID)
	if linked.Login.Secret.Source != cfg.ID || len(linked.Missing) != 0 {
		t.Fatalf("linked: %+v, missing %+v", linked.Login.Secret, linked.Missing)
	}

	// A plugin this computer does not have at all.
	if _, err := ps.SetUpRequirement(ctx, plugins.Requirement{Plugin: "acme-pam", Name: "x"}); errs.CodeOf(err) != ErrPluginRequired {
		t.Fatalf("unknown plugin: %v", err)
	}
}

// A shared host names its plugin configuration by what it needs: without
// one here, the login says which plugin to set up; once set up, the same
// reference logs in with it.
func TestNeedRefForSharedHosts(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	v := vault.New(db, vault.KDFParams{Time: 1, Memory: 1024, Threads: 1})
	configs := plugins.NewConfigs(db)
	ps := NewPluginService(plugins.NewRegistry(pamFake{}), configs, hosts.New(db), v, "")
	ps.Install(ctx, "pam")
	cfg, _ := configs.Save(ctx, plugins.Config{PluginID: "pam", Name: "PAM shop", Settings: map[string]string{"url": "https://vault.example.com", "username": "a123456"}})

	ref := NeedRef(ps, ctx, cfg.ID)
	if !strings.HasPrefix(ref, hosts.NeedPrefix) || strings.Contains(ref, "a123456") || !strings.Contains(ref, "vault.example.com") {
		t.Fatalf("need ref: %q", ref)
	}
	if NeedRef(ps, ctx, ref) != ref || NeedRef(ps, ctx, "no-such-config") != "" {
		t.Fatal("a need ref passes on, an unknown one is left out")
	}
	if got := ResolveNeedRef(ps, ctx, ref); got != cfg.ID {
		t.Fatalf("resolved to %q", got)
	}

	// Another computer: no configuration.
	configs.Delete(ctx, cfg.ID)
	used := ""
	broker := NeedBroker(ps, func(_ context.Context, id string, _ plugins.Target) (plugins.Credential, error) {
		used = id
		return plugins.Credential{Password: "pw"}, nil
	})
	_, err = broker(ctx, ref, plugins.Target{Hostname: "web"})
	if errs.CodeOf(err) != ErrPluginNeeded || errs.ToPayload(err).Params["plugin"] != "PAM" || errs.ToPayload(err).Params["ref"] != ref {
		t.Fatalf("without a configuration: %v", err)
	}
	req, ok := ParseNeedRef(ref)
	if !ok {
		t.Fatal("parse")
	}
	set, err := ps.SetUpRequirement(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if cred, err := broker(ctx, ref, plugins.Target{Hostname: "web"}); err != nil || used != set.ID || cred.Password != "pw" {
		t.Fatalf("after set up: %v, used %q", err, used)
	}
}
