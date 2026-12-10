<div align="center">

<img src="asset/Bar.png" alt="ClashTerminalX — clashtx" width="960" />

# ClashTerminalX

<p>终端优先的 Mihomo 管理工具 · 命令简称 <code>clashtx</code></p>

<p>
  <img src="https://img.shields.io/badge/Linux-Debian%20%2F%20Ubuntu-334155?logo=linux&amp;logoColor=white" alt="Linux Debian / Ubuntu" />
  <img src="https://img.shields.io/badge/arch-AMD64%20%7C%20ARM64-2563EB" alt="Architecture AMD64 | ARM64" />
  <img src="https://img.shields.io/badge/license-GPL--3.0-F59E0B" alt="License GPL-3.0" />
</p>

[English](README.md) | **简体中文**

</div>

## 功能

ClashTerminalX 是 Linux 上的 Mihomo 管理工具，提供终端界面、Web 界面和命令行。

- 全屏终端界面支持鼠标和键盘导航、可编辑表单和可滚动表格。
- 管理 YAML 订阅、代理组和节点，支持并发延迟测试及实时流量图。
- 支持系统代理、TUN，以及可选的 systemd 开机启动。
- 使用文本清单维护全局 DIRECT 和 Fake-IP 排除，保存后自动加载。也支持自定义 JavaScript。
- 检查并手动更新 Mihomo，更新失败自动回滚。
- 提供 AMD64、ARM64 安装包，内置核心与 GeoData，日志自动轮转。

## 界面预览

![Web 仪表盘](asset/img-webui-go-dashboard.png)

![节点管理](asset/img-webui-go.png)

## 安装

一键安装最新 Release：脚本会自动选择对应架构并校验 SHA256。

```bash
bash -c 'set -o pipefail; curl -fsSL https://raw.githubusercontent.com/XLYing23333/ClashTerminalX/main/scripts/install.sh | bash'
```

支持 Debian 12+、Ubuntu 22.04+。从 [GitHub Releases](https://github.com/XLYing23333/ClashTerminalX/releases) 下载对应架构的包和 `SHA256SUMS`，核对校验值后安装：

```bash
sha256sum --ignore-missing -c SHA256SUMS
sudo apt install ./clashtx_1.0.2_amd64.deb
# ARM64 使用 clashtx_1.0.2_arm64.deb
sudo clashtx
```

便携包：

```bash
tar -xzf clashtx_1.0.2_linux_amd64.tar.gz
cd clashtx_1.0.2_linux_amd64
sudo ./clashtx
```

程序从自身所在目录查找附带资源，不依赖当前工作目录。便携版与 deb 版共存时，使用独立的 `--home`，并通过 `sudo env CLASHTX_NO_SYSTEMD=1 /路径/clashtx ...` 禁用 systemd 集成。

## 首次配置

```bash
sudo clashtx subscriptions add '我的订阅' 'https://provider.example/subscription'
sudo clashtx subscriptions activate '我的订阅'
sudo clashtx start
sudo clashtx nodes list
sudo clashtx nodes select '代理组' '节点名称'
sudo clashtx status
```

在终端运行 `sudo clashtx` 打开全屏交互界面。可以点击标签和控件，也可以用 `1`～`4` 切换页面、`Tab` / `Shift+Tab` 移动焦点、`Enter` 激活当前控件。表格支持方向键和鼠标滚轮，`Esc` 关闭对话框，`q` 退出界面。退出界面后核心继续运行。

- 订阅：`a` 添加，`e` 编辑选中订阅的 URL，聚焦表格行时按 `Enter` 启用该订阅，`u/U` 刷新选中项或全部，`d` 打开删除确认。
- 节点：`g` 打开代理组选择菜单，聚焦表格行时按 `Enter` 切换节点，`t/a` 测试选中项或全部，`m/z` 打开路由模式或排序选择菜单。
- 网络页：`m` 切换 System/TUN，`e` 编辑设置，`p/o` 开启/关闭系统代理。
- 仪表盘：`s/x/R` 启动、停止或重启核心，`c` 检查更新，`u` 打开更新确认。

## 全局 DIRECT 清单

一键安装脚本会为当前用户准备 `~/.clashtx/config/direct.txt` 并显示实际路径。手动安装 deb 或解压便携包后，可以运行 `clashtx direct init`（便携版用 `./clashtx`）创建文件并查看路径。已有清单会保留。每行填一个域名、IP 或 CIDR：

```text
# 域名匹配自身和子域名
example.com
# 单个 IP 和网段
203.0.113.10
2001:db8::1
192.0.2.0/24
```

示例地址仅用于说明，请替换为自己的地址。支持空行、整行及行尾 `#` 注释；不接受 URL、端口或通配符。域名转换为 `DOMAIN-SUFFIX`，IP 转换为精确网段，IP/CIDR 规则带 `no-resolve`。清单最大 1 MiB。

新安装默认使用空清单。如果升级时核心已经在运行，请执行一次 `sudo clashtx restart` 启动新版本的服务进程。核心运行时自动检测保存及文件替换，约两秒后校验并热加载；删除条目会同时撤销它的直连规则和 Fake-IP 排除。无效内容或校验失败时继续使用原运行配置，错误记录在应用日志中。

```bash
sudo clashtx direct check
sudo clashtx direct reload
```

规则应用于所有订阅，置于订阅和脚本规则之前，并去除重复项。使用 Mihomo 的 Fake-IP DNS 时，清单中的域名及其子域名会返回真实 DNS 地址。原有排除和其他域名的策略仍然生效。IP 和 CIDR 条目只添加直连路由。路由规则在 `rule` 模式下生效，`global` 和 `direct` 模式遵循 Mihomo 的模式语义。

复杂转换及应用进程规则可使用 `config/global_script.js`，参见 [示例](examples/global_script.js)。脚本定义 `main(config)`，可返回对象或原地修改，执行上限两秒，不提供文件、系统或网络接口。配置处理顺序为订阅、脚本、DIRECT 清单，最后写入程序管理的端口、控制密钥、日志级别和 TUN 状态。

## Mihomo 更新

```bash
sudo clashtx core check-update
sudo clashtx core update
```

TUI 和 Web 仪表盘也提供检查与更新按钮。更新来自官方稳定版，安装前验证 SHA256、版本和运行配置。运行中的核心会重启，失败自动恢复旧内核；已停止的实例保持停止。不会定时自动更新。退出 TUI 或停止 Web 服务时，会等待正在执行的内核更新完成。

更新文件按实例保存在 root 管理的 `/var/lib/clashtx/cores/`，不覆盖 deb 自带核心，最多保留一个回滚副本。设置了 `CLASHTX_CORE_PATH` 的实例只支持检查更新，自定义核心需自行维护。更新优先直连下载，失败后可使用本实例已验证的代理。

## Web 管理

```bash
sudo clashtx ui --password '设置一个新密码'
# 默认地址：http://127.0.0.1:7887
```

默认初始密码为 `7897`；首次使用请修改。Web 支持中英文和深浅主题。会话有效期为 12 小时，重启或密码变更后失效；管理接口需要登录，修改请求需要 CSRF 令牌。修改密码前先停止已有 Web 实例。

远端访问推荐 SSH 转发：

```bash
ssh -L 7887:127.0.0.1:7887 user@server
```

需要对外监听时使用 `ui --host 0.0.0.0`，并配置访问控制和 HTTPS。API 说明位于登录后的 `/api/docs` 和 `/openapi.json`。

## 网络与自启

```bash
sudo clashtx mode system
source ~/.clashtx/config/proxy.env
sudo clashtx mode tun
```

System 与 TUN 互斥。Shell 代理需要在当前 Shell 中 `source`；TUN 需要 root、`/dev/net/tun` 和网络管理权限。GNOME 桌面代理针对调用者的会话设置。

```bash
sudo clashtx autostart enable
sudo clashtx autostart enable --web
sudo clashtx autostart status
sudo clashtx autostart disable
```

安装时不自动启动或启用服务。systemd 实例为 `clashtx-core@UID.service` 和 `clashtx-web@UID.service`，以 root 运行并使用相应用户的数据目录。

## 数据与排错

普通用户通过 sudo 运行时，数据属于原用户，默认位于其 `~/.clashtx`；root 直接运行使用 `/root/.clashtx`。

```text
~/.clashtx/
  config/              配置、GeoData、认证及生成的 mihomo.yaml
    subscriptions/     原始订阅
    direct.txt         全局直连清单
    global_script.js   可选配置脚本
    proxy.env          Shell 代理环境
  data/                应用数据
  cache/               运行身份、锁和日志
    logs/              mihomo.log 和轮转备份
```

使用 `--home /绝对路径` 指定独立实例。也支持 `CLASHTX_HOME`、`CLASHTX_CONFIG_DIR`、`CLASHTX_DATA_DIR`、`CLASHTX_CACHE_DIR`、`CLASHTX_CORE_PATH`；sudo 可能过滤环境变量。

```bash
sudo clashtx doctor
sudo clashtx logs clean
journalctl -u clashtx-core@$(id -u).service
```

日志最多四个文件，每个 20 MiB。配置校验或热加载失败会保留此前可用的配置。核心身份校验防止误操作其他程序；不要通过删除身份记录强行接管未知进程。卸载及 purge 均保留用户数据和手动下载的内核。

旧版用户可运行 `sudo clashtx migrate --from /路径/.runtime` 导入到空的、已停止的实例。源数据保持不变；旧版 Python 脚本只备份，不执行。迁移资料见 [旧版说明](docs/PYTHON-LEGACY-CN.md)。

## 构建与贡献

构建需要 Go 1.27.2、Bash、curl、gzip、tar 和 Debian 打包工具。运行已发布的软件包无需安装 Go 或 Node.js。

```bash
export GOFLAGS=-mod=readonly
# vendor/ 存放运行资源，不是 Go 依赖目录
go test ./internal/... ./cmd/...
go test -race ./internal/... ./cmd/...
go vet ./internal/... ./cmd/...
bash scripts/go/build-deb.sh amd64
bash scripts/go/build-portable.sh amd64
# 将 amd64 替换为 arm64 可交叉构建
```

版本来源为 `internal/app/VERSION`；内置核心版本及校验值位于 `packaging/`。测试记录保存在 `build/evidence/`。发布流程见 [发布说明](docs/RELEASING.md)。欢迎通过 Issues 和 Pull Requests 报告问题或贡献改进。

## 许可证

[GNU GPL v3](LICENSE)。捆绑核心和依赖遵循各自许可证。
