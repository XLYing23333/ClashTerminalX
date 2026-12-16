<p align="center">
  <img src="asset/Bar.png" alt="ClashTerminalX 横幅 — Linux 终端优先的 Mihomo 管理工具" width="880" />
</p>

<h1 align="center">ClashTerminalX</h1>

<p align="center">
  <strong>Linux 终端优先的用户态 Mihomo 管理工具（TUI · Web 界面 · CLI）</strong>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&amp;logoColor=white" alt="Go 1.27" />
  <img src="https://img.shields.io/badge/Linux-Debian%20%2F%20Ubuntu-334155?logo=linux&amp;logoColor=white" alt="Linux Debian 与 Ubuntu" />
  <img src="https://img.shields.io/badge/Arch-AMD64%20%7C%20ARM64-2563EB" alt="AMD64 与 ARM64" />
  <img src="https://img.shields.io/github/v/release/XLYing23333/ClashTerminalX?color=16A34A" alt="最新正式版" />
  <img src="https://img.shields.io/badge/License-GPL--3.0-F59E0B" alt="GPL-3.0 许可证" />
</p>

<p align="center">
  <a href="README.md">English</a> · <strong>简体中文</strong> · <a href="https://github.com/XLYing23333/ClashTerminalX/releases">Releases</a> · <a href="docs/RELEASING.md">发布说明</a>
</p>

---

**ClashTerminalX**（简称 `clashtx`）是一款基于 Go 编写的 Linux [Mihomo](https://github.com/MetaCubeX/mihomo) 独立管理工具，专为个人工作站与 Remote SSH 下的多用户算力 / GPU 服务器设计。安装包内置 Mihomo 核心与 GeoData（`geoip.metadb`、`geosite.dat`），无需任何 Python 或 Node.js 运行时。

在默认的 **Portable 用户态模式**下，`clashtx` 全程以普通用户运行、无需 `sudo` 与全局安装，首次启动自动避让同机已占用的本地端口，支持将 `direct.txt` 自动同步到 `NO_PROXY` 与 Fake-IP 排除列表，并提供全屏中英双语（`en/文`）Atom One Dark 终端界面、Web 仪表盘与完整 CLI。需要全局接管路由或系统级开机自启时，仍可通过 `sudo` 按需启用 **TUN 模式**与 `systemd` 服务。

## 最新版本

当前最新正式版为 **[v2.0.0](https://github.com/XLYing23333/ClashTerminalX/releases/tag/v2.0.0)**，同时提供 AMD64 / ARM64 的 **Portable 便携包**（共享服务器与免 `sudo` 推荐）、**Debian / Ubuntu `.deb` 安装包**、源码归档与 `SHA256SUMS`。

### 使用 `wget` 下载（v2.0.0）

**Portable 便携包（推荐 · 免 `sudo`、免全局安装）：**

```bash
# Linux AMD64
wget -O clashtx_2.0.0_linux_amd64.tar.gz \
  https://github.com/XLYing23333/ClashTerminalX/releases/download/v2.0.0/clashtx_2.0.0_linux_amd64.tar.gz

# Linux ARM64
wget -O clashtx_2.0.0_linux_arm64.tar.gz \
  https://github.com/XLYing23333/ClashTerminalX/releases/download/v2.0.0/clashtx_2.0.0_linux_arm64.tar.gz

# 下载校验文件（可选核对 SHA256）
wget -O SHA256SUMS \
  https://github.com/XLYing23333/ClashTerminalX/releases/download/v2.0.0/SHA256SUMS
sha256sum --ignore-missing -c SHA256SUMS
```

**Debian / Ubuntu `.deb` 安装包（可选全局安装）：**

```bash
# Linux AMD64
wget -O clashtx_2.0.0_amd64.deb \
  https://github.com/XLYing23333/ClashTerminalX/releases/download/v2.0.0/clashtx_2.0.0_amd64.deb

# Linux ARM64
wget -O clashtx_2.0.0_arm64.deb \
  https://github.com/XLYing23333/ClashTerminalX/releases/download/v2.0.0/clashtx_2.0.0_arm64.deb
```

## 快速开始

### 环境要求

- Linux（`amd64` 或 `arm64`），支持 Debian 12+、Ubuntu 22.04+
- Portable 用户态代理模式（`system`）**无需 `sudo`**，无需任何额外语言运行时
- 仅当显式启用 `mode tun` 或系统级 `autostart` 时需要 `sudo` 与 `/dev/net/tun`

### Portable 用户态模式（推荐）

```bash
# 1. 解压到当前用户私有目录
tar -xzf clashtx_2.0.0_linux_amd64.tar.gz
cd clashtx_2.0.0_linux_amd64

# 2. 添加并启用订阅
./clashtx subscriptions add '我的订阅' 'https://provider.example/subscription'
./clashtx subscriptions activate '我的订阅'

# 3. 可选：一键导入内网+国内直连预设 & AI 工具强制代理预设
./clashtx direct preset cn
./clashtx proxy preset ai

# 4. 免 sudo 启动用户态守护进程（自动避让被占用的本地端口）
./clashtx start

# 5. 在当前终端加载代理变量，并永久写入 ~/.zshrc 或 ~/.bashrc
source ~/.clashtx/config/proxy.env
./clashtx shell-init >> ~/.zshrc   # Zsh 用户
# ./clashtx shell-init >> ~/.bashrc # Bash 用户

# 6. 一键诊断 OpenAI / Codex / Anthropic / GitHub 代理连通性
./clashtx check-ai

# 7. 打开全屏中英双语 TUI
./clashtx
```

> [!IMPORTANT]
> **务必将代理环境变量写入 `~/.bashrc` / `~/.zshrc`（Remote SSH 与 Codex Desktop 建议同时写入 `~/.zshenv`）：**
> Portable 用户态模式使用免 `sudo` 的 `system` 代理而非内核 `TUN`，终端与 AI 工具（`codex`、`claude`、`curl`、`git` 等）必须加载 `~/.clashtx/config/proxy.env` 才会走代理：
> - **日常交互终端**：执行 `./clashtx shell-init >> ~/.zshrc`（Zsh）或 `./clashtx shell-init >> ~/.bashrc`（Bash），新开终端自动生效，并可使用 `clashtx-on` / `clashtx-off` 随时开关。
> - **Remote SSH / Codex Desktop（`codex app-server`）**：Remote SSH 拉起远端后台服务时通常使用**非交互 shell**，不会读取 `~/.zshrc`（默认 `~/.bashrc` 也会在开头的非交互判断处提前返回）。Zsh 用户建议同时将下方片段加入 `~/.zshenv`（Bash 用户加在 `~/.bashrc` 最顶部或 `~/.profile`），如已有旧的远端 `app-server` 进程请重启/重连使其加载新环境：
>   ```bash
>   if [ -f "$HOME/.clashtx/config/proxy.env" ]; then
>     . "$HOME/.clashtx/config/proxy.env"
>     # 中国大陆服务器建议取消 socks5:// 的 ALL_PROXY，仅走 HTTP/HTTPS 代理的远端 DNS，避免本地 DNS 污染导致 Codex 超时
>     unset ALL_PROXY all_proxy
>   fi
>   ```

### Debian / Ubuntu `.deb` 安装（可选）

```bash
sudo apt install ./clashtx_2.0.0_amd64.deb
# 或使用一键脚本安装最新 .deb 发布版：
bash -c 'set -o pipefail; curl -fsSL https://raw.githubusercontent.com/XLYing23333/ClashTerminalX/main/scripts/install.sh | bash'
```

安装 `.deb` 后，日常 `system` 模式依然可以免 `sudo` 直接运行（`clashtx start`、`clashtx`）；仅在需要 TUN 虚拟网卡或系统级开机自启时使用 `sudo clashtx mode tun` / `sudo clashtx autostart enable`。

### Agent 快速开始

```text
以非 root Portable 用户态部署 ClashTerminalX v2.0.0：
1. 使用 wget 从 https://github.com/XLYing23333/ClashTerminalX/releases/tag/v2.0.0 下载 clashtx_2.0.0_linux_amd64.tar.gz，解压到 ~/software/clashtx。
2. 执行 ./clashtx subscriptions add "<NAME>" "<SUBSCRIPTION_URL>" 与 ./clashtx subscriptions activate "<NAME>" 导入并启用用户提供的订阅。
3. 按需应用服务器直连与 AI 强制代理预设：./clashtx direct preset cn && ./clashtx proxy preset ai。
4. 直接执行 ./clashtx start 启动用户态守护进程（除非用户明确要求，否则不使用 sudo 或 mode tun）。
5. 将代理配置写入 ~/.bashrc 或 ~/.zshrc（若使用 Zsh + Remote SSH / Codex Desktop，同时写入 ~/.zshenv 并在国内服务器环境下 unset ALL_PROXY all_proxy）。
6. 核实 ./clashtx status 返回 "active": true、~/.clashtx/config/proxy.env 已生成，且 ./clashtx check-ai 检查通过。
7. 以上操作仅创建或修改 ~/software/clashtx、~/.clashtx 及当前用户的 shell 配置文件。
```

## 项目预览

### 文件结构

```text
ClashTerminalX/
├── cmd/clashtx/              # CLI 入口与全部子命令
├── internal/
│   ├── app/                  # 核心生命周期、配置、存储、direct/proxy 规则、节点测速、内核更新与 AI 诊断
│   ├── tui/                  # Atom One Dark 中英双语 TUI（bubbletea/v2 + lipgloss/v2）
│   └── webui/                # 带登录认证、CSRF 保护与 OpenAPI 的 Web 仪表盘
├── examples/                 # direct.txt 与 global_script.js 配置示例
├── packaging/                # 锁定的 Mihomo 校验值、systemd 模板与 deb 打包脚本
├── scripts/
│   ├── install.sh            # 最新 .deb 发布版一键安装脚本
│   └── go/                   # 便携包、.deb、发布导出与自动化校验脚本
├── vendor/geodata/           # 内置 geoip.metadb 与 geosite.dat
├── docs/                     # 发布流程说明与旧版 Python 迁移指南
└── asset/                    # 品牌横幅与 Web 界面截图
```

### 界面预览

![Web 仪表盘](asset/img-webui-go-dashboard.png)

![Web 节点管理](asset/img-webui-go.png)

## 项目功能

### 用户态 Portable 运行与按需 TUN

- **日常零 `sudo`**：`start`、`stop`、`restart`、`subscriptions`、`nodes`、`direct`、`proxy`、`core update`、TUI 与 Web 界面全部以当前普通用户身份运行，私有数据（权限 `0700`）隔离保存在 `~/.clashtx/`（可通过 `--home` 指定独立目录）。
- **多用户端口防冲突**：首次初始化自动探测 `127.0.0.1:7897` 与 `127.0.0.1:19090`，若被同机其他用户占用则自动顺延分配空闲端口，不互相抢占。
- **Shell 一键集成**：`./clashtx shell-init` 输出适配 Bash / Zsh 的配置片段，自动加入 `PATH`、提供 `clashtx-on` / `clashtx-off` 开关并加载 `~/.clashtx/config/proxy.env`。
- **保留特权 TUN 与 systemd**：按需使用 `sudo clashtx mode tun` 开启全局 TUN，或通过 `sudo clashtx autostart enable [--web]` 配置系统级开机自启。

### Atom One Dark 中英双语 TUI（`en/文`）

- 基于 `bubbletea/v2` 与 `lipgloss/v2` 构建，全屏真彩色不透明填充（`#282c34` 主背景、`#21252b` 圆角卡片），透明终端下不漏底色。
- **5 个交互标签页**（数字键 `1`–`5` 或鼠标点击）：`仪表盘 (Dashboard)`、`代理 (Proxy)`、`订阅 (Subscriptions)`、`节点 (Nodes)`、`规则 (Rules)`。
- **一键中英文切换**：点击仪表盘上的 **`en/文`** 实心按钮，或在任意页面按快捷键 **`L`** 即时切换简体中文 / English，并持久化保存到 `config.json`。
- **完整视觉与鼠标交互**：顶栏实时时钟、圆角 `▲ 上传 / ▼ 下载` 实时流量波形图、三行实心彩色操作按钮、延迟颜色分级（`<=150ms` 绿、`<=400ms` 黄、`>400ms`/超时红）及鼠标点击与滚轮支持。

### 规则模式直连 / 强制代理（`direct.txt` & `proxy.txt`）与伪节点过滤

- **`~/.clashtx/config/direct.txt`**：在 `rule` 模式下优先于订阅规则生效，自动加入 Fake-IP 排除，编辑保存约 2 秒内热重载，并将域名/IP/CIDR 自动同步到 `proxy.env` 的 `NO_PROXY`：
  ```text
  example.com         # DOMAIN-SUFFIX,example.com,DIRECT
  =exact.example.com  # DOMAIN,exact.example.com,DIRECT
  ~tsinghua           # DOMAIN-KEYWORD,tsinghua,DIRECT
  10.0.0.0/8          # IP-CIDR,10.0.0.0/8,DIRECT,no-resolve
  @geoip:private      # GEOIP,private,DIRECT,no-resolve
  @geosite:cn         # GEOSITE,cn,DIRECT（复用内置 geosite.dat）
  @geoip:cn           # GEOIP,cn,DIRECT,no-resolve（复用内置 geoip.metadb）
  ```
- **`~/.clashtx/config/proxy.txt`**：对称的强制代理清单，在 `rule` 模式下置于 `direct.txt` 之后、订阅规则之前，强制路由到主代理组；内置 `./clashtx proxy preset ai` 覆盖 OpenAI、ChatGPT/Codex、Anthropic、Gemini、GitHub 与 HuggingFace。
- **机场信息伪节点自动过滤**：生成 `mihomo.yaml` 时自动从 `url-test`、`fallback`、`load-balance` 组剔除流量/到期提示等伪节点，避免自动故障转移选空。
- **自定义配置脚本**：支持在 `~/.clashtx/config/global_script.js` 中定义 `main(config)`（通过 `goja` 沙箱执行，2 秒超时，参见 [examples/global_script.js](examples/global_script.js)）。

### AI 连通性诊断、Web 界面与内核热更新

- **AI 连通性一键检测**：`./clashtx check-ai`（或在仪表盘点击 `AI 诊断` / 按 `i`）并发探测 `api.openai.com`、`chatgpt.com/backend-api/codex/responses`、`api.anthropic.com` 与 `api.github.com`。
- **Web 仪表盘**：运行 `./clashtx ui --password '<新密码>'` 启动（默认 `http://127.0.0.1:7887`，初始密码 `7897`；远端推荐 `ssh -L 7887:127.0.0.1:7887 user@server` 访问）。
- **Mihomo 内核校验更新**：`./clashtx core check-update` 与 `./clashtx core update` 从官方稳定版下载并校验 SHA256，保留回滚副本（用户态存于 `~/.clashtx/data/cores/`，root 存于 `/var/lib/clashtx/cores/`）。

### 常用 CLI 命令

| 命令 | 说明 |
| :--- | :--- |
| `clashtx` | 启动全屏中英双语 TUI |
| `clashtx start \| stop \| restart \| status` | 启停与查看 Mihomo 守护进程状态 |
| `clashtx mode system \| tun` | 切换用户态系统代理与 root TUN 模式 |
| `clashtx subscriptions list \| add \| activate \| refresh \| refresh-all \| delete` | 管理 YAML 订阅 |
| `clashtx nodes list \| select GROUP NODE \| test NODE \| test-all` | 查看代理组、切换节点与并发测速 |
| `clashtx direct init \| check \| reload \| add \| remove \| preset lan\|cn` | 管理 `direct.txt` 与 `NO_PROXY` 同步 |
| `clashtx proxy init \| check \| reload \| add \| remove \| preset ai` | 管理 `proxy.txt` 强制代理清单 |
| `clashtx check-ai` | 通过代理探测 OpenAI、Codex、Anthropic 与 GitHub |
| `clashtx shell-init` / `clashtx source` | 输出 Bash / Zsh 代理集成脚本 |
| `clashtx ui [--host H] [--port P] [--password PW]` | 启动带认证的 Web 管理界面 |
| `clashtx core check-update \| update` | 检查或更新 Mihomo 内核（SHA256 校验） |
| `clashtx doctor \| logs clean \| version` | 环境诊断、清理轮转日志与查看版本 |
| `clashtx migrate --from /路径/.runtime` | 迁移旧版 Python 运行目录（参见 [docs/PYTHON-LEGACY-CN.md](docs/PYTHON-LEGACY-CN.md)） |

## 开发与构建

从源码构建需要 Go 1.27、Bash、`curl`、`gzip`、`tar` 与 `dpkg-deb`（构建 `.deb` 时需要）。由于 `vendor/` 目录用于存放内置 GeoData 而非 Go 依赖，构建与测试时请设置 `GOFLAGS=-mod=readonly`。

```bash
export GOFLAGS=-mod=readonly
go test -race ./internal/... ./cmd/...
go vet ./internal/... ./cmd/...

# 构建 Portable 便携包（amd64 / arm64）
bash scripts/go/build-portable.sh amd64
bash scripts/go/build-portable.sh arm64

# 构建 Debian 安装包（amd64 / arm64）
bash scripts/go/build-deb.sh amd64
bash scripts/go/build-deb.sh arm64
```

完整发布与校验流程参见 [docs/RELEASING.md](docs/RELEASING.md)。

### 数据目录结构

```text
~/.clashtx/
├── config/
│   ├── config.json          # 运行配置、已选节点与界面语言
│   ├── subscriptions/       # 原始订阅 YAML 文件
│   ├── direct.txt           # 全局直连清单（同步 Fake-IP 排除与 NO_PROXY）
│   ├── proxy.txt            # 规则模式强制代理清单
│   ├── global_script.js     # 可选 JS 配置脚本
│   ├── mihomo.yaml          # 生成的 Mihomo 运行配置
│   └── proxy.env            # Shell 代理环境变量文件
├── data/
│   └── cores/               # 用户态更新的 Mihomo 内核（含回滚副本）
└── cache/
    ├── mihomo.pid           # 进程身份校验记录
    └── logs/                # 轮转日志（最多 4 × 20 MiB）
```

## 致谢

- [Mihomo (MetaCubeX)](https://github.com/MetaCubeX/mihomo) — 代理核心
- [Bubble Tea](https://github.com/charmbracelet/bubbletea) — 终端应用框架
- [Lip Gloss](https://github.com/charmbracelet/lipgloss) — 终端样式与布局
- [Bubbles](https://github.com/charmbracelet/bubbles) — 终端交互组件
- [goja](https://github.com/dop251/goja) — 嵌入式 JavaScript 引擎（用于 `global_script.js`）

## 许可证

本项目采用 [GNU General Public License v3.0](LICENSE) 开源许可。内置核心及第三方依赖遵循各自许可证。
