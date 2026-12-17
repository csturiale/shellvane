package main

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/csturiale/shellvane/app"
	"github.com/csturiale/shellvane/core/hosts"
	"github.com/csturiale/shellvane/core/i18n"
	"github.com/csturiale/shellvane/core/settings"
	"github.com/csturiale/shellvane/core/store"
)

func TestCLI(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("SHELLVANE_DATA_DIR", dir)
	t.Setenv("LANG", "en_US.UTF-8")
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(dir, "shellvane.db"))
	if err != nil {
		t.Fatal(err)
	}
	repo := hosts.New(db)
	port, user, cmd := 2222, "ops", "nc %h %p"
	g, _ := repo.CreateGroup(ctx, hosts.GroupInput{Name: "Prod", Settings: settings.Settings{User: &user}})
	jump, _ := repo.CreateHost(ctx, hosts.HostInput{GroupID: g.ID, Name: "bastion", Hostname: "bastion.example.com"})
	repo.CreateHost(ctx, hosts.HostInput{GroupID: g.ID, Name: "db", Hostname: "10.0.0.5", Settings: settings.Settings{Port: &port, JumpChain: []string{jump.ID}}})
	repo.CreateHost(ctx, hosts.HostInput{Name: "edge", Hostname: "edge.example.com", Settings: settings.Settings{ProxyCommand: &cmd}})

	var out, errOut bytes.Buffer
	if code := run([]string{"shellvane-cli", "list"}, &out, &errOut); code != 0 {
		t.Fatalf("list: %d %s", code, errOut.String())
	}
	want := "edge          edge.example.com\nProd/bastion  ops@bastion.example.com\nProd/db       ops@10.0.0.5:2222\n"
	if out.String() != want {
		t.Errorf("list =\n%s\nwant\n%s", out.String(), want)
	}

	out.Reset()
	if code := run([]string{"shellvane-cli", "list", "--json"}, &out, &errOut); code != 0 {
		t.Fatalf("list --json: %d %s", code, errOut.String())
	}
	var list []app.HostSummary
	if err := json.Unmarshal(out.Bytes(), &list); err != nil || len(list) != 3 || list[0].Name != "edge" || list[2].Group != "Prod" || list[2].Address != "ops@10.0.0.5:2222" || list[2].ID == "" {
		t.Errorf("list --json = %s (%v)", out.String(), err)
	}

	args, err := app.SSHArgs(ctx, repo, "db")
	if err != nil || !reflect.DeepEqual(args, []string{"-p", "2222", "-J", "ops@bastion.example.com", "ops@10.0.0.5"}) {
		t.Errorf("sshArgs(db) = %v, %v", args, err)
	}
	if args, _ := app.SSHArgs(ctx, repo, "edge"); !reflect.DeepEqual(args, []string{"-o", "ProxyCommand=nc %h %p", "edge.example.com"}) {
		t.Errorf("sshArgs(edge) = %v", args)
	}
	db.Close()

	errOut.Reset()
	if code := run([]string{"shellvane-cli", "connect", "db"}, &out, &errOut); code != 1 || !strings.Contains(errOut.String(), "not running") {
		t.Errorf("connect without app: %d %q", code, errOut.String())
	}
	// File operations answer in JSON, with the error in the user's language.
	out.Reset()
	if code := run([]string{"shellvane-cli", "files", "--client", "Filo", "hosts"}, &out, &errOut); code != 1 || !strings.Contains(out.String(), `"code":"control.notRunning"`) || !strings.Contains(out.String(), "not running") {
		t.Errorf("files without app: %d %q", code, out.String())
	}
	if code := run([]string{"shellvane-cli", "files", "hosts"}, &out, &errOut); code != 2 {
		t.Errorf("files without client: %d", code)
	}
	// So do terminals opened for another app.
	out.Reset()
	if code := run([]string{"shellvane-cli", "terminal", "--client", "Filo", "--follow", dir}, &out, &errOut); code != 1 || !strings.Contains(out.String(), `"code":"control.notRunning"`) {
		t.Errorf("terminal without app: %d %q", code, out.String())
	}
	if code := run([]string{"shellvane-cli", "terminal", "--follow", dir}, &out, &errOut); code != 2 {
		t.Errorf("follow without client: %d", code)
	}
	out.Reset()
	c := &cli{tr: i18n.New("en"), cmd: "shellvane-cli", out: &out, err: &errOut, dbPath: filepath.Join(dir, "shellvane.db")}
	if code := c.files([]string{"--client", "Filo"}, strings.NewReader("{\"id\":7,\"op\":\"hosts\"}\nnot json\n")); code != 0 {
		t.Fatalf("files stream: %d", code)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 || !strings.Contains(out.String(), `"id":7`) || !strings.Contains(out.String(), `"code":"fileClients.badRequest"`) {
		t.Errorf("files stream = %q", out.String())
	}

	if code := run([]string{"shellvane-cli", "frobnicate"}, &out, &errOut); code != 2 {
		t.Errorf("unknown command: %d", code)
	}
}
