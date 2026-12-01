package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/csturiale/shellvane/core/errs"
	"github.com/csturiale/shellvane/core/plugins"
	"github.com/csturiale/shellvane/core/sshengine"
)

func TestBrowserLoginWaitsForTheBookmarklet(t *testing.T) {
	opened := ""
	openInBrowser = func(link, browser string) error { opened = link + "|" + browser; return nil }
	defer func() { openInBrowser = func(string, string) error { return nil } }()

	if ReceiveSignInLink("shellvane://signin?s%3Atoken=abc") {
		t.Fatal("a link with no sign-in waiting must be dropped")
	}
	var got []map[string]string
	done := make(chan error, 1)
	go func() {
		done <- BrowserLoginLink(context.Background(), "CyberArk", "https://pvwa.example/PasswordVault/v10/logon/saml", "safari", func(v map[string]string) bool {
			got = append(got, v)
			return v["s:token"] == "good-token-0123456789"
		})
	}()
	send := func(link string) {
		for i := 0; i < 100 && !ReceiveSignInLink(link); i++ {
			time.Sleep(5 * time.Millisecond)
		}
	}
	send("shellvane://signin?s%3Atoken=early") // refused: keeps waiting
	send("shellvane://signin?s%3Atoken=good-token-0123456789")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if opened != "https://pvwa.example/PasswordVault/v10/logon/saml|safari" || len(got) != 2 {
		t.Fatalf("opened %q, got %v", opened, got)
	}
	if ReceiveSignInLink("shellvane://signin?s%3Atoken=late") {
		t.Fatal("the sign-in is over: later links are dropped")
	}
}

func TestBrowserLoginCancelled(t *testing.T) {
	openInBrowser = func(string, string) error { return nil }
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(20 * time.Millisecond); cancel() }()
	err := BrowserLoginLink(ctx, "CyberArk", "https://pvwa.example", "", func(map[string]string) bool { return false })
	if errs.CodeOf(err) != sshengine.ErrCancelled {
		t.Fatalf("err = %v", err)
	}
	if IsSignInLink("shellvane://procedure?x=1") || !IsSignInLink("SHELLVANE://signin?a=b") {
		t.Fatal("IsSignInLink")
	}
}

func TestBrowserArgvKeepsTheLinkWhole(t *testing.T) {
	if browserArgv("no-such-browser", "darwin", "https://x.example") != nil {
		t.Fatal("unknown browser")
	}
}

func TestSignInRedirectPageEscapesTheAddress(t *testing.T) {
	page := signInRedirectPage(`https://pvwa.example/PasswordVault/v10/logon/saml?x=</script><b>`)
	if strings.Contains(page, "</script><b>") || !strings.Contains(page, `location.replace("https://pvwa.example/PasswordVault/v10/logon/saml?x=\u003c/script\u003e\u003cb\u003e")`) {
		t.Fatalf("page = %s", page)
	}
}

func TestStartScriptCarriesTheSAMLFields(t *testing.T) {
	with := startScript(`"http://127.0.0.1:1/x"`, map[string]string{"apiUse": "true"}, "window.__probed = true;", plugins.LoginFill{})
	without := startScript(`"http://127.0.0.1:1/x"`, nil, "", plugins.LoginFill{})
	if !strings.Contains(with, "window.__probed = true;") || !strings.Contains(with, "setInterval(probe, 300)") || strings.Contains(without, "setInterval") {
		t.Fatal("the probe runs from the start script")
	}
	if !strings.Contains(with, `var __SHELLVANE_SAML_FIELDS__ = {"apiUse":"true"};`) || !strings.Contains(without, "var __SHELLVANE_SAML_FIELDS__ = null;") {
		t.Fatalf("%s\n%s", with[:200], without[:200])
	}
}

func TestStartScriptFillsTheSignInOnlyWhenAsked(t *testing.T) {
	if s := startScript(`"http://127.0.0.1:1/x"`, nil, "", plugins.LoginFill{User: "a123456", Hosts: nil}); strings.Contains(s, "data-shellvane-filled") {
		t.Fatal("nothing to fill without a host")
	}
	fill := plugins.LoginFill{User: "alice@example.com", Password: "p</script>&'x", Hosts: []string{"login.example.com"}}
	s := startScript(`"http://127.0.0.1:1/x"`, nil, "", fill)
	if !strings.Contains(s, "data-shellvane-filled") || strings.Contains(s, "__SHELLVANE_FILL__") {
		t.Fatal("the fill script must run with its values")
	}
	if strings.Contains(s, "</script>") || !strings.Contains(s, `"hosts":["login.example.com"]`) {
		t.Fatalf("values must be escaped JSON: %s", s[strings.LastIndex(s, "})(")-10:])
	}
}

func TestPageValues(t *testing.T) {
	tok := "YjY5NTkzNTItN2YzMy00MmE3LWJkYzEtYTYxOWY3MzU0MTkzOzQ3Q0E5RkQ1QjI0RjQ="
	for text, want := range map[string]string{
		tok + "\n":                      tok,
		`"` + tok + `"`:                 tok,
		"Welcome to the vault, sign in": "",
		"short":                         "",
	} {
		if got := pageValues(text)["token"]; got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
	if e := pageValues(`{"ErrorCode":"PASWS035E","ErrorMessage":"Authentication failure."}`); e["__pvwaError"] != "PASWS035E Authentication failure." {
		t.Fatalf("error page = %v", e)
	}
}
