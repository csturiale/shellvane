package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/csturiale/shellvane/core/agentbridge"
	"github.com/csturiale/shellvane/core/audit"
	"github.com/csturiale/shellvane/core/errs"
	"github.com/csturiale/shellvane/core/hosts"
	"github.com/csturiale/shellvane/core/snippets"
)

// Events of the agent service.
const (
	// EventAgentRequest asks the user to approve a command (AgentRequest).
	EventAgentRequest = "agent:request"
	// EventAgentClosed tells that a request was answered or expired (its ID).
	EventAgentClosed = "agent:closed"
)

// Error codes of the agent service.
const (
	ErrAgentsOff           errs.Code = "agents.off"
	ErrAgentHostNotFound   errs.Code = "agents.hostNotFound"
	ErrAgentHostNotAllowed errs.Code = "agents.hostNotAllowed"
	ErrAgentDenied         errs.Code = "agents.denied"
	ErrAgentTimeout        errs.Code = "agents.timeout"
	ErrAgentBadRequest     errs.Code = "agents.badRequest"
	ErrAgentCommandFailed  errs.Code = "agents.failed"
)

const (
	// agentApproval is how long a request waits for the user.
	agentApproval = 2 * time.Minute
	// agentOutput bounds the output returned to an agent.
	agentOutput = 64 << 10
	// Command timeouts, in seconds.
	agentTimeoutDefault = 60
	agentTimeoutMax     = 600
)

// AgentRequest is a command an agent asks to run, shown for approval.
type AgentRequest struct {
	ID      string `json:"id"`
	Agent   string `json:"agent"`
	HostID  string `json:"hostId"`
	Host    string `json:"host"`
	Group   string `json:"group"`
	Address string `json:"address"`
	Command string `json:"command"`
	Reason  string `json:"reason"`
	// Expires is when the request is denied unanswered (RFC 3339).
	Expires string `json:"expires"`
}

type pendingAgent struct {
	req    AgentRequest
	answer chan bool
}

// AgentService lets AI agents use the hosts the user opened to them, each
// command approved in the app (docs/adr/0007-ai-agents.md).
type AgentService struct {
	hosts    *hosts.Repo
	snippets *snippets.Repo
	audit    *audit.Log
	emit     Emitter
	// run executes an approved command (the session pool's exec channel).
	run func(ctx context.Context, hostID, owner, command string, limit int) commandResult

	mu      sync.Mutex
	enabled bool
	pending map[string]*pendingAgent
}

// NewAgentService returns a service, off until the UI enables it.
func NewAgentService(h *hosts.Repo, sn *snippets.Repo, sessions *SessionService, log *audit.Log, emit Emitter) *AgentService {
	s := &AgentService{hosts: h, snippets: sn, audit: log, emit: emit, pending: map[string]*pendingAgent{}}
	if sessions != nil {
		s.run = sessions.runCommand
	}
	return s
}

// SetEnabled turns agent access on or off (a preference the UI sends at
// start and when it changes). Turning it off denies what is waiting.
func (s *AgentService) SetEnabled(on bool) {
	s.mu.Lock()
	s.enabled = on
	var waiting []*pendingAgent
	if !on {
		for _, p := range s.pending {
			waiting = append(waiting, p)
		}
	}
	s.mu.Unlock()
	for _, p := range waiting {
		s.answer(p, false)
	}
}

// Pending returns the requests waiting for an answer (a reloaded window).
func (s *AgentService) Pending() []AgentRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []AgentRequest{}
	for _, p := range s.pending {
		out = append(out, p.req)
	}
	return out
}

// Answer approves or denies a request; an unknown or closed one is ignored.
func (s *AgentService) Answer(id string, run bool) {
	s.mu.Lock()
	p := s.pending[id]
	s.mu.Unlock()
	if p != nil {
		s.answer(p, run)
	}
}

func (s *AgentService) answer(p *pendingAgent, run bool) {
	select {
	case p.answer <- run:
	default: // already answered
	}
}

// AgentHandler answers the tool calls relayed by the control channel
// (Control.Agents); a package function, so the UI gets no binding for it.
func AgentHandler(s *AgentService) func(ctx context.Context, agent, tool string, args json.RawMessage) (json.RawMessage, error) {
	return s.call
}

// call answers a tool call; the result is the tool's JSON.
func (s *AgentService) call(ctx context.Context, agent, tool string, args json.RawMessage) (json.RawMessage, error) {
	b := agentBackend{s}
	var out any
	var err error
	switch tool {
	case "list_hosts":
		out, err = b.Hosts(ctx, agent)
	case "list_snippets":
		out, err = b.Snippets(ctx, agent)
	case "run_command":
		var req agentbridge.RunRequest
		if err := json.Unmarshal(args, &req); err != nil {
			return nil, errs.Wrap(err, ErrAgentBadRequest, nil)
		}
		out, err = b.Run(ctx, agent, req)
	default:
		return nil, errs.New(ErrAgentBadRequest, errs.Params{"tool": tool})
	}
	if err != nil {
		return nil, err
	}
	return json.Marshal(out)
}

// agentBackend implements agentbridge.Backend (a separate type, so its
// methods are not bound to the UI).
type agentBackend struct{ s *AgentService }

type agentHost struct {
	agentbridge.Host
	id string
}

// allowed lists the hosts open to agents.
func (s *AgentService) allowed(ctx context.Context) ([]agentHost, []hosts.Host, error) {
	s.mu.Lock()
	on := s.enabled
	s.mu.Unlock()
	if !on {
		return nil, nil, errs.New(ErrAgentsOff, nil)
	}
	inv, err := s.hosts.List(ctx)
	if err != nil {
		return nil, nil, err
	}
	groups := map[string]hosts.Group{}
	for _, g := range inv.Groups {
		groups[g.ID] = g
	}
	path := func(id string) string {
		var parts []string
		for seen := 0; id != "" && seen < 64; seen++ {
			g := groups[id]
			parts = append([]string{g.Name}, parts...)
			id = g.ParentID
		}
		return strings.Join(parts, "/")
	}
	var out []agentHost
	for _, h := range inv.Hosts {
		res, err := s.hosts.Resolve(ctx, h)
		if err != nil {
			return nil, nil, err
		}
		if res.Settings.Agents == nil || !*res.Settings.Agents {
			continue
		}
		addr := h.Hostname
		if p := res.Settings.Port; p != nil && *p != 22 {
			addr += ":" + strconv.Itoa(*p)
		}
		if u := res.Settings.User; u != nil && *u != "" {
			addr = *u + "@" + addr
		}
		tags := h.Tags
		if len(tags) == 0 {
			tags = nil
		}
		out = append(out, agentHost{id: h.ID, Host: agentbridge.Host{
			Name: h.Name, Address: addr, Group: path(h.GroupID), Tags: tags, Notes: h.Notes,
		}})
	}
	return out, inv.Hosts, nil
}

func (b agentBackend) Hosts(ctx context.Context, _ string) ([]agentbridge.Host, error) {
	list, _, err := b.s.allowed(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]agentbridge.Host, len(list))
	for i, h := range list {
		out[i] = h.Host
	}
	return out, nil
}

func (b agentBackend) Snippets(ctx context.Context, _ string) ([]agentbridge.Snippet, error) {
	if _, _, err := b.s.allowed(ctx); err != nil {
		return nil, err
	}
	out := []agentbridge.Snippet{}
	if b.s.snippets == nil {
		return out, nil
	}
	list, err := b.s.snippets.List(ctx)
	if err != nil {
		return nil, err
	}
	for _, sn := range list {
		out = append(out, agentbridge.Snippet{Folder: sn.Folder, Name: sn.Name, Body: sn.Body})
	}
	return out, nil
}

func (b agentBackend) Run(ctx context.Context, agent string, req agentbridge.RunRequest) (agentbridge.RunResult, error) {
	s := b.s
	req.Host, req.Command, req.Reason = strings.TrimSpace(req.Host), strings.TrimSpace(req.Command), strings.TrimSpace(req.Reason)
	if req.Host == "" || req.Command == "" {
		return agentbridge.RunResult{}, errs.New(ErrAgentBadRequest, nil)
	}
	list, all, err := s.allowed(ctx)
	if err != nil {
		return agentbridge.RunResult{}, err
	}
	var host *agentHost
	for i, h := range list {
		if h.id == req.Host || strings.EqualFold(h.Name, req.Host) {
			host = &list[i]
			break
		}
	}
	if host == nil {
		for _, h := range all {
			if h.ID == req.Host || strings.EqualFold(h.Name, req.Host) {
				return agentbridge.RunResult{}, errs.New(ErrAgentHostNotAllowed, errs.Params{"host": h.Name})
			}
		}
		return agentbridge.RunResult{}, errs.New(ErrAgentHostNotFound, errs.Params{"host": req.Host})
	}

	p := &pendingAgent{answer: make(chan bool, 1), req: AgentRequest{
		ID: uuid.NewString(), Agent: agent, HostID: host.id, Host: host.Name, Group: host.Group,
		Address: host.Address, Command: req.Command, Reason: req.Reason,
		Expires: time.Now().Add(agentApproval).UTC().Format(time.RFC3339),
	}}
	s.mu.Lock()
	s.pending[p.req.ID] = p
	s.mu.Unlock()
	s.emit(EventAgentRequest, p.req)
	timer := time.NewTimer(agentApproval)
	var run bool
	var expired bool
	select {
	case run = <-p.answer:
	case <-timer.C:
		expired = true
	case <-ctx.Done():
	}
	timer.Stop()
	s.mu.Lock()
	delete(s.pending, p.req.ID)
	s.mu.Unlock()
	s.emit(EventAgentClosed, p.req.ID)

	if !run {
		detail := "denied: " + quoteShort(req.Command)
		switch {
		case expired:
			detail = "not answered: " + quoteShort(req.Command)
		case ctx.Err() != nil:
			detail = "withdrawn by the agent: " + quoteShort(req.Command)
		}
		s.record("agent.denied", host.Name, agent, detail)
		if expired {
			return agentbridge.RunResult{}, errs.New(ErrAgentTimeout, nil)
		}
		return agentbridge.RunResult{}, errs.New(ErrAgentDenied, nil)
	}

	timeout := req.Timeout
	if timeout <= 0 {
		timeout = agentTimeoutDefault
	}
	timeout = min(timeout, agentTimeoutMax)
	runCtx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()
	r := s.run(runCtx, host.id, "agent:"+p.req.ID, req.Command, agentOutput)
	if r.Error != "" {
		s.record("agent.exec", host.Name, agent, r.Error+": "+quoteShort(req.Command))
		if r.Error == string(errCommandCancelled) && runCtx.Err() == context.DeadlineExceeded {
			return agentbridge.RunResult{}, errs.New(ErrAgentCommandFailed, errs.Params{"error": fmt.Sprintf("stopped after %d seconds", timeout), "output": r.Output})
		}
		return agentbridge.RunResult{}, errs.New(ErrAgentCommandFailed, errs.Params{"error": r.Error, "output": r.Output})
	}
	s.record("agent.exec", host.Name, agent, fmt.Sprintf("exit %d: %s", r.ExitCode, quoteShort(req.Command)))
	return agentbridge.RunResult{ExitCode: r.ExitCode, Output: r.Output, Truncated: r.Truncated}, nil
}

func (s *AgentService) record(kind, host, agent, detail string) {
	if s.audit == nil {
		return
	}
	if err := s.audit.Add(context.Background(), kind, host, agent, detail); err != nil {
		log.Printf("audit: %v", err)
	}
}
