package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"

	"github.com/csturiale/shellvane/app"
	"github.com/csturiale/shellvane/core/errs"
)

// fileRequest is one file operation from another app, e.g.
// {"id": 1, "op": "list", "args": {"fs": "…", "path": "/var/log"}}.
type fileRequest struct {
	ID   json.RawMessage `json:"id,omitempty"`
	Op   string          `json:"op"`
	Args json.RawMessage `json:"args,omitempty"`
}

// fileResponse answers a fileRequest; Message is the error in the user's
// language, for the app to show.
type fileResponse struct {
	ID     json.RawMessage `json:"id,omitempty"`
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *fileError      `json:"error,omitempty"`
}

type fileError struct {
	Code    errs.Code      `json:"code"`
	Params  map[string]any `json:"params,omitempty"`
	Message string         `json:"message"`
}

// files lets another app (a file manager) use the files of saved hosts
// through the running Shellvane, which asks the user the first time:
//
//	files --client <name> <op> [json args]   one operation
//	files --client <name>                    one JSON request per line on
//	                                         stdin, answers on stdout
//
// Requests on stdin run concurrently (one may wait for the user's
// approval); answers carry the request's id.
func (c *cli) files(args []string, stdin io.Reader) int {
	client := ""
	if len(args) >= 2 && args[0] == "--client" {
		client, args = strings.TrimSpace(args[1]), args[2:]
	}
	if client == "" {
		fmt.Fprintln(c.err, c.t("cli.usage", nil))
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	enc := json.NewEncoder(c.out)
	if len(args) > 0 {
		req := fileRequest{Op: args[0]}
		if len(args) > 1 {
			req.Args = json.RawMessage(args[1])
			if !json.Valid(req.Args) {
				fmt.Fprintln(c.err, c.t("cli.usage", nil))
				return 2
			}
		}
		resp := c.fileOp(ctx, client, req)
		enc.Encode(resp)
		if !resp.OK {
			return 1
		}
		return 0
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	write := func(r fileResponse) {
		mu.Lock()
		defer mu.Unlock()
		enc.Encode(r)
	}
	sc := bufio.NewScanner(stdin)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var req fileRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			write(c.fileFailure(nil, errs.New(app.ErrFileClientBadRequest, nil)))
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			write(c.fileOp(ctx, client, req))
		}()
	}
	wg.Wait()
	return 0
}

// fileOp relays one operation to the running app.
func (c *cli) fileOp(ctx context.Context, client string, req fileRequest) fileResponse {
	resp, err := app.SendControlContext(ctx, filepath.Dir(c.dbPath), app.ControlRequest{Cmd: "files", Client: client, Op: req.Op, Args: req.Args})
	if err != nil {
		return c.fileFailure(req.ID, err)
	}
	if !resp.OK && resp.Error != nil {
		return c.fileFailure(req.ID, errs.New(resp.Error.Code, errs.Params(resp.Error.Params)))
	}
	return fileResponse{ID: req.ID, OK: true, Result: resp.Result}
}

func (c *cli) fileFailure(id json.RawMessage, err error) fileResponse {
	p := errs.ToPayload(err)
	return fileResponse{ID: id, Error: &fileError{Code: p.Code, Params: p.Params, Message: c.message(err)}}
}
