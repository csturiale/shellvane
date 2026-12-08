//go:build darwin && cgo

package app

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation -framework AppKit -framework WebKit
#import <Foundation/Foundation.h>
#import <AppKit/AppKit.h>
#import <WebKit/WebKit.h>

static id shellvane_bg_activity;

// Keeps macOS from napping the app (App Nap throttles the timers and the
// network of an app whose windows are not in front): sessions, tunnels and
// their keepalives must go on. The computer may still sleep.
static void shellvane_bg_no_nap(void) {
	if (shellvane_bg_activity == nil) {
		shellvane_bg_activity = [[NSProcessInfo processInfo]
			beginActivityWithOptions:NSActivityUserInitiatedAllowingIdleSystemSleep
			reason:@"Terminal sessions and tunnels"];
	}
}

static id shellvane_bg_awake_activity;

// Keeps the computer from sleeping when idle (on: 1) while terminals are
// open, or lets it sleep again (on: 0). Closing the lid still sleeps.
static void shellvane_bg_awake(int on) {
	if (on && shellvane_bg_awake_activity == nil) {
		shellvane_bg_awake_activity = [[NSProcessInfo processInfo]
			beginActivityWithOptions:NSActivityIdleSystemSleepDisabled
			reason:@"Open terminal sessions"];
	} else if (!on && shellvane_bg_awake_activity != nil) {
		[[NSProcessInfo processInfo] endActivity:shellvane_bg_awake_activity];
		shellvane_bg_awake_activity = nil;
	}
}

static WKWebView *shellvane_bg_find(NSView *view) {
	if ([view isKindOfClass:[WKWebView class]]) {
		return (WKWebView *)view;
	}
	for (NSView *sub in view.subviews) {
		WKWebView *found = shellvane_bg_find(sub);
		if (found != nil) {
			return found;
		}
	}
	return nil;
}

// Keeps the window's page running while the window is not in front
// (macOS 14 and later): WebKit otherwise throttles or suspends it, and the
// terminals stop taking their output. 1: set, 0: no web view or older macOS.
static int shellvane_bg_keep_page(void *window) {
	NSWindow *w = (__bridge NSWindow *)window;
	WKWebView *webView = shellvane_bg_find(w.contentView);
	if (webView == nil) {
		return 0;
	}
	WKPreferences *prefs = webView.configuration.preferences;
	if (![prefs respondsToSelector:@selector(setInactiveSchedulingPolicy:)]) {
		return 0;
	}
	if (@available(macOS 14.0, *)) {
		prefs.inactiveSchedulingPolicy = WKInactiveSchedulingPolicyNone;
		return 1;
	}
	return 0;
}
*/
import "C"

import (
	"log"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

var noNap sync.Once

// KeepRunningInBackground keeps win's page, and the app, running when the
// window is not in front, so terminals and downloads go on.
func KeepRunningInBackground(win *application.WebviewWindow) {
	// NSProcessInfo may be called from any thread: not through the main
	// thread, whose loop may not run yet (windows are made before Run).
	noNap.Do(func() { C.shellvane_bg_no_nap() })
	win.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
		application.InvokeAsync(func() {
			native := win.NativeWindow()
			if native == nil {
				return
			}
			if C.shellvane_bg_keep_page(native) == 0 {
				log.Printf("window: its page may be paused when not in front (macOS before 14)")
			}
		})
	})
}

// keepAwake keeps the computer from sleeping when idle, or lets it sleep.
func keepAwake(on bool) {
	v := C.int(0)
	if on {
		v = 1
	}
	C.shellvane_bg_awake(v)
}
