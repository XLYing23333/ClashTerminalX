package tui

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/XLYing23333/ClashTerminalX/internal/app"
	"github.com/charmbracelet/x/ansi"
)

type hit struct {
	id        string
	left, end int
	row       int
	bottom    int
	disabled  bool
}

type surface struct {
	width int
	lines []string
	hits  []hit
}

type button struct {
	id, label string
	disabled  bool
	variant   btnVariant
}

func clip(text string, width int) string {
	if width < 1 {
		return ""
	}
	return ansi.Truncate(text, width, "…")
}

func pad(text string, width int) string {
	text = clip(text, width)
	return text + strings.Repeat(" ", max(0, width-ansi.StringWidth(text)))
}

func (s *surface) line(text string) {
	s.lines = append(s.lines, fillOpaqueBG(text, s.width, bgScreenSeq))
}

func (s *surface) rawLine(text string) {
	s.lines = append(s.lines, clip(text, s.width))
}

func (s *surface) card(lines []string, borderCol interface{ RGBA() (uint32, uint32, uint32, uint32) }) {
	for _, l := range renderCardBox(lines, s.width, borderCol) {
		s.rawLine(l)
	}
}

func (s *surface) heading(text string) { s.line(" " + stTitle.Render(text)) }

func (s *surface) solidControls(focus string, tall bool, buttons ...button) {
	if len(buttons) == 0 {
		return
	}
	type placed struct {
		b     button
		lines []string
		w     int
	}
	var rowItems []placed
	flushRow := func() {
		if len(rowItems) == 0 {
			return
		}
		baseRow := len(s.lines)
		rowH := len(rowItems[0].lines)
		x := 1
		combined := make([]string, rowH)
		for i := range combined {
			combined[i] = " "
		}
		for idx, it := range rowItems {
			if idx > 0 {
				for r := 0; r < rowH; r++ {
					combined[r] += " "
				}
				x++
			}
			s.hits = append(s.hits, hit{
				id:       it.b.id,
				left:     x,
				end:      x + it.w,
				row:      baseRow,
				bottom:   baseRow + rowH - 1,
				disabled: it.b.disabled,
			})
			for r := 0; r < rowH; r++ {
				combined[r] += it.lines[r]
			}
			x += it.w
		}
		for _, l := range combined {
			s.line(l)
		}
		rowItems = nil
	}

	curX := 1
	for _, b := range buttons {
		lines, w := renderSolidButton(b.label, b.variant, b.id == focus, b.disabled, tall, max(4, s.width-2))
		gap := 0
		if len(rowItems) > 0 {
			gap = 1
		}
		if len(rowItems) > 0 && curX+gap+w > s.width {
			flushRow()
			curX = 1
			gap = 0
		}
		rowItems = append(rowItems, placed{b: b, lines: lines, w: w})
		curX += gap + w
	}
	flushRow()
}

func (s *surface) controls(focus string, buttons ...button) {
	s.solidControls(focus, false, buttons...)
}

func (s *surface) row(id, text string, selected, focused bool, idx int) {
	bgSeq := bgCardSeq
	fg := stMain
	switch {
	case selected && focused:
		bgSeq = bgRowFocusSeq
		fg = stBright
	case selected:
		bgSeq = bgRowSelSeq
		fg = stBlue
	case idx%2 == 1:
		bgSeq = bgZebraSeq
	}
	rowIdx := len(s.lines)
	s.hits = append(s.hits, hit{id: id, left: 0, end: s.width, row: rowIdx, bottom: rowIdx})
	s.rawLine(fillOpaqueBG(fg.Render(text), s.width, bgSeq))
}

func (m *model) tallButtons() bool { return m.width >= 56 && m.height >= 18 }

func (m *model) header(width int) surface {
	s := surface{width: width}
	now := m.now
	if now.IsZero() {
		now = time.Now()
	}

	// 1. Top clock header bar (matches Textual Header(show_clock=True))
	if m.height >= 14 {
		s.rawLine(renderHeaderBar(width, now))
	}

	// 2. Rounded Brand Banner (matches #brand in style.tcss)
	badge := "user"
	if os.Geteuid() == 0 {
		badge = "root"
	}
	if netMode := value(m.data.dashboard["network_mode"]); netMode != "—" {
		badge += " · " + netMode
	}
	if m.height >= 16 && width >= 44 {
		brandText := stTitle.Render("◆ ClashTX") + stMuted.Render("  ["+badge+"]")
		centered := lipgloss.NewStyle().Width(max(1, width-4)).Align(lipgloss.Center).Render(brandText)
		s.card([]string{centered}, colBrandBorder)
	} else {
		header := " ◆ ClashTX · " + app.Version
		if width < 30 {
			header = " ◆ ClashTX"
		}
		s.line(lipgloss.NewStyle().Background(colPrimaryBG).Foreground(colTextBright).Bold(true).Width(width).Render(clip(header, width)))
	}

	// 3. Textual-style Underline Tabs
	labels := m.pageLabels(width < 60)
	var tabLine strings.Builder
	tabLine.WriteString(" ")
	x := 1
	tabRow := len(s.lines)
	for i, label := range labels {
		id := fmt.Sprintf("tab-%d", i)
		active := m.page == page(i)
		focused := m.focus == id
		raw := " " + label + " "
		w := ansi.StringWidth(raw)
		if x+w > width {
			break
		}
		var st lipgloss.Style
		switch {
		case active && focused:
			st = lipgloss.NewStyle().Background(colPrimaryFoc).Foreground(colTextBright).Bold(true)
		case active:
			st = lipgloss.NewStyle().Background(colPrimaryBG).Foreground(colTextBright).Bold(true)
		case focused:
			st = lipgloss.NewStyle().Background(colRowFocusBG).Foreground(colBlue).Bold(true)
		default:
			st = lipgloss.NewStyle().Foreground(colTextMuted)
		}
		s.hits = append(s.hits, hit{id: id, left: x, end: x + w, row: tabRow, bottom: tabRow})
		tabLine.WriteString(st.Render(raw))
		tabLine.WriteString(" ")
		x += w + 1
	}
	s.line(tabLine.String())
	if m.height >= 14 {
		s.line(stMuted.Render(strings.Repeat("─", width)))
	}
	return s
}

func (m *model) body(width int) surface {
	s := surface{width: width}
	if m.dialog != nil {
		m.drawDialog(&s)
		return s
	}
	switch m.page {
	case dashboard:
		m.drawDashboard(&s)
	case network:
		m.drawNetwork(&s)
	case subscriptions:
		m.drawSubscriptions(&s)
	case nodes:
		m.drawNodes(&s)
	case rulesPage:
		m.drawRules(&s)
	}
	return s
}

func (m *model) drawDashboard(s *surface) {
	d := m.data.dashboard
	active := d["active"] == true
	activeStr := stYellow.Render(m.tr("False", "否"))
	if active {
		activeStr = stGreen.Render(m.tr("True", "是"))
	} else if d == nil {
		activeStr = stMuted.Render(m.tr("Loading…", "加载中…"))
	}

	s.line("")
	s.line(" " + stMain.Render(m.tr("Service active: ", "核心运行: ")) + activeStr +
		stMuted.Render("  |  ") + stMain.Render(m.tr("mode: ", "模式: ")) + stCyan.Render(value(d["mode"])) +
		stMuted.Render("  |  ") + stMain.Render(m.tr("network: ", "网络: ")) + stMagenta.Render(value(d["network_mode"])) +
		stMuted.Render("  |  ") + stMain.Render(m.tr("proxy: ", "代理: ")) + stBlue.Render(value(d["proxy_host"])+":"+value(d["proxy_port"])))
	nodeVal := value(d["node"])
	if m.isZH() && nodeVal == "No node selected" {
		nodeVal = "未选择节点"
	}
	s.line(" " + stMain.Render(m.tr("Subscription: ", "当前订阅: ")) + stMagenta.Render(value(d["subscription"])) +
		stMuted.Render("  |  ") + stMain.Render(m.tr("Node: ", "当前节点: ")) + stGreen.Render(nodeVal))
	s.line("")

	// Rounded Traffic Chart Card (1:1 Atom One Dark sparkline box)
	chartInnerW := max(10, s.width-4)
	upLine := trafficChartLine(m.tr("▲ UP  ", "▲ 上传"), m.tx, chartInnerW, stGreen)
	downLine := trafficChartLine(m.tr("▼ DOWN", "▼ 下载"), m.rx, chartInnerW, stBlue)
	s.card([]string{"", upLine, downLine, ""}, colCardBorder)
	s.line("")

	// Solid 3-row colored action buttons
	s.solidControls(m.focus, m.tallButtons(),
		button{"start", m.tr("Start", "启动"), m.busy || active, varSuccess},
		button{"stop", m.tr("Stop", "停止"), m.busy || !active, varError},
		button{"restart", m.tr("Restart", "重启"), m.busy || !active, varWarning},
		button{"check-ai", m.tr("Check AI", "AI 诊断"), m.busy, varPrimary},
		button{"toggle-lang", "en/文", m.busy, varInfo},
	)
	s.line("")
	s.line(" " + stMuted.Render(m.tr("Core: ", "内核: ")) + stMain.Render(value(d["core_version"])))

	// Core update buttons
	core := m.data.core
	s.controls(m.focus,
		button{"check-core", m.tr("Check Core Update", "检查内核更新"), m.busy || core.Running, varPrimary},
		button{"update-core", m.tr("Update Core", "更新内核"), m.busy || core.Running || (core.Release != nil && (core.Release.CustomPath || !core.Release.Available)), varWarning},
	)
	if core.Release != nil {
		s.line(" " + stMuted.Render(m.tr("Latest: ", "最新: ")) + stCyan.Render(value(core.Release.Latest)) +
			stMuted.Render(m.tr("  |  Installed: ", "  |  当前: ")) + stMain.Render(value(core.Release.Current)))
		if core.Release.CustomPath {
			s.line(" " + stYellow.Render(m.tr("Custom core path set; update it separately.", "已配置自定义内核路径，请单独更新。")))
		}
	}
	if core.Phase != "" {
		s.line(" " + stCyan.Render(m.tr("Core update: ", "内核更新: ")+value(core.Phase)))
	}
	if core.Error != "" {
		s.line(" " + stRed.Render(safe(core.Error)))
	}

	// AI Connectivity Probe results (if run)
	if len(m.aiProbes) > 0 {
		s.line("")
		var lines []string
		lines = append(lines, stTitle.Render(m.tr("AI & Codex Connectivity", "AI 与 Codex 连通性诊断")))
		for _, p := range m.aiProbes {
			if p.OK {
				lines = append(lines, fmt.Sprintf(" %s %-15s  HTTP %d  %s",
					stGreen.Render("✓"), p.Name, p.StatusCode, stCyan.Render(fmt.Sprintf("%d ms", p.LatencyMs))))
			} else {
				errText := p.Error
				if errText == "" {
					errText = fmt.Sprintf("HTTP %d", p.StatusCode)
				}
				lines = append(lines, fmt.Sprintf(" %s %-15s  %s",
					stRed.Render("✗"), p.Name, stRed.Render(safe(errText))))
			}
		}
		s.card(lines, colCardBorder)
	}
}

func trafficChartLine(label string, history []int, width int, colorStyle lipgloss.Style) string {
	rateStr := fmt.Sprintf("%10s", formatRate(history))
	labelW := ansi.StringWidth(label)
	rateW := ansi.StringWidth(rateStr)
	chartW := max(6, width-labelW-rateW-4)
	levels := []rune("▁▂▃▄▅▆▇█")
	peak := 1
	for _, n := range history {
		peak = max(peak, n)
	}
	start := max(0, len(history)-chartW)
	visible := history[start:]
	padZeros := max(0, chartW-len(visible))
	var bars strings.Builder
	for i := 0; i < padZeros; i++ {
		bars.WriteRune('▁')
	}
	for _, n := range visible {
		if n <= 0 {
			bars.WriteRune('▁')
		} else {
			idx := int(float64(n) / float64(peak) * float64(len(levels)-1))
			idx = min(len(levels)-1, max(0, idx))
			bars.WriteRune(levels[idx])
		}
	}
	return colorStyle.Render(label) + "  " + stMain.Render(bars.String()) + "  " + colorStyle.Render(rateStr)
}

func formatRate(history []int) string {
	if len(history) == 0 {
		return "0 B/s"
	}
	n := float64(history[len(history)-1])
	if n < 1024 {
		return fmt.Sprintf("%.0f B/s", n)
	}
	if n < 1024*1024 {
		return fmt.Sprintf("%.1f KB/s", n/1024)
	}
	return fmt.Sprintf("%.2f MB/s", n/(1024*1024))
}

func (m *model) onOff(b bool) string {
	if b {
		return stGreen.Render(m.tr("Enabled", "已启用"))
	}
	return stYellow.Render(m.tr("Disabled", "已禁用"))
}

func (m *model) drawNetwork(s *surface) {
	n := m.data.network
	p, _ := n["proxy"].(map[string]any)
	t, _ := n["tun"].(map[string]any)
	isTun := n["mode"] == "tun"

	s.line("")
	modeSt := stCyan
	if isTun {
		modeSt = stMagenta
	}
	s.card([]string{
		stMain.Render(m.tr("Active mode: ", "当前网络模式: ")) + modeSt.Render(value(n["mode"])) +
			stMuted.Render(m.tr("   (user daily default: system · TUN requires sudo)", "   (日常默认用户态 system · TUN 需 sudo)")),
	}, colCardBorder)
	s.solidControls(m.focus, m.tallButtons(),
		button{"system", m.tr("System Mode", "系统代理模式"), m.busy || n == nil || n["mode"] == "system", varPrimary},
		button{"tun", m.tr("TUN Mode", "TUN 模式"), m.busy || n == nil || isTun, varWarning},
	)

	s.line("")
	s.heading(m.tr("System Proxy (User Space)", "系统代理（用户态）"))
	listenStr := stYellow.Render(m.tr("No", "否"))
	if p["port_listening"] == true {
		listenStr = stGreen.Render(m.tr("Yes", "是"))
	}
	envStr := stYellow.Render(m.tr("missing", "未生成"))
	if p["env_exists"] == true {
		envStr = stGreen.Render(m.tr("present", "已生成"))
	}
	proxyLines := []string{
		stMain.Render(m.tr("Status: ", "状态: ")) + m.onOff(p["enabled"] == true) +
			stMuted.Render("  |  ") + stMain.Render(m.tr("Mihomo listening: ", "Mihomo 监听: ")) + listenStr +
			stMain.Render(m.tr(" at ", " 于 ")) + stBlue.Render(value(p["host"])+":"+value(p["port"])),
		stMain.Render(m.tr("Env file: ", "环境文件: ")) + envStr + stMuted.Render("  |  ") + stMain.Render(m.tr("Bypass: ", "直连绕过: ")) + stMuted.Render(value(p["no_proxy"])),
		stMuted.Render(m.tr("Server shell: ", "终端加载: ")) + stCyan.Render("source "+value(p["env_file"])),
	}
	if isTun {
		proxyLines = append(proxyLines, stYellow.Render(m.tr("System proxy disabled while TUN mode is active.", "TUN 模式启用时系统代理已禁用。")))
	}
	s.card(proxyLines, colCardBorder)
	s.solidControls(m.focus, m.tallButtons(),
		button{"edit-proxy", m.tr("Edit Settings", "编辑设置"), m.busy || p == nil || isTun, varPrimary},
		button{"proxy-on", m.tr("Enable", "启用"), m.busy || p == nil || isTun || p["enabled"] == true, varSuccess},
		button{"proxy-off", m.tr("Disable", "禁用"), m.busy || p == nil || p["enabled"] != true, varError},
		button{"refresh", m.tr("Refresh", "刷新"), m.busy, varWarning},
	)

	s.line("")
	s.heading(m.tr("TUN (Optional · Root Only)", "TUN 虚拟网卡（可选 · 仅 root）"))
	devStr := stYellow.Render(m.tr("No", "否"))
	if t["device_available"] == true {
		devStr = stGreen.Render(m.tr("Yes", "是"))
	}
	capStr := stRed.Render(m.tr("No (run with sudo for TUN)", "否（需 sudo 运行）"))
	if t["capabilities_ready"] == true {
		capStr = stGreen.Render(m.tr("Yes (root)", "是（root）"))
	}
	s.card([]string{
		stMain.Render("TUN: ") + m.onOff(t["enabled"] == true) +
			stMuted.Render("  |  ") + stMain.Render(m.tr("device: ", "设备: ")) + devStr +
			stMuted.Render("  |  ") + stMain.Render(m.tr("root/caps: ", "权限: ")) + capStr,
		stMuted.Render(m.tr(value(t["message"]), "TUN 需要 root 权限与 /dev/net/tun；日常用户态代理无需 sudo。")),
	}, colCardBorder)
}

func (m *model) tableHeight() int { return min(18, max(3, m.height-14)) }

func rowWindow(cursor, count, size int) (int, int) {
	start := min(max(0, cursor-size+1), max(0, count-size))
	return start, min(count, start+size)
}

func (m *model) drawSubscriptions(s *surface) {
	has := len(m.data.subs) > 0
	disabled := m.busy || !has
	s.line("")
	s.solidControls(m.focus, m.tallButtons(),
		button{"add-sub", m.tr("Add", "添加"), m.busy, varPrimary},
		button{"edit-sub", m.tr("Edit", "编辑"), disabled, varPrimary},
		button{"use-sub", m.tr("Use Selected", "启用选中"), disabled, varSuccess},
		button{"refresh-sub", m.tr("Update", "更新选中"), disabled, varWarning},
		button{"refresh-all", m.tr("Update All", "更新全部"), disabled, varPrimary},
		button{"delete-sub", m.tr("Delete", "删除"), disabled, varError},
	)
	s.line("")
	if !has {
		s.card([]string{stMuted.Render(m.tr("No subscriptions yet. Press 'a' or click Add to enter a subscription URL.", "暂无订阅。按 'a' 或点击「添加」输入订阅链接。"))}, colCardBorder)
		return
	}
	start, end := rowWindow(m.sub, len(m.data.subs), m.tableHeight())
	hdr := fmt.Sprintf("  %-4s %-22s %-20s  (%d–%d of %d)", m.tr("Act", "启用"), m.tr("Name", "名称"), m.tr("Updated", "更新时间"), start+1, end, len(m.data.subs))
	if s.width < 52 {
		hdr = fmt.Sprintf("  %s  (%d–%d of %d)", m.tr("Name", "名称"), start+1, end, len(m.data.subs))
	}
	s.rawLine(fillOpaqueBG(stBlue.Render(hdr), s.width, bgCardSeq))
	s.line(stMuted.Render(strings.Repeat("─", s.width)))
	for i := start; i < end; i++ {
		row := m.data.subs[i]
		mark := " ○ "
		if row["active"] == true {
			mark = " ● "
		}
		var label string
		if s.width >= 52 {
			nameW := max(12, s.width-27)
			updated := formatShanghaiTime(value(row["updated_at"]))
			label = " " + mark + " " + pad(value(row["name"]), nameW) + "  " + clip(updated, 19)
		} else {
			label = " " + mark + " " + value(row["name"])
		}
		s.row(fmt.Sprintf("sub-row-%d", i), label, i == m.sub, m.focus == "sub-table", i)
	}
}

func (m *model) drawNodes(s *surface) {
	g := m.groupRow()
	s.line("")
	s.controls(m.focus,
		button{"group", m.tr("Group: ", "代理组: ") + clip(value(g["name"]), max(8, s.width/3)) + " ▾", m.busy || len(m.groups()) == 0, varPrimary},
		button{"mode", m.tr("Mode: ", "模式: ") + value(m.data.nodes["mode"]) + " ▾", m.busy || m.data.nodes == nil, varPrimary},
		button{"sort", m.tr("Sort: ", "排序: ") + value(m.data.nodes["sort_mode"]) + " ▾", m.busy || m.data.nodes == nil, varPrimary},
	)
	rows := m.nodes()
	row := at(rows, m.node)
	waiting := m.data.progress.Running
	s.controls(m.focus,
		button{"refresh", m.tr("Refresh", "刷新"), m.busy, varPrimary},
		button{"use-node", m.tr("Select Node", "切换节点"), m.busy || row["selectable"] != true, varSuccess},
		button{"test-node", m.tr("Test Selected", "测速选中"), m.busy || waiting || row == nil, varWarning},
		button{"test-all", m.tr("Test All", "全部测速"), m.busy || waiting || len(m.groups()) == 0, varPrimary},
	)
	if g == nil {
		s.line("")
		s.card([]string{stMuted.Render(m.tr("Start the core with an active subscription to see proxy groups and nodes.", "请先启用订阅并启动核心，以查看代理组与节点。"))}, colCardBorder)
		return
	}
	modeTag := stYellow.Render(m.tr("auto", "自动"))
	if g["selectable"] == true {
		modeTag = stGreen.Render(m.tr("manual", "手动"))
	}
	s.line(" " + stMain.Render(m.tr("Group: ", "代理组: ")) + stCyan.Render(value(g["name"])) +
		stMuted.Render(" | ") + stMain.Render(m.tr("type: ", "类型: ")) + stMain.Render(value(g["type"])) +
		stMuted.Render(" | ") + stMain.Render(m.tr("mode: ", "方式: ")) + modeTag +
		stMuted.Render(" | ") + stMain.Render(m.tr("active: ", "当前: ")) + stGreen.Render(value(g["now"])))
	if waiting {
		s.line(" " + stCyan.Render(fmt.Sprintf(m.tr("Testing latency: %d/%d  %s", "正在并发测速: %d/%d  %s"), m.data.progress.Done, m.data.progress.Total, value(m.data.progress.Current))))
	} else if p := m.data.progress.Error; p != nil {
		s.line(" " + stRed.Render(value(p)))
	} else if result, ok := m.data.progress.Result.(map[string]any); ok {
		s.line(" " + stGreen.Render(fmt.Sprintf(m.tr("Latency test: %v ok, %v failed", "测速结果: %v 成功, %v 失败"), result["tested"], result["failed"])))
	}
	if len(rows) == 0 {
		s.line(" " + stMuted.Render(m.tr("No nodes in this group.", "当前代理组暂无节点。")))
		return
	}
	start, end := rowWindow(m.node, len(rows), m.tableHeight())
	delayW := 10
	nameW := max(6, s.width-delayW-5)
	hdr := " " + pad(fmt.Sprintf("  %s  (%d–%d of %d)", m.tr("Node", "节点"), start+1, end, len(rows)), nameW+2) + " " + pad(m.tr("Delay", "延迟"), delayW)
	s.rawLine(fillOpaqueBG(stBlue.Render(hdr), s.width, bgCardSeq))
	s.line(stMuted.Render(strings.Repeat("─", s.width)))
	for i := start; i < end; i++ {
		r := rows[i]
		mark := "○"
		if r["selected"] == true {
			mark = "●"
		}
		leftPart := " " + mark + " " + pad(value(r["node"]), nameW)
		delayCell := formatDelayCell(r["delay"], delayW, m.isZH())
		s.row(fmt.Sprintf("node-row-%d", i), leftPart+" "+delayCell, i == m.node, m.focus == "node-table", i)
	}
}

func (m *model) drawRules(s *surface) {
	kind := m.currentRuleKind()
	entries := m.currentRules()
	has := len(entries) > 0
	s.line("")

	directLabel := m.tr("DIRECT (direct.txt)", "直连 (direct.txt)")
	proxyLabel := m.tr("PROXY (proxy.txt)", "强制代理 (proxy.txt)")
	if kind == "direct" {
		directLabel = "● " + directLabel
	} else {
		proxyLabel = "● " + proxyLabel
	}
	s.controls(m.focus,
		button{"rule-direct", directLabel, m.busy, varSuccess},
		button{"rule-proxy", proxyLabel, m.busy, varPrimary},
	)
	s.controls(m.focus,
		button{"add-rule", m.tr("Add Rule", "添加规则"), m.busy, varPrimary},
		button{"del-rule", m.tr("Delete Selected", "删除选中"), m.busy || !has, varError},
		button{"preset-cn", m.tr("Preset: LAN+CN", "预设: 内网+国内直连"), m.busy, varSuccess},
		button{"preset-ai", m.tr("Preset: AI Proxy", "预设: AI 强制代理"), m.busy, varWarning},
		button{"reload-rules", m.tr("Reload", "热重载"), m.busy, varPrimary},
	)
	hint := m.tr(
		"Rule mode DIRECT list (synced to Fake-IP DNS & proxy.env NO_PROXY). Syntax: domain, =exact, ~keyword, IP/CIDR, @geosite:cn, @geoip:cn",
		"规则模式直连清单（同步 Fake-IP 排除与 proxy.env NO_PROXY）。支持: 域名、=精确域名、~关键词、IP/CIDR、@geosite:cn、@geoip:cn",
	)
	if kind == "proxy" {
		hint = m.tr(
			"Rule mode forced PROXY list (routed to active proxy group ahead of subscription rules). Ideal for openai.com, chatgpt.com, tum.de",
			"规则模式强制代理清单（置于订阅规则前，路由到主代理组）。适合 openai.com、chatgpt.com、tum.de 等",
		)
	}
	s.line(" " + stMuted.Render(hint))
	if !has {
		s.line("")
		s.card([]string{stMuted.Render(m.tr("No entries in "+kind+".txt yet. Use Add Rule or a Preset button above.", kind+".txt 暂无规则。可点击上方「添加规则」或「预设」按钮快速导入。"))}, colCardBorder)
		return
	}
	start, end := rowWindow(m.ruleIdx, len(entries), m.tableHeight())
	hdr := fmt.Sprintf(m.tr("  %s.txt entries (%d–%d of %d)", "  %s.txt 规则列表 (%d–%d / %d)"), kind, start+1, end, len(entries))
	s.rawLine(fillOpaqueBG(stBlue.Render(hdr), s.width, bgCardSeq))
	s.line(stMuted.Render(strings.Repeat("─", s.width)))
	for i := start; i < end; i++ {
		prefix := " DIRECT  "
		if kind == "proxy" {
			prefix = " PROXY   "
		}
		s.row(fmt.Sprintf("rule-row-%d", i), prefix+entries[i], i == m.ruleIdx, m.focus == "rule-table", i)
	}
}

func (m *model) drawDialog(s *surface) {
	d := m.dialog
	s.line("")
	s.line(lipgloss.NewStyle().Background(colPrimaryBG).Foreground(colTextBright).Bold(true).Width(s.width).Render(clip("  "+d.title, s.width)))
	if d.question != "" {
		s.line("  " + stMain.Render(safe(d.question)))
	}
	for i, opt := range d.options {
		focused := m.focus == optionID(i)
		s.row(optionID(i), "  "+safe(opt.label), focused, focused, i)
	}
	for i := range d.fields {
		f := &d.fields[i]
		s.line("  " + stTitle.Render(f.label))
		focused := m.focus == fieldID(i)
		s.row(fieldID(i), "  "+fieldView(f, max(4, s.width-4), focused), focused, focused, i)
	}
	if d.problem != "" {
		s.line("  " + stRed.Render("❌ "+safe(d.problem)))
	}
	buttons := []button{{"cancel", m.tr("Cancel", "取消"), m.busy, varError}}
	if d.save != nil {
		buttons = append(buttons, button{"submit", d.submit, m.busy, varSuccess})
	}
	s.controls(m.focus, buttons...)
}

func fieldView(f *field, width int, focused bool) string {
	display := func(runes []rune) string {
		if f.masked {
			return strings.Repeat("•", len(runes))
		}
		return safe(string(runes))
	}
	before, after := display(f.text[:f.pos]), display(f.text[f.pos:])
	if !focused {
		return clip(before+after, width)
	}
	left := max(0, ansi.StringWidth(before)-max(0, width-2))
	before = ansi.TruncateLeft(before, left, "")
	return before + "▏" + clip(after, width-ansi.StringWidth(before)-1)
}

type frame struct {
	head, body, foot surface
	scroll, height   int
}

func (m *model) frame() frame {
	width := max(1, m.width)
	f := frame{head: m.header(width), body: m.body(width), foot: surface{width: width}}
	text := m.status
	failed := m.failed
	if text == "" && m.data.err != nil {
		text, failed = m.data.err.Error(), true
	}
	if text == "" {
		text = m.tr("Ready", "就绪")
	}
	f.foot.rawLine(formatStatusBar(text, failed, width, m.isZH()))

	help := m.tr(
		"1-5 Tabs · Tab Focus · Enter Activate · L en/文 · r Refresh · s Start · x Stop · q Quit",
		"1-5 切页 · Tab 焦点 · Enter 确认 · L 中/英 · r 刷新 · s 启动 · x 停止 · q 退出",
	)
	if m.dialog != nil {
		help = m.tr("Tab Focus · Enter Confirm · Esc Cancel", "Tab 焦点 · Enter 确认 · Esc 取消")
	} else if width < 82 {
		help = m.tr("1-5 · Tab · Enter · L en/文 · q Quit", "1-5 · Tab · Enter · L 中/英 · q 退出")
	}
	if m.busy {
		help = m.tr("Operation in progress…", "正在执行操作…")
	}
	credit := "by XLY23333"
	if width >= ansi.StringWidth(help)+ansi.StringWidth(credit)+4 {
		gap := width - ansi.StringWidth(help) - ansi.StringWidth(credit) - 2
		f.foot.line(" " + stMuted.Render(help) + strings.Repeat(" ", gap) + stMuted.Render(credit) + " ")
	} else {
		f.foot.line(" " + stMuted.Render(help))
	}

	f.height = max(1, m.height-len(f.head.lines)-len(f.foot.lines))
	f.scroll = min(max(0, m.scroll), max(0, len(f.body.lines)-f.height))
	return f
}

func (m *model) View() tea.View {
	if m.width < 25 || m.height < 9 {
		v := tea.NewView(clip("Enlarge terminal · q Quit", m.width))
		v.AltScreen = true
		return v
	}
	f := m.frame()
	end := min(len(f.body.lines), f.scroll+f.height)
	lines := append([]string{}, f.head.lines...)
	lines = append(lines, f.body.lines[f.scroll:end]...)
	for len(lines) < len(f.head.lines)+f.height {
		lines = append(lines, fillOpaqueBG("", m.width, bgScreenSeq))
	}
	lines = append(lines, f.foot.lines...)
	v := tea.NewView(strings.Join(lines, "\n"))
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

func focusID(id string) string {
	if strings.HasPrefix(id, "sub-row-") {
		return "sub-table"
	}
	if strings.HasPrefix(id, "node-row-") {
		return "node-table"
	}
	if strings.HasPrefix(id, "rule-row-") {
		return "rule-table"
	}
	return id
}

func (m *model) moveFocus(delta int) {
	f := m.frame()
	var ids []string
	if m.dialog == nil {
		ids = append(ids, fmt.Sprintf("tab-%d", m.page))
	}
	for _, h := range f.body.hits {
		id := focusID(h.id)
		if !h.disabled && (len(ids) == 0 || ids[len(ids)-1] != id) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return
	}
	index := -1
	for i, id := range ids {
		if id == m.focus {
			index = i
			break
		}
	}
	if index == -1 && delta < 0 {
		index = 0
	}
	if delta < 0 {
		delta = -1
	} else {
		delta = 1
	}
	m.focus = ids[(index+delta+len(ids))%len(ids)]
	m.revealFocus()
}

func (m *model) revealFocus() {
	f := m.frame()
	m.scroll = f.scroll
	if strings.HasPrefix(m.focus, "tab-") {
		m.scroll = 0
		return
	}
	target := m.focus
	if target == "sub-table" {
		target = fmt.Sprintf("sub-row-%d", m.sub)
	} else if target == "node-table" {
		target = fmt.Sprintf("node-row-%d", m.node)
	} else if target == "rule-table" {
		target = fmt.Sprintf("rule-row-%d", m.ruleIdx)
	}
	for _, h := range f.body.hits {
		if h.id == target {
			m.scroll = min(m.scroll, h.row)
			m.scroll = max(m.scroll, h.bottom-f.height+1)
			return
		}
	}
}

func hitAt(hits []hit, x, y int) (hit, bool) {
	for _, h := range hits {
		bottom := h.bottom
		if bottom < h.row {
			bottom = h.row
		}
		if y >= h.row && y <= bottom && x >= h.left && x < h.end {
			return h, true
		}
	}
	return hit{}, false
}

func (m *model) click(x, y int) tea.Cmd {
	if m.width < 25 || m.height < 9 {
		return nil
	}
	f := m.frame()
	heading := len(f.head.lines)
	if y < heading {
		if h, ok := hitAt(f.head.hits, x, y); ok && m.dialog == nil {
			p, _ := strconv.Atoi(strings.TrimPrefix(h.id, "tab-"))
			m.setPage(page(p))
		}
		return nil
	}
	if y >= heading+f.height || m.busy {
		return nil
	}
	h, ok := hitAt(f.body.hits, x, y-heading+f.scroll)
	if !ok || h.disabled {
		return nil
	}
	id := h.id
	m.focus = focusID(id)
	switch m.focus {
	case "sub-table":
		m.sub, _ = strconv.Atoi(strings.TrimPrefix(id, "sub-row-"))
	case "node-table":
		m.node, _ = strconv.Atoi(strings.TrimPrefix(id, "node-row-"))
	case "rule-table":
		m.ruleIdx, _ = strconv.Atoi(strings.TrimPrefix(id, "rule-row-"))
	default:
		if m.activeField() == nil {
			return m.activate(id)
		}
	}
	return nil
}

func (m *model) wheel(x, y, delta int) {
	f := m.frame()
	heading := len(f.head.lines)
	if y < heading || y >= heading+f.height {
		return
	}
	if h, ok := hitAt(f.body.hits, x, y-heading+f.scroll); ok && m.dialog == nil {
		if id := focusID(h.id); id == "sub-table" || id == "node-table" || id == "rule-table" {
			m.moveRow(delta, "")
			return
		}
	}
	m.scroll = min(max(0, f.scroll+delta), max(0, len(f.body.lines)-f.height))
}
