//go:build (!darwin && !linux) || !cgo || (linux && (gtk3 || android || server))

package app

import "github.com/wailsapp/wails/v3/pkg/application"

// addDocumentStartScript is not available here: on Windows the script is
// given with the window's options instead (see WebLoginWindow); elsewhere
// (Linux with GTK 3) the sign-in relies on the probe run while the page is
// open.
func addDocumentStartScript(*application.WebviewWindow, string) bool { return false }

// forgetCookies is not available here before the window opens: on Windows
// it is done in the window (forgetCookiesIn), elsewhere the web view keeps
// its cookies.
func forgetCookies([]string) (int, bool) { return 0, false }

// readPage is not available here: the probe in the start script reports
// what the page shows.
func readPage(*application.WebviewWindow) (pageInfo, bool) { return pageInfo{}, false }
