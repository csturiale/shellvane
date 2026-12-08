package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"log"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/csturiale/shellvane/core/errs"
	"github.com/csturiale/shellvane/core/plugins"
	"github.com/csturiale/shellvane/core/sshengine"
)

// signInUserAgentSuffix ends the sign-in window's user agent on macOS,
// after "AppleWebKit/605.1.15 (KHTML, like Gecko)", as Safari's does.
const signInUserAgentSuffix = "Version/18.5 Safari/605.1.15"

// samlFormHook runs at the start of every page of a sign-in window: a form
// carrying a SAML response (the identity provider sending it on) goes to
// the app's address instead, which uses it or posts it on to where it was
// going (__action). Not on the app's own pages, which post it on.
//
// With fields (__SHELLVANE_SAML_FIELDS__, plugins.WithSAMLFields) the form
// keeps its way: the fields are added and the page posts it itself.
const samlFormHook = `(function () {
  if (location.href.indexOf(__SHELLVANE_RETURN__) === 0) return;
  window.__shellvaneHooked = true;
  function grab(form) {
    var s = form && form.querySelector && form.querySelector('input[name="SAMLResponse"]');
    if (!s || !s.value) return false;
    if (__SHELLVANE_SAML_FIELDS__) {
      for (var k in __SHELLVANE_SAML_FIELDS__) {
        if (form.querySelector('input[name="' + k + '"]')) continue;
        var i = document.createElement('input');
        i.type = 'hidden';
        i.name = k;
        i.value = __SHELLVANE_SAML_FIELDS__[k];
        form.appendChild(i);
      }
      return false;
    }
    var q = 'SAMLResponse=' + encodeURIComponent(s.value) + '&__action=' + encodeURIComponent(form.action || '');
    var relay = form.querySelector('input[name="RelayState"]');
    if (relay) q += '&RelayState=' + encodeURIComponent(relay.value);
    location.href = __SHELLVANE_RETURN__ + '?' + q;
    return true;
  }
  var submit = HTMLFormElement.prototype.submit;
  HTMLFormElement.prototype.submit = function () {
    if (!grab(this)) return submit.apply(this, arguments);
  };
  document.addEventListener('submit', function (e) {
    if (grab(e.target)) e.preventDefault();
  }, true);
})();`

// loginFillScript fills in the user name and password a plugin keeps for
// its sign-in page (__SHELLVANE_FILL__, plugins.LoginFill): on https pages
// of the hosts it names only, in empty visible fields, as typing would
// (input and change events). It never submits: the user signs in and
// answers the MFA. The values stay inside this function, out of reach of
// the page's scripts.
const loginFillScript = `(function (F) {
  if (!F || location.protocol !== 'https:') return;
  var host = location.hostname.toLowerCase();
  var allowed = (F.hosts || []).some(function (h) {
    return host === h || host.slice(-(h.length + 1)) === '.' + h;
  });
  if (!allowed) return;
  var setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set;
  var userField = /user|login|email|account|loginfmt|upn|name/i;
  function type(el, v) {
    setter.call(el, v);
    el.setAttribute('data-shellvane-filled', '1');
    el.dispatchEvent(new Event('input', { bubbles: true }));
    el.dispatchEvent(new Event('change', { bubbles: true }));
  }
  function usable(el) {
    return !el.disabled && !el.readOnly && !el.value && !el.hasAttribute('data-shellvane-filled') &&
      (el.offsetWidth > 0 || el.offsetHeight > 0 || el.getClientRects().length > 0);
  }
  function fill() {
    var inputs = document.querySelectorAll('input');
    for (var i = 0; i < inputs.length; i++) {
      var el = inputs[i], t = (el.type || 'text').toLowerCase();
      if (!usable(el)) continue;
      if (t === 'password') {
        if (F.password) type(el, F.password);
      } else if (F.user && (t === 'email' || (t === 'text' && (el.autocomplete === 'username' ||
          userField.test(el.name || '') || userField.test(el.id || ''))))) {
        type(el, F.user);
      }
    }
  }
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', fill); else fill();
  setInterval(fill, 500);
})(__SHELLVANE_FILL__);`

// startScript is the script run at the start of every page of a sign-in
// window: the SAML form hook, with the app's address and the fields to
// add, and the caller's probe, run once the page is there and then every
// 300 ms. The probe cannot go through the window's ExecJS: Wails queues
// that until its own runtime has loaded, which never happens on another
// site's pages.
func startScript(ret string, fields map[string]string, probe string, fill plugins.LoginFill) string {
	f := []byte("null")
	if len(fields) > 0 {
		f, _ = json.Marshal(fields)
	}
	s := "var __SHELLVANE_RETURN__ = " + ret + ";\nvar __SHELLVANE_SAML_FIELDS__ = " + string(f) + ";\n" + samlFormHook
	if !fill.Empty() {
		// json.Marshal escapes <, > and &: the values cannot end the script.
		data, _ := json.Marshal(fill)
		s += "\n" + strings.Replace(loginFillScript, "__SHELLVANE_FILL__", string(data), 1)
	}
	if strings.TrimSpace(probe) != "" {
		s += "\n(function () {\n  function probe() {\n    try {\n" + probe + "\n    } catch (e) {}\n  }\n" +
			"  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', probe); else probe();\n" +
			"  setInterval(probe, 300);\n})();"
	}
	return s
}

// pageValues is what a page that is only a token, or a service's JSON error,
// reports: {"token": …} or {"__pvwaError": "code message"}; nil for any
// other page.
func pageValues(text string) map[string]string {
	t := strings.TrimSpace(text)
	if len(t) < 8192 && tokenPage.MatchString(t) {
		return map[string]string{"token": strings.Trim(t, `"`)}
	}
	if strings.HasPrefix(t, "{") && strings.Contains(t, `"ErrorCode"`) {
		var e struct{ ErrorCode, ErrorMessage string }
		if json.Unmarshal([]byte(t), &e) == nil && e.ErrorCode != "" {
			return map[string]string{"__pvwaError": strings.TrimSpace(e.ErrorCode + " " + e.ErrorMessage)}
		}
	}
	return nil
}

var tokenPage = regexp.MustCompile(`^"?[A-Za-z0-9+/=._-]{40,}"?$`)

// pageInfo is a page of a sign-in window, as read by the web view.
type pageInfo struct {
	URL      string
	Text     string
	Password bool // it has a password field
	// ContentType is the document's (a token can come as text, JSON, HTML).
	ContentType string
}

// readBounded is readPage that gives up after 3 seconds, so the window's
// loop goes on (and can be closed) whatever the web view does; a read still
// running is not started again.
var reading atomic.Bool

func readBounded(win *application.WebviewWindow) (pageInfo, bool) {
	if !reading.CompareAndSwap(false, true) {
		return pageInfo{}, false
	}
	type result struct {
		page pageInfo
		ok   bool
	}
	ch := make(chan result, 1)
	go func() {
		defer reading.Store(false)
		p, ok := readPage(win)
		ch <- result{p, ok}
	}()
	select {
	case r := <-ch:
		return r.page, r.ok
	case <-time.After(3 * time.Second):
		return pageInfo{}, false
	}
}

// pageWhere is a page's host and path, for the log: no query or fragment,
// which can hold codes and tokens.
func pageWhere(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "(no address)"
	}
	return u.Scheme + "://" + u.Host + u.Path
}

// fillsHost tells whether the fill script fills in pages of host.
func fillsHost(f plugins.LoginFill, host string) bool {
	host = strings.ToLower(host)
	for _, h := range f.Hosts {
		if host == h || strings.HasSuffix(host, "."+h) {
			return true
		}
	}
	return false
}

// signInRedirectPage is a page that only goes to startURL.
func signInRedirectPage(startURL string) string {
	u, _ := json.Marshal(startURL)
	return `<!doctype html><meta charset="utf-8"><script>location.replace(` + string(u) + `)</script>`
}

// webLoginTimeout bounds a browser sign-in.
const webLoginTimeout = 5 * time.Minute

// WebLoginWindow is plugins.WebLogin with a window of the app: the page
// signs in as in a browser; a server on 127.0.0.1, at a random path, gets
// what the probe finds. Nothing is kept once the sign-in ends.
func WebLoginWindow(ctx context.Context, title, startURL, probe string, accept func(map[string]string) bool) error {
	a := application.Get()
	if a == nil {
		return errs.New(plugins.ErrUnsupported, nil)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return errs.Wrap(err, plugins.ErrCommand, errs.Params{"command": "sign-in", "detail": err.Error()})
	}
	secret := make([]byte, 16)
	rand.Read(secret)
	path := "/" + hex.EncodeToString(secret)
	back := "http://" + ln.Addr().String() + path

	ctx, cancel := context.WithTimeout(ctx, webLoginTimeout)
	defer cancel()
	done := make(chan struct{})
	var once sync.Once
	finish := func() { once.Do(func() { close(done) }) }
	var mu sync.Mutex        // accept runs for one report at a time
	var reports atomic.Int32 // what the page's probe sent

	// The window, once made: hidden as soon as a session token is reported,
	// while it is checked (it shows nothing more the user needs).
	var shown atomic.Pointer[application.WebviewWindow]
	hide := func() {
		if w := shown.Load(); w != nil {
			w.Hide()
		}
	}
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path {
			http.NotFound(w, r)
			return
		}
		r.ParseForm()
		values := map[string]string{}
		var keys []string
		for k, v := range r.Form {
			if len(v) > 0 {
				values[k] = v[0]
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		reports.Add(1)
		log.Printf("sign-in window %q reported: %s (names only)", title, strings.Join(keys, ", "))
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		if values["token"] != "" {
			hide()
		}
		mu.Lock()
		began := time.Now()
		ok := accept(values)
		mu.Unlock()
		log.Printf("sign-in window %q: report checked in %s, accepted: %v", title, time.Since(began).Round(time.Millisecond), ok)
		if ok {
			w.Write([]byte(`<!doctype html><meta charset="utf-8"><title>` + html.EscapeString(title) + `</title><body style="font:15px system-ui;padding:40px">` + html.EscapeString(title) + ` ✓</body>`))
			finish()
			return
		}
		// Refused for good (the caller has the reason): the window closes.
		if values[plugins.WebLoginStop] != "" {
			w.Write([]byte(`<!doctype html><meta charset="utf-8"><title>` + html.EscapeString(title) + `</title>`))
			finish()
			return
		}
		// A form the probe stopped (a SAML response on its way): posted on to
		// where it was going, so the sign-in in the page goes on.
		if action := values["__action"]; strings.HasPrefix(action, "https://") || strings.HasPrefix(action, "http://") {
			var b strings.Builder
			b.WriteString(`<!doctype html><form method="POST" action="` + html.EscapeString(action) + `">`)
			for k, v := range values {
				if !strings.HasPrefix(k, "__") {
					b.WriteString(`<input type="hidden" name="` + html.EscapeString(k) + `" value="` + html.EscapeString(v) + `">`)
				}
			}
			b.WriteString(`</form><script>document.forms[0].submit()</script>`)
			w.Write([]byte(b.String()))
			return
		}
		// Not signed in yet: back to the page, which goes on.
		w.Write([]byte(`<!doctype html><script>history.back()</script>`))
	})}
	go srv.Serve(ln)
	defer srv.Close()

	ret, _ := json.Marshal(back)
	fill := plugins.LoginFillOf(ctx)
	startHook := startScript(string(ret), plugins.SAMLFields(ctx), probe, fill)
	opts := application.WebviewWindowOptions{
		Title:  title,
		Width:  520,
		Height: 720,
		URL:    startURL,
		// macOS: WKWebView's user agent ends with the app's name (by
		// default "wails.io"), which identity providers do not know as a
		// browser; it ends like Safari's instead, which this WebKit is.
		Mac: application.MacWindow{WebviewPreferences: application.MacWebviewPreferences{ApplicationNameForUserAgent: signInUserAgentSuffix}},
	}
	if runtime.GOOS == "windows" {
		// WebView2 runs a window's JS at the start of every document
		// (AddScriptToExecuteOnDocumentCreated) only for a window opened on
		// its own HTML: a page that goes straight to the sign-in.
		opts.URL = ""
		opts.HTML = signInRedirectPage(startURL)
		opts.JS = startHook
	}
	fresh := plugins.FreshHostsOf(ctx)
	if len(fresh) > 0 && !freshInWindow {
		n, ok := forgetCookies(fresh)
		log.Printf("sign-in window %q: %d records and cookies of %s forgotten (done: %v)", title, n, strings.Join(fresh, ", "), ok)
	}
	clearFirst := len(fresh) > 0 && freshInWindow
	if clearFirst {
		// A blank page first: the cookies go before the sign-in page loads.
		opts.HTML = `<!doctype html><meta charset="utf-8"><title>` + html.EscapeString(title) + `</title>`
	}
	win := a.Window.NewWithOptions(opts)
	shown.Store(win)
	closed := make(chan struct{})
	var closeOnce sync.Once
	win.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) {
		closeOnce.Do(func() { close(closed) })
	})
	defer func() {
		select {
		case <-closed:
		default:
			win.Close()
		}
	}()
	win.Show()
	win.Focus()
	if clearFirst {
		n, ok := forgetCookiesIn(win, fresh)
		log.Printf("sign-in window %q: data of %d of %s forgotten (done: %v)", title, n, strings.Join(fresh, ", "), ok)
		win.SetURL(startURL)
	}

	// An identity provider's page posts its SAML response as soon as it
	// loads, faster than the probe's ticks: a script at the start of every
	// page catches the post instead (where the web view allows it).
	hooked := runtime.GOOS == "windows" // set with the window's options there
	lastPage, lastWhere, lastPassword := "", "", false
	unread, read, lastLen, lastToken, lastType := 0, 0, 0, false, ""
	lastBeat := time.Now()
	// What the window saw, for the error when it is closed without a
	// session: names, counts and lengths only, no values.
	closedErr := func() error {
		script := "not installed"
		if hooked {
			script = "installed"
		}
		where := lastWhere
		if where == "" {
			where = "none"
		}
		state := fmt.Sprintf("window closed; start script %s; page read %d times (%d failed); last page %s (%s), %d characters, a token: %v; probe reports %d",
			script, read, unread, where, lastType, lastLen, lastToken, reports.Load())
		log.Printf("sign-in window %q: %s", title, state)
		return errs.New(sshengine.ErrCancelled, errs.Params{"window": state})
	}
	tick := time.NewTicker(150 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return nil
		case <-closed:
			return closedErr()
		case <-ctx.Done():
			if strings.Contains(ctx.Err().Error(), "deadline") {
				return errs.New(plugins.ErrCommand, errs.Params{"command": "sign-in", "detail": "timed out"})
			}
			return errs.Wrap(ctx.Err(), sshengine.ErrCancelled, nil)
		case <-tick.C:
			if !hooked {
				if hooked = addDocumentStartScript(win, startHook); hooked {
					log.Printf("sign-in window %q: start script installed", title)
				}
			}
			// A page that is only a token (or a service's error), read
			// natively where possible: it does not depend on the probe.
			select {
			case <-closed:
				return closedErr() // never read a closed window
			default:
			}
			if time.Since(lastBeat) >= 10*time.Second {
				lastBeat = time.Now()
				log.Printf("sign-in window %q: still open; page read %d times (%d failed); last page %s (%s), %d characters", title, read, unread, lastWhere, lastType, lastLen)
			}
			page, ok := readBounded(win)
			if !ok {
				// Said once, then every 20 s: without it the page's token
				// is seen only by the probe.
				if unread++; unread == 1 || unread%133 == 0 {
					log.Printf("sign-in window %q: its page cannot be read (%d tries)", title, unread)
				}
				continue
			}
			read++
			lastLen = len(strings.TrimSpace(page.Text))
			lastType = page.ContentType
			if where := pageWhere(page.URL); where != lastWhere || page.Password != lastPassword {
				lastWhere, lastPassword = where, page.Password
				note := ""
				if page.Password && !fill.Empty() {
					if u, err := url.Parse(page.URL); err == nil && fillsHost(fill, u.Hostname()) {
						note = ", password field: filled in"
					} else {
						note = ", password field: not filled in, its host is not among the plugin's sign-in hosts"
					}
				}
				log.Printf("sign-in window %q: page %s (%d characters%s)", title, where, len(strings.TrimSpace(page.Text)), note)
			}
			if page.Text == lastPage {
				continue
			}
			lastPage = page.Text
			if values := pageValues(page.Text); values != nil {
				lastToken = values["token"] != ""
				log.Printf("sign-in window %q: page read, it holds a token or an error", title)
				if values["token"] != "" {
					hide()
				}
				mu.Lock()
				began := time.Now()
				accepted := accept(values)
				mu.Unlock()
				log.Printf("sign-in window %q: page checked in %s, accepted: %v", title, time.Since(began).Round(time.Millisecond), accepted)
				if accepted || values[plugins.WebLoginStop] != "" {
					return nil
				}
			}
		}
	}
}
