package app

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	"github.com/csturiale/shellvane/core/audit"
	"github.com/csturiale/shellvane/core/errs"
	"github.com/csturiale/shellvane/core/files"
	"github.com/csturiale/shellvane/core/hosts"
	"github.com/csturiale/shellvane/core/settings"
	"github.com/csturiale/shellvane/core/store"
)

// fakeFiles records what file clients ask the files service.
type fakeFiles struct {
	mu        sync.Mutex
	connected []string
	removed   []string
	cancelled []string
	n         int
}

func (f *fakeFiles) Connect(_ context.Context, hostID string) (RemoteFSInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.n++
	f.connected = append(f.connected, hostID)
	return RemoteFSInfo{ID: "fs" + string(rune('0'+f.n)), Title: hostID, Home: "/home/a123456"}, nil
}
func (f *fakeFiles) Disconnect(string)                   {}
func (f *fakeFiles) Home(string) (string, error)         { return "/home/a123456", nil }
func (f *fakeFiles) Mkdir(string, string) error          { return nil }
func (f *fakeFiles) Rename(string, string, string) error { return nil }
func (f *fakeFiles) Remove(_ string, path string) error {
	f.removed = append(f.removed, path)
	return nil
}
func (f *fakeFiles) List(_, dir string) ([]files.Entry, error) {
	return []files.Entry{{Name: "app.log", Path: dir + "/app.log", Size: 12}}, nil
}
func (f *fakeFiles) Preview(string, string) (files.Preview, error) { return files.Preview{}, nil }
func (f *fakeFiles) Transfer(fromID, src, toID, dstDir string, _ files.Options) (string, error) {
	return "job-" + fromID + "-" + toID, nil
}
func (f *fakeFiles) CancelTransfer(id string) { f.cancelled = append(f.cancelled, id) }
func (f *fakeFiles) Transfers() []TransferStatus {
	return []TransferStatus{{ID: "job-local-fs1", State: TransferRunning}, {ID: "job-other", State: TransferDone}}
}

func TestFileClients(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := hosts.New(db)
	port, user := 2222, "a123456"
	prd, _ := repo.CreateGroup(ctx, hosts.GroupInput{Name: "shop-prd", Settings: settings.Settings{User: &user}})
	web, _ := repo.CreateHost(ctx, hosts.HostInput{Name: "shop-prd-web-01", Hostname: "10.0.0.12", GroupID: prd.ID, Settings: settings.Settings{Port: &port}})
	repo.CreateHost(ctx, hosts.HostInput{Name: "pay-qat", Hostname: "pay.example.com"})

	requests := make(chan FileClientRequest, 4)
	fake := &fakeFiles{}
	svc := NewFileClientService(repo, nil, audit.New(db), func(name string, data any) {
		if name == EventFileClientRequest {
			requests <- data.(FileClientRequest)
		}
	})
	svc.files = fake
	call := func(client, op string, args any) (json.RawMessage, error) {
		raw, _ := json.Marshal(args)
		return FileClientHandler(svc)(ctx, client, op, raw)
	}
	code := errs.CodeOf

	raw, err := call("Filo", "hosts", nil)
	if err != nil {
		t.Fatal(err)
	}
	var list []HostSummary
	json.Unmarshal(raw, &list)
	if len(list) != 2 || list[0].Name != "pay-qat" || list[1].Group != "shop-prd" || list[1].Address != "a123456@10.0.0.12:2222" {
		t.Fatalf("hosts %+v", list)
	}

	if _, err := call("", "hosts", nil); code(err) != ErrFileClientBadRequest {
		t.Fatalf("no client: %v", err)
	}
	if _, err := call("Filo", "connect", fileClientArgs{Host: "nope"}); code(err) != ErrFileClientHostNotFound {
		t.Fatalf("unknown host: %v", err)
	}

	// Denied: nothing is opened.
	go func() { r := <-requests; svc.Answer(r.ID, false) }()
	if _, err := call("Filo", "connect", fileClientArgs{Host: "shop-prd-web-01"}); code(err) != ErrFileClientDenied {
		t.Fatalf("denied: %v", err)
	}
	if len(fake.connected) != 0 {
		t.Fatal("connected after a denial")
	}

	// Allowed once: the next connect is not asked again.
	go func() {
		r := <-requests
		if r.Client != "Filo" || r.Host != "shop-prd-web-01" || r.Group != "shop-prd" {
			t.Errorf("request %+v", r)
		}
		svc.Answer(r.ID, true)
	}()
	raw, err = call("Filo", "connect", fileClientArgs{Host: "shop-prd-web-01"})
	if err != nil {
		t.Fatal(err)
	}
	var info RemoteFSInfo
	json.Unmarshal(raw, &info)
	if info.ID != "fs1" || info.Home != "/home/a123456" {
		t.Fatalf("info %+v", info)
	}
	if _, err := call("Filo", "connect", fileClientArgs{Host: web.ID}); err != nil {
		t.Fatalf("second connect: %v", err)
	}
	if len(requests) != 0 || len(fake.connected) != 2 {
		t.Fatalf("asked again: %d, connected %v", len(requests), fake.connected)
	}

	if raw, err = call("Filo", "list", fileClientArgs{FS: "fs1", Path: "/var/log"}); err != nil || !json.Valid(raw) {
		t.Fatalf("list: %v", err)
	}
	// Another app cannot use Filo's connection, nor the UI's.
	if _, err := call("Other", "list", fileClientArgs{FS: "fs1", Path: "/"}); code(err) != ErrFileClientNotYours {
		t.Fatalf("other app: %v", err)
	}
	if _, err := call("Filo", "remove", fileClientArgs{FS: "ui-fs", Path: "/etc"}); code(err) != ErrFileClientNotYours {
		t.Fatalf("UI's fs: %v", err)
	}
	if _, err := call("Filo", "list", fileClientArgs{FS: LocalFS, Path: "/"}); code(err) != ErrFileClientNotYours {
		t.Fatalf("local fs: %v", err)
	}
	if _, err := call("Filo", "remove", fileClientArgs{FS: "fs1", Path: "/tmp/old"}); err != nil || len(fake.removed) != 1 {
		t.Fatalf("remove: %v", err)
	}

	// Transfers: local ↔ own remote only, listed and cancelled by their app.
	if _, err := call("Filo", "transfer", fileClientArgs{FS: LocalFS, Path: "/tmp/a", To: LocalFS, Dest: "/tmp/b"}); code(err) != ErrFileClientBadRequest {
		t.Fatalf("local to local: %v", err)
	}
	if _, err := call("Filo", "transfer", fileClientArgs{FS: LocalFS, Path: "/tmp/a", To: "fs1", Dest: "/srv", Conflict: "bogus"}); code(err) != ErrFileClientBadRequest {
		t.Fatalf("bad conflict: %v", err)
	}
	raw, err = call("Filo", "transfer", fileClientArgs{FS: LocalFS, Path: "/tmp/a", To: "fs1", Dest: "/srv", Conflict: files.ConflictRename})
	if err != nil {
		t.Fatal(err)
	}
	var job map[string]string
	json.Unmarshal(raw, &job)
	raw, _ = call("Filo", "transfers", nil)
	var mine []TransferStatus
	json.Unmarshal(raw, &mine)
	if len(mine) != 1 || mine[0].ID != job["id"] {
		t.Fatalf("transfers %+v (job %v)", mine, job)
	}
	if _, err := call("Other", "cancel", fileClientArgs{ID: job["id"]}); code(err) != ErrFileClientNotYours {
		t.Fatalf("cancel by another app: %v", err)
	}
	if _, err := call("Filo", "cancel", fileClientArgs{ID: job["id"]}); err != nil || len(fake.cancelled) != 1 {
		t.Fatalf("cancel: %v", err)
	}

	if _, err := call("Filo", "disconnect", fileClientArgs{FS: "fs1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := call("Filo", "list", fileClientArgs{FS: "fs1"}); code(err) != ErrFileClientNotYours {
		t.Fatalf("after disconnect: %v", err)
	}
	if _, err := call("Filo", "chmod", nil); code(err) != ErrFileClientBadRequest {
		t.Fatalf("unknown op: %v", err)
	}
}
