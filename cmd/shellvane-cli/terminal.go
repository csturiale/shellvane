package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/csturiale/shellvane/app"
	"github.com/csturiale/shellvane/core/errs"
)

// terminal opens a shell of this computer in a folder in the running
// Shellvane:
//
//	terminal [dir]                            a new pane (dir: the current folder)
//	terminal --client <app> [--follow] <dir>  for another app (a file manager):
//	    the pane it opened comes forward in dir instead of a new one; with
//	    --follow it only moves there when its shell waits at the prompt,
//	    without bringing the window forward. Answers in JSON
//	    ({"ok":true,"result":{"opened":…,"moved":…}}), like "files".
func (c *cli) terminal(args []string) int {
	req := app.ControlRequest{Cmd: "terminal"}
	for len(args) > 0 {
		switch {
		case args[0] == "--client" && len(args) > 1:
			req.Client, args = args[1], args[2:]
		case args[0] == "--follow":
			req.Follow, args = true, args[1:]
		default:
			if req.Dir != "" {
				fmt.Fprintln(c.err, c.t("cli.usage", nil))
				return 2
			}
			req.Dir, args = args[0], args[1:]
		}
	}
	if req.Follow && req.Client == "" {
		fmt.Fprintln(c.err, c.t("cli.usage", nil))
		return 2
	}
	if req.Dir == "" {
		req.Dir, _ = os.Getwd()
	}
	if abs, err := filepath.Abs(req.Dir); err == nil {
		req.Dir = abs
	}
	if req.Client == "" {
		return c.control(req)
	}
	resp, err := app.SendControl(filepath.Dir(c.dbPath), req)
	var answer fileResponse
	switch {
	case err != nil:
		answer = c.fileFailure(nil, err)
	case !resp.OK && resp.Error != nil:
		answer = c.fileFailure(nil, errs.New(resp.Error.Code, errs.Params(resp.Error.Params)))
	default:
		answer = fileResponse{OK: true, Result: resp.Result}
	}
	json.NewEncoder(c.out).Encode(answer)
	if !answer.OK {
		return 1
	}
	return 0
}
