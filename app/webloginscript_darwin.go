//go:build darwin && cgo

package app

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation -framework AppKit -framework WebKit
#import <AppKit/AppKit.h>
#import <WebKit/WebKit.h>
#include <stdlib.h>

static WKWebView *shellvane_wl_find(NSView *view) {
	if ([view isKindOfClass:[WKWebView class]]) {
		return (WKWebView *)view;
	}
	for (NSView *sub in view.subviews) {
		WKWebView *found = shellvane_wl_find(sub);
		if (found != nil) {
			return found;
		}
	}
	return nil;
}

// Adds a script run at the start of every page (and frame) of the window's
// web view, before the page's own scripts. 1: added, 0: no web view.
static int shellvane_wl_add_script(void *window, const char *source) {
	NSWindow *w = (__bridge NSWindow *)window;
	WKWebView *webView = shellvane_wl_find(w.contentView);
	if (webView == nil) {
		return 0;
	}
	WKUserScript *script = [[WKUserScript alloc] initWithSource:[NSString stringWithUTF8String:source]
		injectionTime:WKUserScriptInjectionTimeAtDocumentStart forMainFrameOnly:NO];
	[webView.configuration.userContentController addUserScript:script];
	return 1;
}
// The page's address and text (JSON: {"u":…,"t":…}, malloc'd), read by
// WebKit itself: not through Wails' ExecJS, which waits for a runtime that
// another site's pages never load. Called off the main thread; NULL when
// there is no web view or no answer within two seconds.
static char *shellvane_wl_read(void *window) {
	__block char *out = NULL;
	dispatch_semaphore_t done = dispatch_semaphore_create(0);
	dispatch_async(dispatch_get_main_queue(), ^{
		NSWindow *w = (__bridge NSWindow *)window;
		WKWebView *webView = shellvane_wl_find(w.contentView);
		if (webView == nil) {
			dispatch_semaphore_signal(done);
			return;
		}
		[webView evaluateJavaScript:@"(function () { var b = document.body, d = document.documentElement; var t = (b && (b.innerText || b.textContent)) || (d && d.textContent) || ''; return JSON.stringify({u: String(location.href), t: String(t).slice(0, 8192), p: !!document.querySelector('input[type=password]'), c: String(document.contentType || '')}); })()"
			completionHandler:^(id result, NSError *error) {
				if ([result isKindOfClass:[NSString class]]) {
					out = strdup([(NSString *)result UTF8String]);
				}
				dispatch_semaphore_signal(done);
			}];
	});
	if (dispatch_semaphore_wait(done, dispatch_time(DISPATCH_TIME_NOW, 2 * NSEC_PER_SEC)) != 0) {
		return NULL;
	}
	return out;
}
// Deletes the cookies of the default web data store (the app's windows')
// whose domain is one of hosts (newline separated), or a dot before one:
// how many, or -1 when it did not finish within three seconds.
static int shellvane_wl_forget(const char *chosts) {
	NSSet *hosts = [NSSet setWithArray:[[[NSString stringWithUTF8String:chosts] lowercaseString] componentsSeparatedByString:@"\n"]];
	__block int deleted = 0;
	dispatch_semaphore_t done = dispatch_semaphore_create(0);
	dispatch_async(dispatch_get_main_queue(), ^{
		WKHTTPCookieStore *store = [WKWebsiteDataStore defaultDataStore].httpCookieStore;
		[store getAllCookies:^(NSArray<NSHTTPCookie *> *cookies) {
			dispatch_group_t group = dispatch_group_create();
			for (NSHTTPCookie *c in cookies) {
				NSString *domain = c.domain.lowercaseString;
				if ([domain hasPrefix:@"."]) {
					domain = [domain substringFromIndex:1];
				}
				if ([hosts containsObject:domain]) {
					deleted++;
					dispatch_group_enter(group);
					[store deleteCookie:c completionHandler:^{
						dispatch_group_leave(group);
					}];
				}
			}
			dispatch_group_notify(group, dispatch_get_main_queue(), ^{
				dispatch_semaphore_signal(done);
			});
		}];
	});
	if (dispatch_semaphore_wait(done, dispatch_time(DISPATCH_TIME_NOW, 3 * NSEC_PER_SEC)) != 0) {
		return -1;
	}
	return deleted;
}

// Removes every kind of website data (local and session storage, IndexedDB,
// caches, cookies…) the default store keeps for the sites of hosts: WebKit
// groups them by registrable domain (a record's displayName, e.g.
// example.com for vault.example.com). How many records, or -1 when it did
// not finish within three seconds.
static int shellvane_wl_forget_data(const char *chosts) {
	NSArray *hosts = [[[NSString stringWithUTF8String:chosts] lowercaseString] componentsSeparatedByString:@"\n"];
	__block int removed = 0;
	dispatch_semaphore_t done = dispatch_semaphore_create(0);
	dispatch_async(dispatch_get_main_queue(), ^{
		WKWebsiteDataStore *store = [WKWebsiteDataStore defaultDataStore];
		NSSet *types = [WKWebsiteDataStore allWebsiteDataTypes];
		[store fetchDataRecordsOfTypes:types completionHandler:^(NSArray<WKWebsiteDataRecord *> *records) {
			NSMutableArray *matched = [NSMutableArray array];
			for (WKWebsiteDataRecord *r in records) {
				NSString *site = r.displayName.lowercaseString;
				for (NSString *h in hosts) {
					if (h.length > 0 && ([h isEqualToString:site] || [h hasSuffix:[@"." stringByAppendingString:site]])) {
						[matched addObject:r];
						break;
					}
				}
			}
			removed = (int)matched.count;
			[store removeDataOfTypes:types forDataRecords:matched completionHandler:^{
				dispatch_semaphore_signal(done);
			}];
		}];
	});
	if (dispatch_semaphore_wait(done, dispatch_time(DISPATCH_TIME_NOW, 3 * NSEC_PER_SEC)) != 0) {
		return -1;
	}
	return removed;
}
*/
import "C"

import (
	"encoding/json"
	"strings"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// addDocumentStartScript runs source at the start of every page the window
// loads from now on, before the page's own scripts (Wails' JS option runs
// after the page has loaded). False when it cannot be added yet.
func addDocumentStartScript(win *application.WebviewWindow, source string) bool {
	ok := false
	application.InvokeSync(func() {
		native := win.NativeWindow()
		if native == nil {
			return
		}
		cs := C.CString(source)
		defer C.free(unsafe.Pointer(cs))
		ok = C.shellvane_wl_add_script(native, cs) == 1
	})
	return ok
}

// forgetCookies deletes what the app's web views keep for hosts (the
// sites' stored data and cookies), before a sign-in window opens: how many
// records and cookies, and whether it finished.
func forgetCookies(hosts []string) (int, bool) {
	cs := C.CString(strings.Join(hosts, "\n"))
	defer C.free(unsafe.Pointer(cs))
	// The site's stored data first (a web app keeps its state there too),
	// then any cookie of these hosts left.
	records := int(C.shellvane_wl_forget_data(cs))
	n := int(C.shellvane_wl_forget(cs))
	return max(n, 0) + max(records, 0), n >= 0 && records >= 0
}

// readPage returns the page the window shows, read by WebKit (false when
// it cannot be read now).
func readPage(win *application.WebviewWindow) (pageInfo, bool) {
	// The window's pointer is stored by Wails: read without waiting for the
	// main thread (the read itself goes there, with a timeout).
	native := win.NativeWindow()
	if native == nil {
		return pageInfo{}, false
	}
	out := C.shellvane_wl_read(native)
	if out == nil {
		return pageInfo{}, false
	}
	defer C.free(unsafe.Pointer(out))
	var page struct {
		U, T, C string
		P       bool
	}
	if json.Unmarshal([]byte(C.GoString(out)), &page) != nil {
		return pageInfo{}, false
	}
	return pageInfo{URL: page.U, Text: page.T, Password: page.P, ContentType: page.C}, true
}
