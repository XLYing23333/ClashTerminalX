<p align="center">
  <img src="asset/Bar.png" alt="ClashTerminalX banner — terminal-first Mihomo manager for Linux" width="880" />
</p>

<h1 align="center">ClashTerminalX</h1>

<p align="center">
  <strong>Terminal-first, user-mode Mihomo manager for Linux (TUI · Web UI · CLI)</strong>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&amp;logoColor=white" alt="Go 1.27" />
  <img src="https://img.shields.io/badge/Linux-Debian%20%2F%20Ubuntu-334155?logo=linux&amp;logoColor=white" alt="Linux Debian and Ubuntu" />
  <img src="https://img.shields.io/badge/Arch-AMD64%20%7C%20ARM64-2563EB" alt="AMD64 and ARM64" />
  <img src="https://img.shields.io/github/v/release/XLYing23333/ClashTerminalX?color=16A34A" alt="Latest Release" />
  <img src="https://img.shields.io/badge/License-GPL--3.0-F59E0B" alt="GPL-3.0 License" />
</p>

<p align="center">
  <strong>English</strong> · <a href="README-CN.md">简体中文</a> · <a href="https://github.com/XLYing23333/ClashTerminalX/releases">Releases</a> · <a href="docs/RELEASING.md">Releasing</a>
</p>

---

**ClashTerminalX** (`clashtx`) is a standalone Go manager for [Mihomo](https://github.com/MetaCubeX/mihomo) on Linux, built for both personal workstations and shared compute / GPU servers accessed over Remote SSH. It ships with a bundled Mihomo core and GeoData (`geoip.metadb`, `geosite.dat`), requiring no external language runtime.

In its default **Portable User Mode**, `clashtx` runs entirely as an unprivileged user without `sudo` or global installation, automatically selects free loopback ports to avoid multi-user conflicts, syncs `direct.txt` rules into `NO_PROXY` and Fake-IP filters, and provides a full-screen bilingual (`EN / 中文`) Atom One Dark TUI alongside a Web UI and CLI. Privileged **TUN mode** and system-wide `systemd` autostart remain available when explicitly invoked with `sudo`.

## Latest Release

The latest release is **[v2.0.0](https://github.com/XLYing23333/ClashTerminalX/releases/tag/v2.0.0)**, providing AMD64 and ARM64 **Portable Tarballs** (recommended for shared servers and non-root usage), **Debian/Ubuntu `.deb` packages**, source archives, and `SHA256SUMS`.

### Download with `wget` (v2.0.0)

**Portable package (Recommended · No `sudo` / No global install):**

```bash
# Linux AMD64
wget -O clashtx_2.0.0_linux_amd64.tar.gz \
  https://github.com/XLYing23333/ClashTerminalX/releases/download/v2.0.0/clashtx_2.0.0_linux_amd64.tar.gz

# Linux ARM64
wget -O clashtx_2.0.0_linux_arm64.tar.gz \
  https://github.com/XLYing23333/ClashTerminalX/releases/download/v2.0.0/clashtx_2.0.0_linux_arm64.tar.gz

# Checksums (optional verification)
wget -O SHA256SUMS \
  https://github.com/XLYing23333/ClashTerminalX/releases/download/v2.0.0/SHA256SUMS
sha256sum --ignore-missing -c SHA256SUMS
```

**Debian / Ubuntu `.deb` package (Optional global install):**

```bash
# Linux AMD64
wget -O clashtx_2.0.0_amd64.deb \
  https://github.com/XLYing23333/ClashTerminalX/releases/download/v2.0.0/clashtx_2.0.0_amd64.deb

# Linux ARM64
wget -O clashtx_2.0.0_arm64.deb \
  https://github.com/XLYing23333/ClashTerminalX/releases/download/v2.0.0/clashtx_2.0.0_arm64.deb
```

## Quick Start

### Requirements

- Linux (`amd64` or `arm64`), tested on Debian 12+ and Ubuntu 22.04+
- No `sudo` or Python/Node.js runtime required for Portable User Mode (`system` proxy)
- `sudo` and `/dev/net/tun` required only when explicitly enabling `mode tun` or system-wide `autostart`

### Portable User Mode (Recommended)

```bash
# 1. Extract into a private user directory
tar -xzf clashtx_2.0.0_linux_amd64.tar.gz
cd clashtx_2.0.0_linux_amd64

# 2. Add and activate a subscription
./clashtx subscriptions add 'MySub' 'https://provider.example/subscription'
./clashtx subscriptions activate 'MySub'

# 3. Optional: apply LAN + CN direct rules and AI forced-proxy rules
./clashtx direct preset cn
./clashtx proxy preset ai

# 4. Start the user-mode daemon (no sudo; auto-avoids occupied ports)
./clashtx start

# 5. Load shell proxy variables and persist into ~/.zshrc or ~/.bashrc
source ~/.clashtx/config/proxy.env
./clashtx shell-init >> ~/.zshrc   # Zsh users
# ./clashtx shell-init >> ~/.bashrc # Bash users

# 6. Probe AI / Codex / GitHub connectivity through the proxy
./clashtx check-ai

# 7. Open the full-screen bilingual TUI
./clashtx
```

> [!IMPORTANT]
> **Persist proxy env in `~/.bashrc` / `~/.zshrc` (and `~/.zshenv` for Remote SSH & Codex Desktop):**
> Because Portable User Mode uses a non-root `system` proxy rather than kernel `TUN`, terminals and AI tools (`codex`, `claude`, `curl`, `git`, etc.) only route through `clashtx` when `~/.clashtx/config/proxy.env` is loaded:
> - **Interactive shells**: append `./clashtx shell-init >> ~/.zshrc` (Zsh) or `./clashtx shell-init >> ~/.bashrc` (Bash), then open a new shell or `source` it. You can toggle per-terminal with `clashtx-on` / `clashtx-off`.
> - **Remote SSH / Codex Desktop (`codex app-server`)**: Remote SSH tools often launch background services in a **non-interactive** shell, which does not read `~/.zshrc` (or exits early in default `~/.bashrc`). For Zsh, also add the snippet below to `~/.zshenv` (for Bash, put it near the top of `~/.bashrc` before the non-interactive `case $-` return, or in `~/.profile`), and restart any already-running remote `app-server`:
>   ```bash
>   if [ -f "$HOME/.clashtx/config/proxy.env" ]; then
>     . "$HOME/.clashtx/config/proxy.env"
>     # Recommended on mainland China servers to avoid local DNS poisoning via socks5://
>     unset ALL_PROXY all_proxy
>   fi
>   ```

### Debian / Ubuntu `.deb` Installation (Optional)

```bash
sudo apt install ./clashtx_2.0.0_amd64.deb
# Or one-line installer for the latest .deb release:
bash -c 'set -o pipefail; curl -fsSL https://raw.githubusercontent.com/XLYing23333/ClashTerminalX/main/scripts/install.sh | bash'
```

After installing `.deb`, daily `system` mode still runs without `sudo` (`clashtx start`, `clashtx`). Use `sudo clashtx mode tun` or `sudo clashtx autostart enable` only when privileged TUN or system `systemd` units are needed.

### Quick Start for Agents

```text
Set up ClashTerminalX v2.0.0 in user-mode portable format without sudo:
1. Download clashtx_2.0.0_linux_amd64.tar.gz from https://github.com/XLYing23333/ClashTerminalX/releases/tag/v2.0.0 using wget and extract it into ~/software/clashtx.
2. Add the user's subscription with: ./clashtx subscriptions add "<NAME>" "<SUBSCRIPTION_URL>" and activate it with ./clashtx subscriptions activate "<NAME>".
3. Apply server-safe direct and AI proxy rules if appropriate: ./clashtx direct preset cn && ./clashtx proxy preset ai.
4. Start the daemon with ./clashtx start (never use sudo or mode tun unless explicitly requested).
5. Persist shell integration into ~/.bashrc or ~/.zshrc (and ~/.zshenv for Zsh Remote SSH / Codex Desktop non-interactive shells, unsetting ALL_PROXY/all_proxy if local DNS is polluted).
6. Verify ./clashtx status reports "active": true, ~/.clashtx/config/proxy.env exists, and ./clashtx check-ai succeeds.
7. Only files under ~/software/clashtx, ~/.clashtx, and the user's shell rc files are created or modified.
```

## Project Preview

### Project Structure

```text
ClashTerminalX/
├── cmd/clashtx/              # CLI entry point and subcommands
├── internal/
│   ├── app/                  # Core lifecycle, config, store, direct/proxy rules, nodes, core updates, AI probes
│   ├── tui/                  # Atom One Dark bilingual TUI (bubbletea/v2 + lipgloss/v2)
│   └── webui/                # Authenticated Web dashboard with CSRF protection and OpenAPI spec
├── examples/                 # Example direct.txt and global_script.js templates
├── packaging/                # Locked Mihomo checksums, systemd templates, deb maintainer scripts
├── scripts/
│   ├── install.sh            # Latest .deb release installer
│   └── go/                   # Portable, .deb, release export, and verification build scripts
├── vendor/geodata/           # Bundled geoip.metadb and geosite.dat
├── docs/                     # Release guide and legacy Python migration notes
└── asset/                    # Banners and Web UI screenshots
```

### Screenshots

![Web Dashboard](asset/img-webui-go-dashboard.png)

![Web Nodes Management](asset/img-webui-go.png)

## Features

### User-Mode Portable Runtime & Optional TUN

- **Zero-`sudo` daily operation**: `start`, `stop`, `restart`, `subscriptions`, `nodes`, `direct`, `proxy`, `core update`, TUI, and Web UI all run under the current user UID and store private `0700` data in `~/.clashtx/` (or `--home /path`).
- **Multi-user port isolation**: On first initialization, `clashtx` probes `127.0.0.1:7897` and `127.0.0.1:19090` and automatically increments to the next free loopback port if already occupied by another user on the same server.
- **Shell integration**: `./clashtx shell-init` prints a Bash/Zsh snippet that prepends the portable directory to `PATH`, defines `clashtx-on` and `clashtx-off`, and loads `~/.clashtx/config/proxy.env`.
- **Optional TUN & systemd**: TUN mode (`sudo clashtx mode tun`) and system-wide `systemd` units (`sudo clashtx autostart enable [--web]`) remain supported when run with `sudo`.

### Atom One Dark Bilingual TUI (`EN / 中文`)

- Built with `bubbletea/v2` and `lipgloss/v2` using opaque true-color rendering (`#282c34` screen background, `#21252b` rounded cards) that prevents background bleed on transparent terminals.
- **5 interactive tabs** (`1`–`5` or mouse click): `Dashboard`, `Proxy`, `Subscriptions`, `Nodes`, and `Rules`.
- **One-click language switching**: Click the **`en/文`** button on Dashboard or press **`L`** from any tab to switch between English and Simplified Chinese (persisted in `config.json`).
- **Rich controls**: Live header clock, real-time `▲ UP` / `▼ DOWN` sparkline traffic chart, 3-row solid color-coded action buttons, color-coded latency cells (`<=150ms` green, `<=400ms` yellow, `>400ms`/timeout red), and full keyboard + mouse click/wheel support.

### Rule-Mode Routing (`direct.txt` & `proxy.txt`) & Node Hygiene

- **`~/.clashtx/config/direct.txt`** is applied ahead of subscription rules in `rule` mode, excluded from Fake-IP DNS, hot-reloaded within ~2 seconds on edit, and automatically synced into `proxy.env` `NO_PROXY`:
  ```text
  example.com         # DOMAIN-SUFFIX,example.com,DIRECT
  =exact.example.com  # DOMAIN,exact.example.com,DIRECT
  ~tsinghua           # DOMAIN-KEYWORD,tsinghua,DIRECT
  10.0.0.0/8          # IP-CIDR,10.0.0.0/8,DIRECT,no-resolve
  @geoip:private      # GEOIP,private,DIRECT,no-resolve
  @geosite:cn         # GEOSITE,cn,DIRECT (uses bundled geosite.dat)
  @geoip:cn           # GEOIP,cn,DIRECT,no-resolve (uses bundled geoip.metadb)
  ```
- **`~/.clashtx/config/proxy.txt`** routes listed domains/IPs/CIDRs through the active primary proxy group ahead of subscription rules (`./clashtx proxy preset ai` covers OpenAI, ChatGPT/Codex, Anthropic, Gemini, GitHub, and HuggingFace).
- **Automatic info-node filtering**: Informational pseudo-nodes (e.g., quota/expiry notices) are automatically stripped from `url-test`, `fallback`, and `load-balance` groups when generating `mihomo.yaml`.
- **Custom JavaScript hook**: Optional `~/.clashtx/config/global_script.js` defining `main(config)` runs in a sandboxed `goja` VM with a 2-second timeout (see [examples/global_script.js](examples/global_script.js)).

### AI Diagnostics, Web UI & Core Updates

- **AI connectivity probe**: `./clashtx check-ai` (or Dashboard `Check AI` / `i`) concurrently tests `api.openai.com`, `chatgpt.com/backend-api/codex/responses`, `api.anthropic.com`, and `api.github.com` through the active proxy.
- **Web UI**: Start with `./clashtx ui --password '<new-password>'` (default `http://127.0.0.1:7887`, initial password `7897`; forward remotely with `ssh -L 7887:127.0.0.1:7887 user@server`).
- **Safe Mihomo core updates**: `./clashtx core check-update` and `./clashtx core update` verify official SHA256 digests and keep a rollback copy (`~/.clashtx/data/cores/` in user mode; `/var/lib/clashtx/cores/` when run as root).

### CLI Reference

| Command | Description |
| :--- | :--- |
| `clashtx` | Launch the full-screen bilingual TUI |
| `clashtx start \| stop \| restart \| status` | Manage the Mihomo daemon lifecycle |
| `clashtx mode system \| tun` | Switch between user-space proxy and root TUN mode |
| `clashtx subscriptions list \| add \| activate \| refresh \| refresh-all \| delete` | Manage YAML subscriptions |
| `clashtx nodes list \| select GROUP NODE \| test NODE \| test-all` | Inspect, switch, and benchmark nodes |
| `clashtx direct init \| check \| reload \| add \| remove \| preset lan\|cn` | Manage `direct.txt` and `NO_PROXY` sync |
| `clashtx proxy init \| check \| reload \| add \| remove \| preset ai` | Manage `proxy.txt` forced-proxy rules |
| `clashtx check-ai` | Probe OpenAI, Codex, Anthropic, and GitHub via proxy |
| `clashtx shell-init` / `clashtx source` | Print Bash/Zsh proxy integration commands |
| `clashtx ui [--host H] [--port P] [--password PW]` | Launch the authenticated Web UI |
| `clashtx core check-update \| update` | Check or update the Mihomo core with SHA256 verification |
| `clashtx doctor \| logs clean \| version` | Diagnostics and bounded log maintenance |
| `clashtx migrate --from /path/to/.runtime` | Import legacy Python runtime data (see [docs/PYTHON-LEGACY.md](docs/PYTHON-LEGACY.md)) |

## Development and Deployment

Building from source requires Go 1.27, Bash, `curl`, `gzip`, `tar`, and `dpkg-deb` (for `.deb` packaging). Note that `vendor/` holds bundled runtime geodata rather than Go modules, so set `GOFLAGS=-mod=readonly`.

```bash
export GOFLAGS=-mod=readonly
go test -race ./internal/... ./cmd/...
go vet ./internal/... ./cmd/...

# Build portable tarballs (amd64 / arm64)
bash scripts/go/build-portable.sh amd64
bash scripts/go/build-portable.sh arm64

# Build Debian packages (amd64 / arm64)
bash scripts/go/build-deb.sh amd64
bash scripts/go/build-deb.sh arm64
```

See [docs/RELEASING.md](docs/RELEASING.md) for the full release export and checksum verification workflow.

### Data Layout

```text
~/.clashtx/
├── config/
│   ├── config.json          # Settings, selected nodes, language preference
│   ├── subscriptions/       # Stored subscription YAML files
│   ├── direct.txt           # Global DIRECT rules (also synced to NO_PROXY & Fake-IP)
│   ├── proxy.txt            # Forced PROXY rules for rule mode
│   ├── global_script.js     # Optional Goja JS transform
│   ├── mihomo.yaml          # Generated runtime config
│   └── proxy.env            # Shell proxy environment variables
├── data/
│   └── cores/               # User-mode updated Mihomo binaries (with rollback copy)
└── cache/
    ├── mihomo.pid           # Verified process identity record
    └── logs/                # Bounded Mihomo logs (up to 4 x 20 MiB)
```

## Acknowledgements

- [Mihomo (MetaCubeX)](https://github.com/MetaCubeX/mihomo) — Proxy core
- [Bubble Tea](https://github.com/charmbracelet/bubbletea) — Terminal application framework
- [Lip Gloss](https://github.com/charmbracelet/lipgloss) — Terminal styling and layout
- [Bubbles](https://github.com/charmbracelet/bubbles) — TUI components
- [goja](https://github.com/dop251/goja) — Embedded JavaScript runtime for `global_script.js`

## License

Licensed under the [GNU General Public License v3.0](LICENSE). Bundled core and dependencies follow their respective licenses.
