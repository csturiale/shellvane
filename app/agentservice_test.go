package app

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/csturiale/shellvane/core/agentbridge"
	"github.com/csturiale/shellvane/core/audit"
	"github.com/csturiale/shellvane/core/errs"
	"github.com/csturiale/shellvane/core/hosts"
	"github.com/csturiale/shellvane/core/settings"
	"github.com/csturiale/shellvane/core/store"
)

func TestAgentService(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := hosts.New(db)
	yes, no := true, false
	qat, _ := repo.CreateGroup(ctx, hosts.GroupInput{Name: "shop-qat", Settings: settings.Settings{Agents: &yes}})
	repo.CreateHost(ctx, hosts.HostInput{Name: "shop-qat-web-01", Hostname: "10.0.0.12", GroupID: qat.ID, Notes: "nginx"})
	repo.CreateHost(ctx, hosts.HostInput{Name: "shop-qat-db-01", Hostname: "10.0.0.13", GroupID: qat.ID, Settings: settings.Settings{Agents: &no}})
	repo.CreateHost(ctx, hosts.HostInput{Name: "shop-prd-web-01", Hostname: "10.0.0.22"})

	requests := make(chan AgentRequest, 4)
	var mu sync.Mutex
	var closed []string
	svc := NewAgentService(repo, nil, nil, audit.New(db), func(name string, data any) {
		switch name {
		case EventAgentRequest:
			requests <- data.(AgentRequest)
		case EventAgentClosed:
			mu.Lock()
			closed = append(closed, data.(string))
			mu.Unlock()
		}
	})
	var ran []string
	svc.run = func(_ context.Context, hostID, owner, command string, limit int) commandResult {
		ran = append(ran, command)
		return commandResult{ExitCode: 3, Output: "out"}
	}
	call := func(tool string, args any) (json.RawMessage, error) {
		raw, _ := json.Marshal(args)
		return AgentHandler(svc)(ctx, "ops-agent", tool, raw)
	}
	code := func(err error) errs.Code { return errs.CodeOf(err) }

	if _, err := call("list_hosts", nil); code(err) != ErrAgentsOff {
		t.Fatalf("off: %v", err)
	}
	svc.SetEnabled(true)

	raw, err := call("list_hosts", nil)
	if err != nil {
		t.Fatal(err)
	}
	var list []agentbridge.Host
	json.Unmarshal(raw, &list)
	if len(list) != 1 || list[0].Name != "shop-qat-web-01" || list[0].Group != "shop-qat" || list[0].Notes != "nginx" {
		t.Fatalf("hosts %+v", list)
	}

	if _, err := call("run_command", agentbridge.RunRequest{Host: "shop-prd-web-01", Command: "uptime"}); code(err) != ErrAgentHostNotAllowed {
		t.Fatalf("not allowed: %v", err)
	}
	if _, err := call("run_command", agentbridge.RunRequest{Host: "pay-qat-01", Command: "uptime"}); code(err) != ErrAgentHostNotFound {
		t.Fatalf("not found: %v", err)
	}

	// Approved.
	go func() { r := <-requests; svc.Answer(r.ID, true) }()
	raw, err = call("run_command", agentbridge.RunRequest{Host: "SHOP-QAT-WEB-01", Command: "uptime", Reason: "load"})
	if err != nil {
		t.Fatal(err)
	}
	var res agentbridge.RunResult
	json.Unmarshal(raw, &res)
	if res.ExitCode != 3 || res.Output != "out" || len(ran) != 1 {
		t.Fatalf("run %+v %v", res, ran)
	}

	// Denied.
	go func() {
		r := <-requests
		if r.Command != "rm -rf /tmp/x" || r.Agent != "ops-agent" || r.Reason != "cleanup" {
			t.Errorf("request %+v", r)
		}
		if len(svc.Pending()) != 1 {
			t.Error("pending")
		}
		svc.Answer(r.ID, false)
	}()
	if _, err := call("run_command", agentbridge.RunRequest{Host: "shop-qat-web-01", Command: "rm -rf /tmp/x", Reason: "cleanup"}); code(err) != ErrAgentDenied {
		t.Fatalf("denied: %v", err)
	}

	// Turning agents off denies what waits.
	go func() { <-requests; svc.SetEnabled(false) }()
	if _, err := call("run_command", agentbridge.RunRequest{Host: "shop-qat-web-01", Command: "id"}); code(err) != ErrAgentDenied {
		t.Fatalf("off while waiting: %v", err)
	}
	if len(ran) != 1 || len(svc.Pending()) != 0 {
		t.Fatalf("ran %v", ran)
	}
	mu.Lock()
	if len(closed) != 3 {
		t.Errorf("closed %v", closed)
	}
	mu.Unlock()

	entries, _ := audit.New(db).List(ctx, 10)
	var kinds []string
	for _, e := range entries {
		kinds = append(kinds, e.Kind+" "+e.Host)
	}
	got := strings.Join(kinds, ",")
	if strings.Count(got, "agent.denied shop-qat-web-01") != 2 || strings.Count(got, "agent.exec shop-qat-web-01") != 1 {
		t.Fatalf("audit %s", got)
	}
}

func TestAgentServiceWithdrawn(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	db, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := hosts.New(db)
	yes := true
	repo.CreateHost(ctx, hosts.HostInput{Name: "pay-qat-01", Hostname: "10.0.0.12", Settings: settings.Settings{Agents: &yes}})
	asked := make(chan struct{})
	svc := NewAgentService(repo, nil, nil, nil, func(name string, _ any) {
		if name == EventAgentRequest {
			close(asked)
		}
	})
	svc.SetEnabled(true)
	go func() { <-asked; cancel() }()
	done := make(chan error)
	go func() {
		_, err := agentBackend{svc}.Run(ctx, "agent", agentbridge.RunRequest{Host: "pay-qat-01", Command: "id"})
		done <- err
	}()
	select {
	case err := <-done:
		if errs.CodeOf(err) != ErrAgentDenied {
			t.Fatalf("withdrawn: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still waiting after the agent left")
	}
}
