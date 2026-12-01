package app

import (
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestWindowStateIsRestoredOnlyWhereVisible(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window.json")
	if _, ok := LoadWindowState(path); ok {
		t.Fatal("no file, no state")
	}
	s := WindowState{X: 2000, Y: 100, Width: 1200, Height: 800, Maximised: true}
	saveWindowState(path, s)
	if got, ok := LoadWindowState(path); !ok || got != s {
		t.Fatalf("loaded %+v, %v", got, ok)
	}
	laptop := application.Rect{X: 0, Y: 0, Width: 1512, Height: 945}
	external := application.Rect{X: 1512, Y: 0, Width: 2560, Height: 1415}
	if !visibleOn(s, []application.Rect{laptop, external}) {
		t.Fatal("on the external screen")
	}
	if visibleOn(s, []application.Rect{laptop}) {
		t.Fatal("the external screen is unplugged: only 0 px would show")
	}
	// Partly off the edge: enough of it to grab is visible, or not.
	if !visibleOn(WindowState{X: 1300, Y: 100, Width: 800, Height: 600}, []application.Rect{laptop}) {
		t.Fatal("212 px on the laptop is enough")
	}
	if visibleOn(WindowState{X: 1450, Y: 100, Width: 800, Height: 600}, []application.Rect{laptop}) {
		t.Fatal("62 px on the laptop is not")
	}
}

// The saved place goes in the window's options, so that it is created on
// its screen: until the native window exists Wails ignores SetBounds.
func TestWindowStartOptions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window.json")
	var none application.WebviewWindowOptions
	WindowStartOptions(path, &none)
	if none.Width != 1280 || none.Height != 800 || none.InitialPosition != application.WindowCentered || none.MinWidth != 800 {
		t.Fatalf("first run: %+v", none)
	}

	// On the external screen, full screen: placed there, full screen later.
	saveWindowState(path, WindowState{X: 1600, Y: 40, Width: 1400, Height: 900, Fullscreen: true})
	if got, _ := LoadWindowState(path); !got.Fullscreen {
		t.Fatal("full screen not kept")
	}
	var opts application.WebviewWindowOptions
	WindowStartOptions(path, &opts)
	if opts.InitialPosition != application.WindowXY || opts.X != 1600 || opts.Y != 40 || opts.Width != 1400 || opts.Height != 900 {
		t.Fatalf("options: %+v", opts)
	}
	if opts.StartState != application.WindowStateNormal {
		t.Fatal("full screen must wait until the window is on its screen")
	}

	// Smaller than the minimum (an old file): the minimum.
	saveWindowState(path, WindowState{X: 10, Y: 10, Width: 300, Height: 200})
	WindowStartOptions(path, &opts)
	if opts.Width != 800 || opts.Height != 500 {
		t.Fatalf("minimum: %dx%d", opts.Width, opts.Height)
	}
}

// Full screen is asked once the window is visible, and again when the
// system ignored the first request (macOS, for a window not shown yet).
func TestApplyStateWaitsAndRetries(t *testing.T) {
	var mu sync.Mutex
	visible, full, asked := false, false, 0
	go func() {
		time.Sleep(150 * time.Millisecond)
		mu.Lock()
		visible = true
		mu.Unlock()
	}()
	apply := func() application.Window {
		mu.Lock()
		defer mu.Unlock()
		asked++
		if !visible {
			t.Error("asked before the window was visible")
		}
		full = asked >= 2 // the first request is ignored
		return nil
	}
	is := func() bool { mu.Lock(); defer mu.Unlock(); return full }
	vis := func() bool { mu.Lock(); defer mu.Unlock(); return visible }
	applyState("full screen", apply, is, vis)
	if !is() || asked != 2 {
		t.Fatalf("full %v after %d requests", is(), asked)
	}
}
