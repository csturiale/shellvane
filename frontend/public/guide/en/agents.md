# AI agents {#top}

AI agents that support MCP (the Model Context Protocol) can use the hosts you keep in Shellvane: they list the hosts you open to them and ask to run commands, and you approve each command in Shellvane. The agent never sees passwords, keys or jump hosts: commands run with the host's own connection, as if you opened it.

Nothing is open until you choose: agents are off by default, and so is every host.

## Turn agents on {#enable}

1. In **Settings › AI agents**, check **Let AI agents use Shellvane**.
2. Add Shellvane to the agent as a local ("stdio") MCP server that runs the command `shellvane-cli mcp`. Agents configured with a JSON file take:

   `{"mcpServers": {"shellvane": {"command": "shellvane-cli", "args": ["mcp"]}}}`
3. Choose the hosts (below).

Shellvane must be running: `shellvane-cli mcp` passes every request to the open app.

## Choose the hosts {#hosts}

When you edit a group or a host, **AI agents** (under **Advanced**) says whether agents may use it: **Allowed** or **Not allowed**. Like the other options, a host inherits from its groups; a host that no group allows is not open. A common choice: allow the test groups (`shop-qat`), leave production closed.

Agents see each open host's name, address, group, tags and notes: notes are a good place for what an agent should know ("nginx logs in /var/log/nginx").

## Approve commands {#approve}

Each command an agent asks to run opens a window in Shellvane with the agent, the host and its group, the command and the agent's reason. **Run** runs it once; **Deny** or Escape refuses it. A command that matches the list of dangerous commands (**Settings › Broadcast**) is marked in red. Without an answer within two minutes, the command is denied. When Shellvane is not in front, a system notification tells you that an agent is waiting.

Approved commands run without a terminal, like runbook steps: no prompts, no interactive programs, at most 64 KB of output returned to the agent, stopped after 60 seconds unless the agent asks for more (10 minutes at most).

There is no "always allow": every command is asked.

## What the agent can do {#tools}

- **list_hosts**: the hosts open to agents;
- **run_command**: run a command on one of them, after your approval;
- **list_snippets**: your snippets, so the agent follows your usual commands.

## Audit {#audit}

Every approved command (`agent.exec`, with its exit code) and every refused one (`agent.denied`) is in **Automation › Audit log**, with the agent's name.
