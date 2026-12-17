package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/csturiale/shellvane/app"
	"github.com/csturiale/shellvane/core/agentbridge"
	"github.com/csturiale/shellvane/core/errs"
	"github.com/csturiale/shellvane/core/version"
)

// mcp serves the Model Context Protocol on stdin and stdout for an AI
// agent; every tool call goes to the running app, which applies the
// user's choices and asks before running anything.
func (c *cli) mcp() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := agentbridge.Serve(ctx, os.Stdin, os.Stdout, mcpBackend{c}, version.Version); err != nil && !errors.Is(err, context.Canceled) {
		return c.fail(err)
	}
	return 0
}

type mcpBackend struct{ c *cli }

// call relays one tool call; coded errors come back as the CLI's
// translated message, which the agent reads.
func (b mcpBackend) call(ctx context.Context, agent, tool string, args any, out any) error {
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	resp, err := app.SendControlContext(ctx, filepath.Dir(b.c.dbPath), app.ControlRequest{Cmd: "agent", Agent: agent, Tool: tool, Args: raw})
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New(b.c.message(err))
	}
	if !resp.OK && resp.Error != nil {
		return errors.New(b.c.message(errs.New(resp.Error.Code, errs.Params(resp.Error.Params))))
	}
	return json.Unmarshal(resp.Result, out)
}

func (b mcpBackend) Hosts(ctx context.Context, agent string) ([]agentbridge.Host, error) {
	var out []agentbridge.Host
	return out, b.call(ctx, agent, "list_hosts", struct{}{}, &out)
}

func (b mcpBackend) Snippets(ctx context.Context, agent string) ([]agentbridge.Snippet, error) {
	var out []agentbridge.Snippet
	return out, b.call(ctx, agent, "list_snippets", struct{}{}, &out)
}

func (b mcpBackend) Run(ctx context.Context, agent string, req agentbridge.RunRequest) (agentbridge.RunResult, error) {
	var out agentbridge.RunResult
	return out, b.call(ctx, agent, "run_command", req, &out)
}
