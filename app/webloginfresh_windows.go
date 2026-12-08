//go:build windows

package app

import (
	"encoding/json"
	"log"
	"reflect"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// freshInWindow: on Windows the cookies are forgotten through the sign-in
// window's own WebView2, once it exists, before it goes to the page.
const freshInWindow = true

// devTools is the window's WebView2 DevTools protocol call. Wails keeps its
// WebView2 wrapper unexported: it is reached by reflection, and its
// CallDevTools method takes only strings and a callback. Not valid when
// this version of Wails is laid out otherwise.
func devTools(win *application.WebviewWindow) (reflect.Value, bool) {
	field := func(v reflect.Value, name string) (reflect.Value, bool) {
		f := v.FieldByName(name)
		if !f.IsValid() || !f.CanAddr() {
			return reflect.Value{}, false
		}
		return reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem(), true
	}
	w := reflect.ValueOf(win)
	if w.Kind() != reflect.Pointer || w.IsNil() {
		return reflect.Value{}, false
	}
	impl, ok := field(w.Elem(), "impl")
	if !ok || impl.Kind() != reflect.Interface || impl.IsNil() {
		return reflect.Value{}, false
	}
	concrete := impl.Elem()
	if concrete.Kind() != reflect.Pointer || concrete.IsNil() || concrete.Elem().Kind() != reflect.Struct {
		return reflect.Value{}, false
	}
	chromium, ok := field(concrete.Elem(), "chromium")
	if !ok || chromium.Kind() != reflect.Pointer || chromium.IsNil() {
		return reflect.Value{}, false
	}
	m := chromium.MethodByName("CallDevTools")
	want := reflect.TypeOf(func(string, string, func(string, error)) error { return nil })
	if !m.IsValid() || m.Type() != want {
		return reflect.Value{}, false
	}
	return m, true
}

// callDevTools runs one DevTools protocol method in the window's WebView2,
// on the UI thread, and waits for its answer (false when the web view is
// not ready yet or does not answer).
func callDevTools(win *application.WebviewWindow, method string, params any) bool {
	m, ok := devTools(win)
	if !ok {
		return false
	}
	p, _ := json.Marshal(params)
	done := make(chan error, 1)
	called := false
	application.InvokeSync(func() {
		defer func() { recover() }() // the web view is not created yet
		cb := func(_ string, err error) {
			select {
			case done <- err:
			default:
			}
		}
		out := m.Call([]reflect.Value{reflect.ValueOf(method), reflect.ValueOf(string(p)), reflect.ValueOf(cb)})
		called = out[0].IsNil()
	})
	if !called {
		return false
	}
	select {
	case err := <-done:
		return err == nil
	case <-time.After(3 * time.Second):
		return false
	}
}

// forgetCookiesIn deletes, in the window's WebView2, what it keeps for the
// hosts (cookies, local and session storage, caches: a web app keeps its
// state there too):
// how many hosts were cleared, and whether all were. It waits up to five
// seconds for the web view to be ready.
func forgetCookiesIn(win *application.WebviewWindow, hosts []string) (int, bool) {
	deadline := time.Now().Add(5 * time.Second)
	cleared := 0
	for _, h := range hosts {
		for {
			if callDevTools(win, "Storage.clearDataForOrigin", map[string]string{"origin": "https://" + h, "storageTypes": "all"}) {
				cleared++
				break
			}
			if time.Now().After(deadline) {
				log.Printf("sign-in window: the cookies of %s could not be forgotten (the web view did not answer)", h)
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	return cleared, cleared == len(hosts)
}
