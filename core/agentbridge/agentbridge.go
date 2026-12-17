// Package agentbridge serves the Model Context Protocol (MCP) on a stream,
// so that AI agents can list the hosts they may use and ask to run a
// command on one of them. It holds no policy: every call goes to a
// Backend (the running app), which decides, asks the person and runs the
// command. See docs/adr/0007-ai-agents.md.
package agentbridge

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
)

// Host is a host an agent may use.
type Host struct {
	Name    string   `json:"name"`
	Address string   `json:"address"`
	Group   string   `json:"group,omitempty"`
	Tags    []string `json:"tags,omitempty"`
	Notes   string   `json:"notes,omitempty"`
}

// Snippet is a saved command (a team's shared ones included).
type Snippet struct {
	Folder string `json:"folder,omitempty"`
	Name   string `json:"name"`
	Body   string `json:"body"`
}

// RunRequest asks to run one command on one host.
type RunRequest struct {
	Host    string `json:"host"`
	Command string `json:"command"`
	Reason  string `json:"reason"`
	// Timeout in seconds (the backend bounds it).
	Timeout int `json:"timeout,omitempty"`
}

// RunResult is what the command did.
type RunResult struct {
	ExitCode  int    `json:"exitCode"`
	Output    string `json:"output"`
	Truncated bool   `json:"truncated,omitempty"`
}

// Backend answers the tools. agent is the client's name, as it introduced
// itself (its MCP client name).
type Backend interface {
	Hosts(ctx context.Context, agent string) ([]Host, error)
	Run(ctx context.Context, agent string, req RunRequest) (RunResult, error)
	Snippets(ctx context.Context, agent string) ([]Snippet, error)
}

// Protocol versions this server speaks, newest first.
var protocolVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

// maxLine bounds one message.
const maxLine = 4 << 20

type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type server struct {
	backend Backend
	version string

	mu    sync.Mutex
	agent string
	out   *json.Encoder
	wmu   sync.Mutex
}

// Serve reads newline-delimited JSON-RPC messages from r and writes the
// answers to w until r ends or ctx is done. Requests are answered
// concurrently (an approval can take minutes while the agent pings).
func Serve(ctx context.Context, r io.Reader, w io.Writer, b Backend, version string) error {
	s := &server{backend: b, version: version, agent: "agent", out: json.NewEncoder(w)}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), maxLine)
	// When the agent closes the stream, calls still running are withdrawn
	// (an approval waiting in the app is closed).
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	for sc.Scan() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var m message
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			s.write(response{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{Code: -32700, Message: "parse error"}})
			continue
		}
		if len(m.ID) == 0 || m.Method == "" {
			continue // a notification, or an answer to nothing we asked
		}
		if m.Method == "initialize" {
			s.write(s.handle(ctx, m)) // in order: it names the agent
			continue
		}
		wg.Add(1)
		go func(m message) {
			defer wg.Done()
			s.write(s.handle(ctx, m))
		}(m)
	}
	return sc.Err()
}

func (s *server) write(r response) {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	_ = s.out.Encode(r)
}

func (s *server) agentName() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.agent
}

func (s *server) handle(ctx context.Context, m message) response {
	res := response{JSONRPC: "2.0", ID: m.ID}
	switch m.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
			ClientInfo      struct {
				Name string `json:"name"`
			} `json:"clientInfo"`
		}
		_ = json.Unmarshal(m.Params, &p)
		if name := strings.TrimSpace(p.ClientInfo.Name); name != "" {
			s.mu.Lock()
			s.agent = name
			s.mu.Unlock()
		}
		version := protocolVersions[0]
		for _, v := range protocolVersions {
			if v == p.ProtocolVersion {
				version = v
			}
		}
		res.Result = map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "shellvane", "version": s.version},
			"instructions": "Shellvane runs commands on the user's saved servers. Each command is shown to the user, " +
				"who approves or denies it; give a short reason. Use list_hosts first, and list_snippets for the team's usual commands.",
		}
	case "ping":
		res.Result = map[string]any{}
	case "tools/list":
		res.Result = map[string]any{"tools": tools}
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(m.Params, &p); err != nil {
			res.Error = &rpcError{Code: -32602, Message: "invalid params"}
			return res
		}
		text, err := s.call(ctx, p.Name, p.Arguments)
		if errors.Is(err, errUnknownTool) {
			res.Error = &rpcError{Code: -32602, Message: "unknown tool: " + p.Name}
			return res
		}
		if err != nil {
			res.Result = toolResult(err.Error(), true)
			return res
		}
		res.Result = toolResult(text, false)
	default:
		res.Error = &rpcError{Code: -32601, Message: "method not found: " + m.Method}
	}
	return res
}

func toolResult(text string, isError bool) map[string]any {
	return map[string]any{
		"content": []map[string]any{{"type": "text", "text": text}},
		"isError": isError,
	}
}

var errUnknownTool = errors.New("unknown tool")

func (s *server) call(ctx context.Context, name string, args json.RawMessage) (string, error) {
	agent := s.agentName()
	switch name {
	case "list_hosts":
		hosts, err := s.backend.Hosts(ctx, agent)
		if err != nil {
			return "", err
		}
		if len(hosts) == 0 {
			return "No host is open to agents. The user allows them per group or host in Shellvane (connection options, AI agents).", nil
		}
		return jsonText(hosts)
	case "list_snippets":
		list, err := s.backend.Snippets(ctx, agent)
		if err != nil {
			return "", err
		}
		return jsonText(list)
	case "run_command":
		var req RunRequest
		if len(args) > 0 {
			if err := json.Unmarshal(args, &req); err != nil {
				return "", fmt.Errorf("invalid arguments: %v", err)
			}
		}
		req.Host, req.Command, req.Reason = strings.TrimSpace(req.Host), strings.TrimSpace(req.Command), strings.TrimSpace(req.Reason)
		if req.Host == "" || req.Command == "" {
			return "", errors.New("host and command are required")
		}
		r, err := s.backend.Run(ctx, agent, req)
		if err != nil {
			return "", err
		}
		var b strings.Builder
		fmt.Fprintf(&b, "exit code: %d\n", r.ExitCode)
		if r.Output != "" {
			b.WriteString("\n")
			b.WriteString(r.Output)
		}
		if r.Truncated {
			b.WriteString("\n(output truncated)")
		}
		return b.String(), nil
	}
	return "", errUnknownTool
}

func jsonText(v any) (string, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	return string(b), err
}

var tools = []map[string]any{
	{
		"name":        "list_hosts",
		"description": "List the servers saved in Shellvane that the user lets agents use: name, address, group, tags and the team's notes.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		"annotations": map[string]any{"readOnlyHint": true},
	},
	{
		"name": "run_command",
		"description": "Run one shell command on a saved server and return its exit code and output. " +
			"The user sees the command and your reason in Shellvane and approves or denies it; it runs without a terminal (no prompts, no interactive programs).",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"host":    map[string]any{"type": "string", "description": "Host name as list_hosts shows it."},
				"command": map[string]any{"type": "string", "description": "The shell command."},
				"reason":  map[string]any{"type": "string", "description": "Why, in one sentence, shown to the user."},
				"timeout": map[string]any{"type": "integer", "description": "Seconds before the command is stopped (default 60, at most 600)."},
			},
			"required": []string{"host", "command", "reason"},
		},
		"annotations": map[string]any{"destructiveHint": true, "openWorldHint": true},
	},
	{
		"name":        "list_snippets",
		"description": "List the user's and the team's saved commands (snippets), to follow their usual way of doing things.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		"annotations": map[string]any{"readOnlyHint": true},
	},
}
