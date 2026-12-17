package agentbridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeBackend struct {
	mu    sync.Mutex
	agent string
	run   RunRequest
}

func (f *fakeBackend) Hosts(_ context.Context, agent string) ([]Host, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.agent = agent
	return []Host{{Name: "shop-qat-web-01", Address: "alice@10.0.0.12:22", Group: "shop-qat"}}, nil
}

func (f *fakeBackend) Run(_ context.Context, agent string, req RunRequest) (RunResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.agent, f.run = agent, req
	if req.Host == "shop-prd-db-01" {
		return RunResult{}, errors.New("the user denied the command")
	}
	return RunResult{ExitCode: 0, Output: "up 3 days", Truncated: true}, nil
}

func (f *fakeBackend) Snippets(context.Context, string) ([]Snippet, error) {
	return []Snippet{{Name: "Restart web", Body: "sudo systemctl restart nginx"}}, nil
}

func serve(t *testing.T, b Backend, lines ...string) []map[string]any {
	t.Helper()
	var out bytes.Buffer
	if err := Serve(context.Background(), strings.NewReader(strings.Join(lines, "\n")+"\n"), &out, b, "1.2.3"); err != nil {
		t.Fatal(err)
	}
	var got []map[string]any
	dec := json.NewDecoder(&out)
	for dec.More() {
		var m map[string]any
		if err := dec.Decode(&m); err != nil {
			t.Fatal(err)
		}
		got = append(got, m)
	}
	return got
}

func byID(t *testing.T, msgs []map[string]any, id float64) map[string]any {
	t.Helper()
	for _, m := range msgs {
		if m["id"] == id {
			return m
		}
	}
	t.Fatalf("no answer to %v in %v", id, msgs)
	return nil
}

func text(t *testing.T, m map[string]any) (string, bool) {
	t.Helper()
	r := m["result"].(map[string]any)
	return r["content"].([]any)[0].(map[string]any)["text"].(string), r["isError"].(bool)
}

func TestHandshakeAndTools(t *testing.T) {
	b := &fakeBackend{}
	msgs := serve(t, b,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","clientInfo":{"name":"ops-agent"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"list_hosts","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"run_command","arguments":{"host":"shop-qat-web-01","command":"uptime","reason":"check load"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"run_command","arguments":{"host":"shop-prd-db-01","command":"rm -rf /","reason":"x"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"run_command","arguments":{"host":"","command":"uptime"}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"nope"}}`,
		`{"jsonrpc":"2.0","id":8,"method":"resources/list"}`,
		`not json`,
	)
	if len(msgs) != 9 {
		t.Fatalf("got %d messages: %v", len(msgs), msgs)
	}
	init := byID(t, msgs, 1)["result"].(map[string]any)
	if init["protocolVersion"] != "2025-03-26" || init["serverInfo"].(map[string]any)["version"] != "1.2.3" {
		t.Errorf("initialize: %v", init)
	}
	if n := len(byID(t, msgs, 2)["result"].(map[string]any)["tools"].([]any)); n != 3 {
		t.Errorf("%d tools", n)
	}
	if s, isErr := text(t, byID(t, msgs, 3)); isErr || !strings.Contains(s, "shop-qat-web-01") {
		t.Errorf("list_hosts: %q", s)
	}
	if s, isErr := text(t, byID(t, msgs, 4)); isErr || !strings.Contains(s, "exit code: 0") || !strings.Contains(s, "truncated") {
		t.Errorf("run: %q", s)
	}
	if b.agent != "ops-agent" {
		t.Errorf("agent %q", b.agent)
	}
	if s, isErr := text(t, byID(t, msgs, 5)); !isErr || !strings.Contains(s, "denied") {
		t.Errorf("denied: %q %v", s, isErr)
	}
	if _, isErr := text(t, byID(t, msgs, 6)); !isErr {
		t.Error("an empty host is an error")
	}
	if byID(t, msgs, 7)["error"] == nil || byID(t, msgs, 8)["error"] == nil {
		t.Error("unknown tool and method are protocol errors")
	}
}

type waitingBackend struct{ fakeBackend }

func (*waitingBackend) Run(ctx context.Context, _ string, _ RunRequest) (RunResult, error) {
	<-ctx.Done() // waits for an approval that never comes
	return RunResult{}, ctx.Err()
}

func TestAgentLeavingWithdrawsCalls(t *testing.T) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		var out bytes.Buffer
		in := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"run_command","arguments":{"host":"pay-qat-01","command":"id"}}}` + "\n"
		Serve(context.Background(), strings.NewReader(in), &out, &waitingBackend{}, "1")
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Serve still waits for a call after the agent closed the stream")
	}
}
