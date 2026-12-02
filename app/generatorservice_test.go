package app

import (
	"context"
	"testing"

	"github.com/csturiale/shellvane/core/environments"
	"github.com/csturiale/shellvane/core/hosts"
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
