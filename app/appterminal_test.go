package app

import (
	"context"
	"encoding/json"
	"runtime"
	"testing"
	"time"

	"github.com/csturiale/shellvane/core/errs"
)

type fakeTerminals struct {
	open  map[string]string
	moved []string
}

func (f *fakeTerminals) AppTerminal(app string) (string, bool) {
	id, ok := f.open[app]
	return id, ok
}

func (f *fakeTerminals) FollowFolder(app, dir string) (bool, error) {
	if _, ok := f.open[app]; !ok {
		return false, errs.New(ErrTerminalNotOpen, nil)
	}
	f.moved = append(f.moved, dir)
	return true, nil
}

func TestControlOpensAndMovesAppTerminals(t *testing.T) {
	var opened []OpenRequest
	c := NewControl(nil, nil, func(_ string, data any) { opened = append(opened, data.(OpenRequest)) })
	c.Ready()
	terms := &fakeTerminals{open: map[string]string{}}
	c.Terminals = terms
	dir := t.TempDir()
	result := func(resp ControlResponse) TerminalResult {
		t.Helper()
		if !resp.OK {
			t.Fatalf("failed: %+v", resp.Error)
		}
		var r TerminalResult
		json.Unmarshal(resp.Result, &r)
		return r
	}

	// No pane yet: following fails, opening asks the UI for a local pane.
	if resp := c.handle(context.Background(), ControlRequest{Cmd: "terminal", Client: "Filo", Dir: dir, Follow: true}); resp.OK || resp.Error.Code != ErrTerminalNotOpen {
		t.Fatalf("follow with no pane: %+v", resp)
	}
	if r := result(c.handle(context.Background(), ControlRequest{Cmd: "terminal", Client: "Filo", Dir: dir})); !r.Opened {
		t.Fatalf("not opened: %+v", r)
	}
	if len(opened) != 1 || opened[0].Kind != "local" || opened[0].Path != dir || opened[0].App != "Filo" {
		t.Fatalf("opened %+v", opened)
	}

	// The pane is open: opening again brings it forward, moved to the folder.
	terms.open["Filo"] = "s1"
	if r := result(c.handle(context.Background(), ControlRequest{Cmd: "terminal", Client: "Filo", Dir: dir})); r.Opened || !r.Moved {
		t.Fatalf("reopened: %+v", r)
	}
	if len(opened) != 2 || opened[1].Kind != "focus" || opened[1].SessionID != "s1" {
		t.Fatalf("opened %+v", opened)
	}
	if r := result(c.handle(context.Background(), ControlRequest{Cmd: "terminal", Client: "Filo", Dir: dir, Follow: true})); !r.Moved || len(opened) != 2 {
		t.Fatalf("follow: %+v, opened %d", r, len(opened))
	}

	for _, bad := range []string{"", "relative/dir", dir + "/missing", dir + "\n; rm -rf ~"} {
		if resp := c.handle(context.Background(), ControlRequest{Cmd: "terminal", Client: "Filo", Dir: bad}); resp.OK || resp.Error.Code != ErrTerminalBadFolder {
			t.Errorf("%q accepted: %+v", bad, resp)
		}
	}
}

func TestAppTerminalFollowsFolders(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows never reports an idle shell")
	}
	svc := NewSessionService(nil, nil, nil, nil, func(string, any) {})
	EnableLocal(svc, t.TempDir())
	terms := LocalTerminals(svc)
	info, err := svc.OpenLocal(context.Background(), 80, 24, LocalOptions{Program: "/bin/sh", Dir: t.TempDir(), App: "Filo"})
	if err != nil {
		t.Fatal(err)
	}
	if id, ok := terms.AppTerminal("Filo"); !ok || id != info.ID {
		t.Fatalf("pane of Filo: %q %v", id, ok)
	}
	if _, ok := terms.AppTerminal("Other"); ok {
		t.Fatal("another app's pane")
	}
	other := t.TempDir()
	deadline := time.Now().Add(10 * time.Second)
	for {
		moved, err := terms.FollowFolder("Filo", other)
		if err != nil {
			t.Fatal(err)
		}
		if moved {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the shell never got idle")
		}
		time.Sleep(50 * time.Millisecond)
	}
	svc.Close(info.ID)
	if _, err := terms.FollowFolder("Filo", other); errs.CodeOf(err) != ErrTerminalNotOpen {
		t.Fatalf("closed pane: %v", err)
	}
}
