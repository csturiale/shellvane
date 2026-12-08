package app

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/csturiale/shellvane/core/environments"
	"github.com/csturiale/shellvane/core/hosts"
	"github.com/csturiale/shellvane/core/plugins"
	"github.com/csturiale/shellvane/core/settings"
	"github.com/csturiale/shellvane/core/store"
	"github.com/csturiale/shellvane/core/tunnel"
	"github.com/csturiale/shellvane/core/workspaces"
)

// From one environment that works, a generator makes the others: their
// SOCKS tunnels too, and it keeps them up to date.
func TestGenerateEnvironments(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	hs, tunnels := hosts.New(db), tunnel.NewRepo(db)
	envs := NewEnvironmentService(environments.New(db), hs, tunnels, workspaces.New(db))
	prd, _ := hs.CreateHost(ctx, hosts.HostInput{Name: "bastion-a", Hostname: "10.0.0.12"})
	hs.CreateHost(ctx, hosts.HostInput{Name: "bastion-b", Hostname: "10.0.0.13"})
	socks, err := tunnels.Create(ctx, tunnel.Input{HostID: prd.ID, Name: "bastion-a SOCKS 10900", Spec: tunnel.Spec{Kind: tunnel.Dynamic, BindPort: 10900}})
	if err != nil {
		t.Fatal(err)
	}
	shop, err := envs.Save(ctx, environments.Environment{
		Name: "GKE shop prd", Gcloud: "prd",
		Login:     environments.LocalLogin{Prepare: "gcloud container clusters get-credentials c --project shop-prd-001 && kubectl config set-context shop-prd"},
		Remote:    environments.Remote{HostID: prd.ID},
		TunnelIDs: []string{socks.ID},
		LocalKube: environments.LocalKube{Context: "shop-prd", TunnelID: socks.ID, Terminals: 1},
	})
	if err != nil {
		t.Fatal(err)
	}

	params := []string{"app", "stage", "project", "jump", "port"}
	g, err := envs.GeneratorFrom(ctx, shop.ID, params, map[string]string{"app": "shop", "stage": "prd", "project": "shop-prd-001", "jump": "bastion-a", "port": "10900"})
	if err != nil {
		t.Fatal(err)
	}
	if g.Tunnel == nil || g.Tunnel.Host != "{{jump}}" || g.Tunnel.Port != "{{port}}" || g.Template.Name != "GKE {{app}} {{stage}}" {
		t.Fatalf("generator: %+v, tunnel %+v", g.Template.Name, g.Tunnel)
	}
	g.Name = "GKE clusters"
	g.Rows = append(g.Rows, map[string]string{"app": "pay", "stage": "qat", "project": "prj-pay-qat-002", "jump": "bastion-b", "port": "10910"})

	plan, err := envs.PlanGenerator(ctx, g)
	if err != nil || len(plan.Update) != 1 || len(plan.Create) != 1 || plan.Create[0] != "GKE pay qat" {
		t.Fatalf("plan %+v, %v", plan, err)
	}
	g, err = envs.Generate(ctx, g, false)
	if err != nil {
		t.Fatal(err)
	}
	list, _ := envs.List(ctx)
	if len(list) != 2 {
		t.Fatalf("%d environments", len(list))
	}
	pay, _ := envs.repo.Get(ctx, g.Links["GKE pay qat"].Environment)
	payTunnel, err := tunnels.Get(ctx, pay.LocalKube.TunnelID)
	if err != nil || payTunnel.Name != "bastion-b SOCKS 10910" || payTunnel.BindPort != 10910 || payTunnel.Kind != tunnel.Dynamic || pay.Gcloud != "qat" || pay.LocalKube.Context != "pay-qat" || len(pay.Missing) != 0 {
		t.Fatalf("pay qat: %+v, tunnel %+v, %v", pay, payTunnel, err)
	}
	if again, _ := envs.repo.Get(ctx, shop.ID); again.Name != "GKE shop prd" || g.Links["GKE shop prd"].Environment != shop.ID {
		t.Fatal("the environment it came from must stay the same one")
	}

	// A change of port: the same tunnel, updated.
	g.Rows[1]["port"] = "10911"
	if g, err = envs.Generate(ctx, g, false); err != nil {
		t.Fatal(err)
	}
	if p, _ := tunnels.Get(ctx, payTunnel.ID); p.BindPort != 10911 || p.Name != "bastion-b SOCKS 10911" {
		t.Fatalf("tunnel after the change: %+v", p)
	}

	// A row taken out: its environment and tunnel go, when asked.
	g.Rows = g.Rows[:1]
	if plan, _ := envs.PlanGenerator(ctx, g); len(plan.Delete) != 1 {
		t.Fatalf("plan to delete: %+v", plan)
	}
	if _, err := envs.Generate(ctx, g, true); err != nil {
		t.Fatal(err)
	}
	if list, _ := envs.List(ctx); len(list) != 1 {
		t.Fatalf("after removing a row: %d environments", len(list))
	}
	if _, err := tunnels.Get(ctx, payTunnel.ID); err == nil {
		t.Fatal("its tunnel must go too")
	}
	if saved, _ := envs.Generators(ctx); len(saved) != 1 || len(saved[0].Links) != 1 {
		t.Fatalf("generators: %+v", saved)
	}
}

// With no environment yet, a built-in model makes them all: the jump host
// when missing (an existing one is left as it is), its SOCKS tunnel, and
// environments whose local kubectl goes through it.
func TestGenerateFromPreset(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	hs, tunnels := hosts.New(db), tunnel.NewRepo(db)
	envs := NewEnvironmentService(environments.New(db), hs, tunnels, workspaces.New(db))
	user := "ops"
	had, _ := hs.CreateHost(ctx, hosts.HostInput{Name: "bastion-pay-qat", Hostname: "10.0.0.99", Settings: settings.Settings{User: &user}})

	var g environments.Generator
	for _, p := range envs.GeneratorPresets() {
		if p.ID == "gke" {
			g = p.Generator
		}
	}
	g.Name = "GKE clusters"
	g.Rows = append(g.Rows, map[string]string{"stage": "qat", "project": "pay-qat", "region": "europe-west1", "cluster": "pay-qat-gke",
		"jumpHost": "bastion-pay-qat", "jumpAddress": "10.0.0.13", "port": "10910"})

	plan, err := envs.PlanGenerator(ctx, g)
	if err != nil || len(plan.Create) != 2 || len(plan.Hosts) != 1 || plan.Hosts[0] != "bastion-shop-prd" {
		t.Fatalf("plan %+v, %v", plan, err)
	}
	if g, err = envs.Generate(ctx, g, false); err != nil {
		t.Fatal(err)
	}
	shop, _ := envs.repo.Get(ctx, g.Links["GKE shop-prd prd"].Environment)
	socks, err := tunnels.Get(ctx, shop.LocalKube.TunnelID)
	if err != nil || socks.Kind != tunnel.Dynamic || socks.BindPort != 10900 || len(shop.Missing) != 0 ||
		shop.LocalKube.Context != "gke_shop-prd_europe-west1_shop-prd-gke" || len(shop.TunnelIDs) != 1 || shop.TunnelIDs[0] != socks.ID {
		t.Fatalf("shop: %+v, tunnel %+v, %v", shop, socks, err)
	}
	jump, err := hs.Host(ctx, socks.HostID)
	if err != nil || jump.Name != "bastion-shop-prd" || jump.Hostname != "10.0.0.12" {
		t.Fatalf("jump host: %+v, %v", jump, err)
	}
	if h, _ := hs.Host(ctx, had.ID); h.Hostname != "10.0.0.99" || h.Settings.User == nil || *h.Settings.User != "ops" {
		t.Fatalf("an existing host must stay as it is: %+v", h)
	}
	inv, _ := hs.List(ctx)
	if len(inv.Hosts) != 2 {
		t.Fatalf("%d hosts", len(inv.Hosts))
	}

	// The model changed by hand: a new {{name}} becomes a parameter.
	text, err := envs.GeneratorTemplateText(g)
	if err != nil {
		t.Fatal(err)
	}
	g2, err := envs.GeneratorWithTemplate(g, text+"description: Team {{team}}\n")
	if err != nil || g2.Template.Description != "Team {{team}}" || g2.Params[len(g2.Params)-1] != "team" {
		t.Fatalf("model by hand: %+v, %v", g2.Params, err)
	}
	if _, err := envs.GeneratorWithTemplate(g, "name: [\n"); err == nil {
		t.Fatal("broken YAML must be refused")
	}
}

// The example plugin's models are offered next to the built-in ones, and
// a model file starts a generator.
func TestPluginEnvironmentModels(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	root := t.TempDir()
	if _, err := plugins.Install(filepath.Join("..", "examples", "plugins", "environment-models"), root); err != nil {
		t.Fatal(err)
	}
	hs := hosts.New(db)
	ps := NewPluginService(plugins.NewRegistry(), plugins.NewConfigs(db), hs, nil, root)
	envs := NewEnvironmentService(environments.New(db), hs, tunnel.NewRepo(db), workspaces.New(db))
	EnablePluginRequirements(envs, ps)

	var doks *environments.GeneratorPreset
	list := envs.GeneratorPresets()
	for i, p := range list {
		if p.ID == "environment-models/doks" {
			doks = &list[i]
		}
	}
	if doks == nil || doks.Source != "Environment models" || doks.Name == "" || len(list) != len(environments.Presets())+2 {
		t.Fatalf("presets: %+v", list)
	}
	if err := doks.Generator.Check(); err != nil {
		t.Fatal(err)
	}
	if n := doks.Generator.Render(doks.Generator.Rows[0]).LocalKube.Context; n != "do-fra1-shop-prd" {
		t.Fatalf("context %q", n)
	}

	text, err := envs.GeneratorModelText(doks.Generator)
	if err != nil {
		t.Fatal(err)
	}
	g, err := envs.GeneratorFromModel(text)
	if err != nil || g.Name != doks.Generator.Name || g.Rows[0]["cluster"] != "shop-prd" {
		t.Fatalf("from model: %+v, %v", g, err)
	}
	if _, err := envs.GeneratorFromModel("not: a model"); err == nil {
		t.Fatal("a text that is not a model must be refused")
	}
}

// A row can use a jump host this computer already has, without its
// address; a host to save still needs one.
func TestGenerateWithExistingJumpHost(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	hs, tunnels := hosts.New(db), tunnel.NewRepo(db)
	envs := NewEnvironmentService(environments.New(db), hs, tunnels, workspaces.New(db))
	jump, _ := hs.CreateHost(ctx, hosts.HostInput{Name: "bastion-a", Hostname: "10.0.0.12"})

	var g environments.Generator
	for _, p := range envs.GeneratorPresets() {
		if p.ID == "gke" {
			g = p.Generator
		}
	}
	g.Name = "GKE clusters"
	g.Rows = []map[string]string{{"stage": "prd", "project": "shop-prd", "region": "europe-west1", "cluster": "shop-prd-gke",
		"jumpHost": "bastion-a", "jumpAddress": "", "port": "10900"}}
	plan, err := envs.PlanGenerator(ctx, g)
	if err != nil || len(plan.Hosts) != 0 {
		t.Fatalf("plan %+v, %v", plan, err)
	}
	if g, err = envs.Generate(ctx, g, false); err != nil {
		t.Fatal(err)
	}
	shop, _ := envs.repo.Get(ctx, g.Links["GKE shop-prd prd"].Environment)
	socks, err := tunnels.Get(ctx, shop.LocalKube.TunnelID)
	if err != nil || socks.HostID != jump.ID {
		t.Fatalf("the tunnel must go through the existing host: %+v, %v", socks, err)
	}
	if inv, _ := hs.List(ctx); len(inv.Hosts) != 1 {
		t.Fatalf("no host must be saved: %d hosts", len(inv.Hosts))
	}

	g.Rows[0]["jumpHost"] = "bastion-new"
	if _, err := envs.PlanGenerator(ctx, g); err == nil || !strings.Contains(err.Error(), "hostAddress") {
		t.Fatalf("a new host without address: %v", err)
	}
}
