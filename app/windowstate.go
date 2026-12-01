package app

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// WindowState is where the main window was: its bounds when neither
// maximised nor full screen (in the screens' coordinates, so the screen it
// was on), and whether it was maximised or full screen.
type WindowState struct {
	X          int  `json:"x"`
	Y          int  `json:"y"`
	Width      int  `json:"width"`
	Height     int  `json:"height"`
	Maximised  bool `json:"maximised"`
	Fullscreen bool `json:"fullscreen,omitempty"`
}

// Minimum size of the main window (also its MinWidth and MinHeight).
const (
	minWindowWidth  = 800
	minWindowHeight = 500
)

// WindowStartOptions puts the saved size and place in the main window's
// options, before it exists: the window is created there, on the screen it
// was on. (Moving it once the app runs does not do: until the native window
// exists, Wails ignores SetBounds, and the window opened centred on the
// main screen.) Maximised and full screen are applied once it shows, on
// that screen, by RememberWindow.
func WindowStartOptions(path string, opts *application.WebviewWindowOptions) {
	opts.Width, opts.Height = 1280, 800
	opts.MinWidth, opts.MinHeight = minWindowWidth, minWindowHeight
	s, ok := LoadWindowState(path)
	if !ok {
		return
	}
	opts.Width, opts.Height = max(s.Width, minWindowWidth), max(s.Height, minWindowHeight)
	opts.InitialPosition = application.WindowXY
	opts.X, opts.Y = s.X, s.Y
}

// LoadWindowState reads the saved state; false when there is none.
func LoadWindowState(path string) (WindowState, bool) {
	var s WindowState
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, &s) != nil || s.Width <= 0 || s.Height <= 0 {
		return WindowState{}, false
	}
	return s, true
}

func saveWindowState(path string, s WindowState) {
	b, _ := json.Marshal(s)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err == nil {
		tmp := path + ".tmp"
		if os.WriteFile(tmp, b, 0o600) == nil {
			os.Rename(tmp, path)
		}
	}
}

// visibleOn tells whether enough of the saved bounds (a corner of at least
// 120×80, enough to drag the window) lies on one of the screens' work
// areas: a screen unplugged since, or a smaller one, leaves the window
// where the system puts it.
func visibleOn(s WindowState, areas []application.Rect) bool {
	for _, a := range areas {
		w := min(s.X+s.Width, a.X+a.Width) - max(s.X, a.X)
		h := min(s.Y+s.Height, a.Y+a.Height) - max(s.Y, a.Y)
		if w >= 120 && h >= 80 {
			return true
		}
	}
	return false
}

// RememberWindow finishes putting win back as it was at the last run (the
// place comes from WindowStartOptions): once it shows, a window whose
// screen is gone is centred, and it is maximised or made full screen
// again, on its screen. It saves where the window is whenever it is moved,
// resized, maximised, made full screen or closed.
func RememberWindow(a *application.App, win *application.WebviewWindow, path string) {
	var mu sync.Mutex
	saved, _ := LoadWindowState(path)
	var timer *time.Timer
	save := func(now bool) {
		mu.Lock()
		defer mu.Unlock()
		if win.IsMinimised() {
			return
		}
		switch {
		case win.IsFullscreen():
			saved.Fullscreen = true // the bounds stay the ones before
		case win.IsMaximised():
			saved.Maximised, saved.Fullscreen = true, false
		default:
			b := win.Bounds()
			if b.Width <= 0 || b.Height <= 0 {
				return
			}
			saved = WindowState{X: b.X, Y: b.Y, Width: b.Width, Height: b.Height}
		}
		s := saved
		if timer != nil {
			timer.Stop()
		}
		if now {
			saveWindowState(path, s)
			return
		}
		timer = time.AfterFunc(500*time.Millisecond, func() { saveWindowState(path, s) })
	}
	var restored sync.Once
	restore := func() {
		restored.Do(func() {
			s, ok := LoadWindowState(path)
			if !ok {
				return
			}
			var areas []application.Rect
			for _, sc := range a.Screen.GetAll() {
				areas = append(areas, sc.WorkArea)
			}
			switch {
			case !visibleOn(s, areas):
				log.Printf("window: the screen it was on is not there, centred")
				win.Center()
			case runtime.GOOS == "linux":
				// GTK takes the start position relative to the current screen.
				win.SetBounds(application.Rect{X: s.X, Y: s.Y, Width: s.Width, Height: s.Height})
			}
			switch {
			case s.Fullscreen:
				win.Fullscreen()
			case s.Maximised:
				win.Maximise()
			}
		})
	}
	// The first of these comes once the native window exists.
	for _, ev := range []events.WindowEventType{events.Common.WindowShow, events.Common.WindowRuntimeReady} {
		win.OnWindowEvent(ev, func(*application.WindowEvent) { go restore() })
	}
	for _, ev := range []events.WindowEventType{events.Common.WindowDidMove, events.Common.WindowDidResize, events.Common.WindowMaximise, events.Common.WindowUnMaximise, events.Common.WindowFullscreen, events.Common.WindowUnFullscreen} {
		win.OnWindowEvent(ev, func(*application.WindowEvent) { save(false) })
	}
	win.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) { save(true) })
}
