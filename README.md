<div align="center">

<img src="asset/Bar.png" alt="ClashTerminalX — clashtx" width="960" />

# ClashTerminalX

<p>A terminal-first Mihomo manager · CLI: <code>clashtx</code></p>

<p>
  <img src="https://img.shields.io/badge/Linux-Debian%20%2F%20Ubuntu-334155?logo=linux&amp;logoColor=white" alt="Linux Debian / Ubuntu" />
  <img src="https://img.shields.io/badge/arch-AMD64%20%7C%20ARM64-2563EB" alt="Architecture AMD64 | ARM64" />
  <img src="https://img.shields.io/badge/license-GPL--3.0-F59E0B" alt="License GPL-3.0" />
</p>

**English** | [简体中文](README-CN.md)

</div>

## Features

ClashTerminalX manages Mihomo on Linux through a terminal interface, a Web interface, and a CLI.

- Full-screen terminal controls for Mihomo, with mouse and keyboard navigation, editable forms, and scrollable tables.
- YAML subscriptions, proxy groups, node selection, concurrent latency tests, and live traffic charts.
- System proxy, TUN, and optional systemd startup.
- Global DIRECT and Fake-IP exclusions from a text file, automatically reloaded after saving, with optional JavaScript transformations.
- Manual Mihomo updates with validation and rollback.
- AMD64 and ARM64 packages with the core and GeoData included; bounded background logs.

## Screenshots

![Web dashboard](asset/img-webui-go-dashboard.png)

![Node management](asset/img-webui-go.png)

## Installation

Install the latest release with the matching architecture and verify its SHA256 checksum:

```bash
bash -c 'set -o pipefail; curl -fsSL https://raw.githubusercontent.com/XLYing23333/ClashTerminalX/main/scripts/install.sh | bash'
```

Supports Debian 12+ and Ubuntu 22.04+. Download the matching package and `SHA256SUMS` from [GitHub Releases](https://github.com/XLYing23333/ClashTerminalX/releases), verify the checksum, then install:

```bash
sha256sum --ignore-missing -c SHA256SUMS
sudo apt install ./clashtx_1.0.2_amd64.deb
# Use clashtx_1.0.2_arm64.deb on ARM64.
sudo clashtx
```

For a portable installation:

```bash
tar -xzf clashtx_1.0.2_linux_amd64.tar.gz
cd clashtx_1.0.2_linux_amd64
sudo ./clashtx
```

Bundled resources are resolved relative to the executable. To run a portable bundle alongside a deb installation, choose a separate `--home` and disable systemd integration with `sudo env CLASHTX_NO_SYSTEMD=1 /path/clashtx ...`.

## Getting started

```bash
sudo clashtx subscriptions add 'My subscription' 'https://provider.example/subscription'
sudo clashtx subscriptions activate 'My subscription'
sudo clashtx start
sudo clashtx nodes list
sudo clashtx nodes select 'Proxy group' 'Node name'
sudo clashtx status
```

Run `sudo clashtx` in a terminal to open the full-screen TUI. Click tabs and controls or use `1`–`4` to switch pages, `Tab` / `Shift+Tab` to move focus, and `Enter` to activate a control. Use the arrow keys or mouse wheel in tables, `Esc` to close a dialog, and `q` to quit. Closing the interface leaves the core running.

- Subscriptions: `a` adds, `e` edits the selected subscription URL, `Enter` on a row activates it, `u/U` refreshes selected/all, and `d` opens the delete confirmation.
- Nodes: `g` opens the group picker, `Enter` on a row selects the node, `t/a` tests selected/all, and `m/z` opens the routing mode/sort pickers.
- Proxy: `m` switches System/TUN, `e` edits settings, and `p/o` enables/disables the system proxy.
- Dashboard: `s/x/R` starts, stops, or restarts the core. `c` checks for a core update and `u` opens the update confirmation.

## Global DIRECT rules

The installer prepares `~/.clashtx/config/direct.txt` for the current user and prints its path. After installing the deb manually or extracting a portable bundle, run `clashtx direct init` (or `./clashtx direct init` in the bundle) to create the file and show its path. Existing entries are preserved. Enter one domain, IP address, or CIDR per line:

```text
# Match the domain and its subdomains.
example.com
# Individual addresses and networks.
203.0.113.10
2001:db8::1
192.0.2.0/24
```

Replace these documentation addresses with your own. Blank lines and `#` comments are supported; URLs, ports, and wildcards are rejected. Domains become `DOMAIN-SUFFIX` rules, individual addresses become host prefixes, and IP/CIDR rules include `no-resolve`. The file is limited to 1 MiB.

New installations start with an empty list. If the core was already running during an upgrade, run `sudo clashtx restart` once to start the new service process. While the core runs, edits and atomic file replacements are detected and applied after approximately two seconds. Removing an entry removes both its routing rule and any Fake-IP exclusion. Invalid edits or failed validation leave the running configuration intact. Errors appear in the application log.

```bash
sudo clashtx direct check
sudo clashtx direct reload
```

The list applies to every subscription. Rules are prepended and deduplicated. When Mihomo handles DNS in Fake-IP mode, listed domains and their subdomains receive real DNS answers. Existing filters and the policy for other domains still apply. IP and CIDR entries only add DIRECT routing rules. Routing rules apply in `rule` mode. The `global` and `direct` modes follow Mihomo's mode behavior.

For advanced transformations or process rules, create `config/global_script.js` using the [example](examples/global_script.js). Define `main(config)` and return an object or modify it in place. Scripts have a two-second limit and no file, system, or network APIs. Processing order is subscription, script, DIRECT list, then managed ports, controller credentials, logging, and TUN state.

## Mihomo updates

```bash
sudo clashtx core check-update
sudo clashtx core update
```

The TUI and Web dashboards also provide update controls. Official stable releases are checked against their SHA256 digest, version, and your runtime configuration. An active core restarts after installation and rolls back on failure; a stopped instance stays stopped. There are no scheduled automatic updates. Closing the TUI or stopping the Web service waits for an active update to finish.

Updated cores are isolated by instance under root-managed `/var/lib/clashtx/cores/`, separate from the deb's files, with at most one rollback copy. Instances using `CLASHTX_CORE_PATH` support update checks only; maintain custom binaries separately. Downloads try a direct connection first, then may retry through this instance's verified proxy.

## Web interface

```bash
sudo clashtx ui --password 'choose-a-new-password'
# Default address: http://127.0.0.1:7887
```

The initial default password is `7897`; change it on first use. The UI supports English/Chinese and dark/light themes. Sessions last 12 hours and expire on restart or password changes. Management APIs require authentication, and mutations require a CSRF token. Stop an existing Web instance before changing its password.

SSH forwarding is recommended for remote access:

```bash
ssh -L 7887:127.0.0.1:7887 user@server
```

For public listening, use `ui --host 0.0.0.0` with access controls and HTTPS. Authenticated API documentation is available at `/api/docs` and `/openapi.json`.

## Networking and startup

```bash
sudo clashtx mode system
source ~/.clashtx/config/proxy.env
sudo clashtx mode tun
```

System and TUN are mutually exclusive. Shell proxy variables require `source` in the current shell. TUN requires root, `/dev/net/tun`, and network administration capabilities. GNOME proxy settings target the invoking user's desktop session.

```bash
sudo clashtx autostart enable
sudo clashtx autostart enable --web
sudo clashtx autostart status
sudo clashtx autostart disable
```

Installation does not start or enable services. Instances are named `clashtx-core@UID.service` and `clashtx-web@UID.service`; they run as root with that user's data directory.

## Data and troubleshooting

When invoked through sudo, data belongs to the original user and defaults to their `~/.clashtx`. Direct root invocations use `/root/.clashtx`.

```text
~/.clashtx/
  config/              Settings, GeoData, authentication, generated mihomo.yaml
    subscriptions/     Original subscriptions
    direct.txt         Global DIRECT list
    global_script.js   Optional configuration script
    proxy.env          Shell proxy variables
  data/                Application data
  cache/               Process records, locks, and logs
    logs/              mihomo.log and rotated backups
```

Use `--home /absolute/path` for a separate instance. Supported environment overrides include `CLASHTX_HOME`, `CLASHTX_CONFIG_DIR`, `CLASHTX_DATA_DIR`, `CLASHTX_CACHE_DIR`, and `CLASHTX_CORE_PATH`; sudo may filter environment variables.

```bash
sudo clashtx doctor
sudo clashtx logs clean
journalctl -u clashtx-core@$(id -u).service
```

Application logs are limited to four files of 20 MiB each. Failed validation or reload preserves the previous usable configuration. Process identity checks prevent controlling unrelated applications; investigate identity errors before removing runtime records. Package removal and purge preserve user data and manually downloaded cores.

Import an older installation into an empty, stopped instance with `sudo clashtx migrate --from /path/.runtime`. Source data remains intact, and old Python scripts are backed up without execution. See the [legacy reference](docs/PYTHON-LEGACY.md).

## Building and contributing

Building requires Go 1.27.2, Bash, curl, gzip, tar, and Debian packaging tools. Released packages do not require Go or Node.js at runtime.

```bash
export GOFLAGS=-mod=readonly
# vendor/ contains runtime resources, not Go dependencies.
go test ./internal/... ./cmd/...
go test -race ./internal/... ./cmd/...
go vet ./internal/... ./cmd/...
bash scripts/go/build-deb.sh amd64
bash scripts/go/build-portable.sh amd64
# Replace amd64 with arm64 to cross-compile.
```

The application version comes from `internal/app/VERSION`. Bundled core versions and checksums are recorded in `packaging/`. Test evidence belongs in `build/evidence/`. See [releasing](docs/RELEASING.md) for packaging details. Issues and pull requests are welcome.

## License

[GNU GPL v3](LICENSE). Bundled components retain their own licenses.
