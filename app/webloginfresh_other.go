//go:build !windows

package app

import "github.com/wailsapp/wails/v3/pkg/application"

// freshInWindow: here the cookies are forgotten before the window opens
// (forgetCookies), where the platform allows it.
const freshInWindow = false

// forgetCookiesIn is not needed here.
func forgetCookiesIn(*application.WebviewWindow, []string) (int, bool) { return 0, false }
