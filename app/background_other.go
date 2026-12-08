//go:build !darwin || !cgo

package app

import "github.com/wailsapp/wails/v3/pkg/application"

// KeepRunningInBackground: on Windows the web view's own throttling is
// turned off by the browser arguments (BackgroundBrowserArgs); elsewhere
// there is nothing to do.
func KeepRunningInBackground(*application.WebviewWindow) {}
