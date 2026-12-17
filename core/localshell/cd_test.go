package localshell

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCdCommandQuotesForEachShell(t *testing.T) {
	dir := `/tmp/it's here`
	cases := map[string]string{
		"/bin/zsh":                               ` cd -- '/tmp/it'\''s here'` + "\r",
		"/bin/bash":                              ` cd -- '/tmp/it'\''s here'` + "\r",
		"/opt/homebrew/bin/fish":                 ` cd '/tmp/it\'s here'` + "\r",
		`C:\Program Files\PowerShell\7\pwsh.exe`: ` Set-Location -LiteralPath '/tmp/it''s here'` + "\r",
		`C:\Windows\System32\cmd.exe`:            `cd /d "/tmp/it's here"` + "\r",
	}
	for path, want := range cases {
		if got := CdCommand(Program{Path: path}, dir); got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
}

// syncBuffer collects the shell's output while the test reads it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestIdleOnlyAtThePrompt(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows never reports an idle shell")
	}
	program := Program{Name: "sh", Path: "/bin/sh"}
	s, err := Start(Options{Program: program, Dir: t.TempDir(), Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	out := &syncBuffer{}
	go io.Copy(out, s)

	waitFor(t, "an idle shell", s.Idle)
	target := filepath.Join(t.TempDir(), "it's here")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	s.Write([]byte(CdCommand(program, target) + "pwd\r"))
	waitFor(t, "the new folder", func() bool {
		return strings.Contains(out.String(), target+"\r\n") || strings.Contains(out.String(), target+"\n")
	})

	s.Write([]byte("sleep 2\r"))
	waitFor(t, "a busy shell", func() bool { return !s.Idle() })
	waitFor(t, "the prompt again", s.Idle)
}
