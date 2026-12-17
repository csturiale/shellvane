# Shellvane

**All your servers, one calm place.** Shellvane is a free, open-source
desktop app for SSH, SFTP and tunnels on Windows, macOS and Linux, made
for people who spend their day connected to many hosts.

[Download](https://shellvane.com/download/) ·
[Guide](https://shellvane.com/docs/) ·
[Plugins](https://shellvane.com/plugins/) ·
[Roadmap](ROADMAP.md)

![Shellvane: start an environment, broadcast to three hosts, copy a file over SFTP](docs/media/demo.gif)

## Why Shellvane

- **Environments in one click.** Sign in to the cloud, open the jump host,
  start the tunnels and set the Kubernetes context with one click, then stop
  it all together. A generator creates dozens of them (`shop-prd`,
  `shop-qat`, `pay-prd`…) from one model, and models can be shared as
  plugins.
- **Terminals that keep working.** Tabs, splits, broadcast to many hosts
  with checks on dangerous commands, search, recordings, ZMODEM and trzsz
  transfers, detachable windows. Sessions reconnect on their own and keep
  running while the app is in the background.
- **Every way of signing in.** Keys, agents (OpenSSH, Pageant, 1Password,
  Bitwarden), 2FA with TOTP, OpenSSH and short-lived certificates (Vault,
  step-ca), PKCS#11, Kerberos, AWS SSM, Azure Bastion and Google IAP, and
  passwords read from HashiCorp Vault, CyberArk, Conjur, Teleport or
  Boundary.
- **Secrets that stay yours.** An encrypted vault (Argon2id +
  XChaCha20-Poly1305), the system keychain, Touch ID and Windows Hello,
  auto-lock. No account, no telemetry; optional end-to-end encrypted sync
  through a folder, WebDAV, Git or S3.
- **Files and tunnels.** Dual-pane SFTP, also server to server, with a
  queue, resume and remote editing; local, remote, dynamic and Unix socket
  tunnels; X11 forwarding.
- **Bring your hosts.** Reads `~/.ssh/config` and `known_hosts` without
  changing them, and imports from PuTTY, KiTTY, MobaXterm, SecureCRT,
  WinSCP, FileZilla, Tabby, mRemoteNG and Termius. Inventories for AWS,
  Google Cloud, Azure, Kubernetes, Ansible, Terraform, Proxmox and NetBox
  come as plugins. Coming from another app?
  [See what changes](https://shellvane.com/switch/).
- **Automation.** Snippets with variables, runbooks across hosts, startup
  scripts with expect, rules that react to the output, a command palette
  and a CLI companion.

| Environments | Broadcast | SFTP |
| --- | --- | --- |
| ![An environment started: jump host and tunnels](docs/media/environment.png) | ![One command sent to three hosts](docs/media/broadcast.png) | ![Dual-pane SFTP with a finished transfer](docs/media/sftp.png) |

Free with every feature: no trial, no paid tier, no account. Shellvane is
funded by [donations](https://shellvane.com/support/).

## Install

Download the app for Windows, macOS (Apple silicon) or Linux (.deb, .rpm,
AppImage) from [shellvane.com](https://shellvane.com/download/) or the
[latest release](https://github.com/csturiale/shellvane/releases/latest).
It updates itself afterwards, and every update is checked against a signed
manifest.

On a Mac with [Homebrew](https://brew.sh) (recent Homebrew asks to trust a
third-party tap first, hence `brew trust`):

```sh
brew tap csturiale/shellvane && brew trust csturiale/shellvane && brew install --cask shellvane && brew install shellvane-cli
```

## Help and contributions

- Questions and bugs: [issues](https://github.com/csturiale/shellvane/issues).
  Security problems: [docs/SECURITY.md](docs/SECURITY.md).
- Code, translations, color schemes, snippets and plugins:
  [CONTRIBUTING.md](CONTRIBUTING.md).
- Design decisions: [docs/adr](docs/adr).
- License: [GNU AGPL-3.0](LICENSE).

If Shellvane is useful to you, a star on GitHub helps others find it.

## Build from source

### Layout

| Path | Contents |
| --- | --- |
| `main.go` | Desktop app entry point (Wails) |
| `app/` | Service layer exposed to the frontend; extension points |
| `core/` | UI-independent logic: SSH, SFTP, tunnels, vault, importers, sync, plugins… |
| `cmd/shellvane-cli/` | Command-line companion |
| `frontend/` | Angular UI; translations in `frontend/src/i18n`, guide in `frontend/public/guide` |
| `gallery/` | Community snippets and color schemes |
| `examples/plugins/` | An example external plugin |
| `build/` | Packaging for Windows, macOS and Linux |
| `test/integration/` | OpenSSH test servers (Docker) |

### Requirements

- Go 1.26+
- Node.js 24 LTS
- Wails CLI: `go install github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0`
- Linux only: `libgtk-4-dev libwebkitgtk-6.0-dev` (Debian/Ubuntu names)

### Common tasks

```sh
wails3 dev                      # run with hot reload
wails3 build                    # production build into bin/
wails3 package                  # installers / packages for the current OS

go test ./core/... ./app/... ./cmd/...   # Go tests
cd frontend && npm test                  # frontend tests
cd frontend && npm run i18n:check
```

### Internationalization

English is the source language; Italian is maintained alongside it. No
user-facing string is hardcoded:

- Web UI: [Transloco](https://jsverse.gitbook.io/transloco) with ICU messages,
  files in `frontend/src/i18n/*.json`.
- Strings rendered by Go (menus, tray, CLI): `core/i18n`, files in
  `core/i18n/locales/*.json`.
- Errors from Go carry a stable code (`core/errs`) that the UI translates
  under `errors.<code>`.

To add a language, add the JSON file in both places and register it in
`frontend/src/app/core/i18n/languages.ts`. CI fails if keys differ from English.
