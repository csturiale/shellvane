# 0008. Other apps use hosts' files through Shellvane

- Status: accepted
- Date: 2026-12-15

## Context

File managers on the same computer want to show the files of the servers
people keep in Shellvane, next to local folders, so that copying between a
laptop and `shop-prd` is a drag like any other. Until now they could only
open an `sftp://` link, which shows the files in Shellvane's own window.

Reaching the server themselves would mean repeating what Shellvane already
does: jump hosts, transports, the vault, keys on smart cards, known hosts.
Passing them the credentials is out of the question.

Constraints: credentials never leave Shellvane; a process of the user must
not reach a server's files without the user knowing; `core/` does not
import Wails; the control channel serves one request per connection.

## Options

1. **Export the connection settings** (`ssh` arguments, as `connect --ssh`
   does) and let the other app run `sftp`. Breaks on everything that only
   Shellvane can do (vault credentials, brokers, transports), and passes
   the responsibility for host keys to another program. Rejected.
2. **A local SFTP or WebDAV server** for each host. Needs ports, tokens and
   a protocol surface much larger than file managers use. Rejected.
3. **File operations on the control channel**, relayed by
   `shellvane-cli files`, served by the app's existing files service on its
   pooled connections. The app asks the user the first time an app opens a
   host.

## Decision

Option 3.

- `shellvane-cli files --client <app>` reads one JSON request per line on
  stdin (`{"id": 1, "op": "list", "args": {"fs": "…", "path": "/var/log"}}`)
  and writes one answer per line (`{"id": 1, "ok": true, "result": …}`, or
  `"error": {"code", "params", "message"}` with the message in the user's
  language). Requests run concurrently, since one may wait for approval.
  `shellvane-cli files --client <app> <op> [json]` does a single operation.
- Operations: `hosts`, `connect` (host name or ID → file system ID and home
  folder), `home`, `list`, `preview`, `mkdir`, `rename`, `remove`,
  `transfer` (between `local` and a file system the app opened, with the
  files service's conflict policies), `transfers` (the app's own),
  `cancel`, `disconnect`.
- **Approval**: the first `connect` of an app to a host opens a window in
  Shellvane (the app's name, the host, its group and address). **Allow**
  holds until Shellvane quits; **Deny**, Escape or two minutes without an
  answer refuse. Closing the connection withdraws the request.
- An app only reaches the file systems it opened, never the ones of the
  Shellvane window or of another app, and never the local disk except as a
  transfer's end (it has that already).
- Transfers appear in Shellvane's transfer list like the user's own.
- **Audit log**: `files.client.allowed`, `files.client.denied`, and every
  change (`mkdir`, `rename`, `remove`, `transfer`) with the app's name.
- `shellvane-cli list --json` lists the hosts (ID, name, group path,
  address) for the app's sidebar, without asking: the CLI already prints
  them.

## Consequences

- File managers get remote panes with Shellvane's connections and no
  credentials, and the person decides, per app and host, who sees what.
- The app name is what the other program says: it identifies, it does not
  authenticate. The boundary is the user's account (the control socket is
  only theirs) plus the approval; a program of the user could already read
  their files.
- The operations are a contract: names and fields are kept stable, new
  ones are added rather than changed.
- Revisit: remembering an approval across restarts, and a list of allowed
  apps in Settings to revoke one before quitting.
