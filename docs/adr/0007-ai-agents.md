# 0007. AI agents reach servers through Shellvane

- Status: accepted
- Date: 2026-12-08

## Context

People now let coding and operations agents work on servers. Today an agent either gets its own SSH
keys and a shell, with nothing between it and production, or the person
copies commands back and forth. Shellvane already knows the hosts, how to
reach them (jump hosts, transports, credentials in the vault), which ones
are production, and keeps an audit log. Teams share their groups,
environments, snippets, procedures and rules through it.

Two questions were asked:

1. Should Shellvane manage AI agents? A general agent manager is out of
   scope: each agent has its own way of being configured and extended,
   and Shellvane would chase them. What fits is the narrow part where
   Shellvane is already the authority: **agents working on servers**.
2. Should teams share agent "skills"? Copying agent instruction files
   or skill folders around is the agents' business (Git, their plugin
   marketplaces). The operating knowledge a team keeps in Shellvane
   (snippets, procedures, notes on hosts) is what an agent needs to work
   on their servers, and it should have one source for people and agents.

Constraints: secrets must never reach the agent; nothing may run on a
server without the person seeing it; the feature must be off until the
person turns it on; the community edition must work on its own
(ADR 0006); `core/` does not import Wails.

## Options

1. **A plugin** (external JSON-RPC plugin) that runs commands. Plugins
   do not see the vault or the approval UI, and a third-party plugin able
   to run commands on servers is the risk we want to avoid. Rejected for
   the bridge; plugins stay the way to add agent-specific terminal rules.
2. **An HTTP API on localhost.** Any local process or web page could try
   it; it needs tokens, CORS, and a port. Rejected.
3. **An MCP server in the command-line companion** (`shellvane-cli mcp`,
   stdio), which forwards every call to the running app over the existing
   control channel (a socket or named pipe only the user can open). The
   app holds the policy, asks the person, runs the command with its own
   connection code, and writes the audit log. Agents that speak MCP (the
   common standard) connect with one line of configuration.

## Decision

Option 3, in phases.

**Phase 1 (this change)**

- `shellvane-cli mcp` serves the Model Context Protocol on stdin/stdout
  (`core/agentbridge`, no Wails). Tools:
  - `list_hosts`: name, address, group, tags and the host's notes, only for
    hosts agents may use;
  - `run_command`: one command on one host, with a reason shown to the
    person; output (64 KB at most), exit code;
  - `list_snippets`: the snippets on this computer (a team's shared
    snippets included), so the agent follows the team's way of doing
    things.
- **Off by default**: Settings → AI agents turns the bridge on. While it is
  off, or the app is not running, every call fails with a clear message.
- **Which hosts**: a connection option, inherited through groups like the
  others, *AI agents* (not allowed / allowed with approval). Unset means
  not allowed: a person opts in a group (for example `shop-qat`) and can
  keep `shop-prd` out.
- **Every command is approved** in the app: a dialog shows the agent, the
  host and its group, the command and the agent's reason; commands that
  match the dangerous-command patterns are marked. **Run** or **Deny**; no
  answer in 2 minutes is a denial. There is no "always allow" in phase 1.
- The command runs with the host's own connection (jump hosts, transport,
  vault credentials); the agent never sees a password, key or token, and
  cannot open a shell or a tunnel.
- **Audit log**: `agent.exec` (agent name, host, exit code, command) and
  `agent.denied`, in the existing log (Automation → Audit log).

**Phase 2**

- Team knowledge as MCP prompts and resources: procedures (Markdown with
  commands), environment descriptions and the team's notes on hosts, read
  from the same objects the team already shares. A field *Instructions for
  agents* on environments and groups.
- Rules from the team apply to agents too (commands never allowed, hosts
  never shown), and an agent cannot change them.
- Time-boxed approvals ("allow read-only commands on this host for 15
  minutes"), with dangerous commands always asked.

**Phase 3**

- Agents started by Shellvane on a host, in tmux inside an environment,
  with their state (working, waiting for an answer, done) shown on the tab,
  and rules ready for the common agents' prompts.

## Consequences

- One source of truth: the hosts, credentials and rules people use are
  the ones agents use, and every command an agent ran is in the log with
  its approval.
- The app must be running and someone must be at it: agents cannot work
  unattended in phase 1. This is intended.
- The control channel now carries long requests (an approval can take two
  minutes); requests stay one per connection.
- The MCP surface is a contract: tool names and fields are kept stable,
  and new ones are added rather than changed.
- Revisit when agents support richer approval flows in the protocol
  itself (elicitation), which could replace the app's dialog for
  agents run from a terminal.
