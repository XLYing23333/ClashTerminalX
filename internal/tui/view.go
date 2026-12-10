package tui

import (
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/XLYing23333/ClashTerminalX/internal/app"
	"github.com/charmbracelet/x/ansi"
)

const (
	emphasis  = "\x1b[1;96m"
	focusFace = "\x1b[1;7m"
	brandFace = "\x1b[1;97;44m"
	muted     = "\x1b[2m"
	okFace    = "\x1b[1;92m"
	badFace   = "\x1b[1;91m"
	reset     = "\x1b[0m"
)

type hit struct {
	id        string
	left, end int
	row       int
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
}

func control(id, label string) button { return button{id: id, label: label} }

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

func paint(style, text string) string { return style + text + reset }

func (s *surface) line(text string) { s.lines = append(s.lines, clip(text, s.width)) }

func (s *surface) heading(text string) { s.line(paint(emphasis, text)) }

func (s *surface) controls(focus string, buttons ...button) {
	line, x := "", 0
	for _, b := range buttons {
		label := clip("‹ "+safe(b.label)+" ›", s.width)
		size := ansi.StringWidth(label)
		if x > 0 && x+size > s.width {
			s.line(line)
			line, x = "", 0
		}
		style := emphasis
		switch {
		case b.disabled:
			style = muted
		case b.id == focus:
			style = focusFace
		}
		s.hits = append(s.hits, hit{id: b.id, left: x, end: x + size, row: len(s.lines), disabled: b.disabled})
		line += paint(style, label) + " "
		x += size + 1
	}
	if x > 0 {
		s.line(strings.TrimRight(line, " "))
	}
}

func (s *surface) row(id, text, style string) {
	s.hits = append(s.hits, hit{id: id, end: s.width, row: len(s.lines)})
	s.line(paint(style, pad(text, s.width)))
}

func (m *model) header(width int) surface {
	s := surface{width: width}
	header := "  ClashTerminalX  ·  " + app.Version
	if width < 32 {
		header = "  ClashTerminalX"
	}
	s.line(paint(brandFace, pad(header, width)))
	labels := pages
	if width < 57 {
		labels = shortPages
	}
	var tabs []button
	for i, label := range labels {
		if m.page == page(i) {
			label = "● " + label
		}
		tabs = append(tabs, control(fmt.Sprintf("tab-%d", i), label))
	}
	s.controls(m.focus, tabs...)
	return s
}

func (m *model) body(width int) surface {
	s := surface{width: width}
	if m.dialog != nil {
		m.drawDialog(&s)
		return s
	}
	s.line("")
	switch m.page {
	case dashboard:
		m.drawDashboard(&s)
	case network:
		m.drawNetwork(&s)
	case subscriptions:
		m.drawSubscriptions(&s)
	case nodes:
		m.drawNodes(&s)
	}
	return s
}

func (m *model) drawDashboard(s *surface) {
	d := m.data.dashboard
	active := d["active"] == true
	running := paint(muted, "○ Stopped")
	if active {
		running = paint(okFace, "● Running")
	} else if d == nil {
		running = paint(muted, "Loading…")
	}
	s.heading("Mihomo service")
	s.line(running + "   " + value(d["core_version"]))
	s.line("Routing: " + value(d["mode"]) + "  │  Network: " + value(d["network_mode"]))
	s.line("Proxy: " + value(d["proxy_host"]) + ":" + value(d["proxy_port"]))
	s.line("Subscription: " + value(d["subscription"]))
	s.line("Node: " + value(d["node"]))
	s.controls(m.focus, button{"start", "Start", m.busy || active}, button{"stop", "Stop", m.busy || !active},
		button{"restart", "Restart", m.busy || !active})
	s.line("")
	s.heading("Live traffic")
	s.line(rateLine("↑ Upload  ", m.tx, s.width))
	s.line(rateLine("↓ Download", m.rx, s.width))
	s.line("")
	s.heading("Core updates")
	core := m.data.core
	s.controls(m.focus, button{"check-core", "Check update", m.busy || core.Running},
		button{"update-core", "Update core", m.busy || core.Running || core.Release != nil && (core.Release.CustomPath || !core.Release.Available)})
	if core.Release != nil {
		details := "Latest: " + value(core.Release.Latest) + "  │  Installed: " + value(core.Release.Current)
		s.line(details)
		if core.Release.CustomPath {
			s.line("Custom core path. Update it separately.")
		}
	}
	if core.Phase != "" {
		s.line("Core update: " + value(core.Phase))
	}
	if core.Error != "" {
		s.line(paint(badFace, safe(core.Error)))
	}
}

func rateLine(label string, history []int, width int) string {
	suffix := fmt.Sprintf(" %10s", formatRate(history))
	remaining := width - ansi.StringWidth(label+suffix) - 3
	if remaining < 1 {
		return label + suffix
	}
	levels := []rune("▁▂▃▄▅▆▇█")
	peak := 1
	for _, n := range history {
		peak = max(peak, n)
	}
	var bars strings.Builder
	for _, n := range history[max(0, len(history)-remaining):] {
		if n <= 0 {
			bars.WriteRune('·')
		} else {
			level := int(float64(n) / float64(peak) * float64(len(levels)-1))
			bars.WriteRune(levels[level])
		}
	}
	return label + suffix + "   " + paint(emphasis, bars.String())
}

func formatRate(history []int) string {
	if len(history) == 0 {
		return "—"
	}
	n := float64(history[len(history)-1])
	if n < 1024 {
		return fmt.Sprintf("%.0f B/s", n)
	}
	for _, unit := range []string{"KiB/s", "MiB/s", "GiB/s"} {
		n /= 1024
		if n < 1024 || unit == "GiB/s" {
			return fmt.Sprintf("%.1f %s", n, unit)
		}
	}
	return "—"
}

func onOff(b bool) string {
	if b {
		return paint(okFace, "Enabled")
	}
	return paint(muted, "Disabled")
}

func (m *model) drawNetwork(s *surface) {
	n := m.data.network
	p, _ := n["proxy"].(map[string]any)
	t, _ := n["tun"].(map[string]any)
	isTun := n["mode"] == "tun"
	s.heading("Network mode")
	s.line("Active mode: " + value(n["mode"]))
	s.controls(m.focus, button{"system", "System mode", m.busy || n == nil || n["mode"] == "system"},
		button{"tun", "TUN mode", m.busy || n == nil || isTun})
	s.line("")
	s.heading("System proxy")
	s.line(onOff(p["enabled"] == true) + "   " + value(p["host"]) + ":" + value(p["port"]))
	listener := "Not listening"
	if p["port_listening"] == true {
		listener = "Listening"
	}
	s.line(listener + "   │   Bypass: " + value(p["no_proxy"]))
	s.controls(m.focus, button{"edit-proxy", "Edit settings", m.busy || p == nil || isTun},
		button{"proxy-on", "Enable", m.busy || p == nil || isTun || p["enabled"] == true},
		button{"proxy-off", "Disable", m.busy || p == nil || p["enabled"] != true})
	s.line("")
	s.heading("TUN")
	s.line(onOff(t["enabled"] == true) + "   │   Device: " + value(t["device_available"]))
	if t["message"] != nil {
		s.line(paint(muted, value(t["message"])))
	}
}

func (m *model) tableHeight() int { return min(16, max(3, m.height-14)) }

func rowWindow(cursor, count, size int) (int, int) {
	start := min(max(0, cursor-size+1), max(0, count-size))
	return start, min(count, start+size)
}

func rowStyle(selected, focused bool, i int) string {
	switch {
	case selected && focused:
		return focusFace
	case selected:
		return emphasis
	case i%2 == 1:
		return muted
	default:
		return ""
	}
}

func (m *model) drawSubscriptions(s *surface) {
	has := len(m.data.subs) > 0
	disabled := m.busy || !has
	s.heading("Subscriptions")
	s.controls(m.focus, button{"add-sub", "Add", m.busy}, button{"edit-sub", "Edit", disabled},
		button{"use-sub", "Activate", disabled}, button{"refresh-sub", "Refresh", disabled},
		button{"refresh-all", "Refresh all", disabled}, button{"delete-sub", "Delete", disabled})
	if !has {
		s.line("No subscriptions. Choose Add to enter a subscription URL.")
		return
	}
	start, end := rowWindow(m.sub, len(m.data.subs), m.tableHeight())
	s.line(paint(muted, fmt.Sprintf("  Name │ %d–%d of %d", start+1, end, len(m.data.subs))))
	for i := start; i < end; i++ {
		row := m.data.subs[i]
		mark := "○"
		if row["active"] == true {
			mark = "●"
		}
		label := mark + " " + value(row["name"])
		if s.width >= 42 {
			label = pad(label, s.width-16) + " │ " + clip(value(row["updated_at"]), 10)
		}
		s.row(fmt.Sprintf("sub-row-%d", i), label, rowStyle(i == m.sub, m.focus == "sub-table", i))
	}
}

func (m *model) drawNodes(s *surface) {
	g := m.groupRow()
	s.heading("Proxy groups and nodes")
	s.controls(m.focus, button{"group", "Group: " + clip(value(g["name"]), max(8, s.width/3)) + " ▾", m.busy || len(m.groups()) == 0},
		button{"mode", "Mode: " + value(m.data.nodes["mode"]) + " ▾", m.busy || m.data.nodes == nil},
		button{"sort", "Sort: " + value(m.data.nodes["sort_mode"]) + " ▾", m.busy || m.data.nodes == nil})
	rows := m.nodes()
	row := at(rows, m.node)
	waiting := m.data.progress.Running
	s.controls(m.focus, button{"use-node", "Select node", m.busy || row["selectable"] != true},
		button{"test-node", "Test selected", m.busy || waiting || row == nil},
		button{"test-all", "Test all", m.busy || waiting || len(m.groups()) == 0})
	if g == nil {
		s.line("Start the core with an active subscription to see nodes.")
		return
	}
	s.line("In use: " + value(g["now"]) + "  │  " + value(g["type"]))
	if waiting {
		s.line(fmt.Sprintf("Latency tests: %d/%d", m.data.progress.Done, m.data.progress.Total))
	} else if p := m.data.progress.Error; p != nil {
		s.line(paint(badFace, value(p)))
	} else if result, ok := m.data.progress.Result.(map[string]any); ok {
		s.line(fmt.Sprintf("Latency tests: %v succeeded, %v failed", result["tested"], result["failed"]))
	}
	if len(rows) == 0 {
		s.line("No nodes in this group.")
		return
	}
	start, end := rowWindow(m.node, len(rows), m.tableHeight())
	count := fmt.Sprintf("%d–%d of %d", start+1, end, len(rows))
	s.line(paint(muted, pad("  Node  ·  "+count, max(1, s.width-11))+" │ Latency"))
	for i := start; i < end; i++ {
		row := rows[i]
		mark := "○"
		if row["selected"] == true {
			mark = "●"
		}
		delay := "—"
		if n, ok := row["delay"].(int); ok {
			if n < 0 {
				delay = "Timeout"
			} else {
				delay = fmt.Sprintf("%d ms", n)
			}
		}
		label := pad(mark+" "+value(row["node"]), max(1, s.width-11)) + " │ " + delay
		s.row(fmt.Sprintf("node-row-%d", i), label, rowStyle(i == m.node, m.focus == "node-table", i))
	}
}

func (m *model) drawDialog(s *surface) {
	d := m.dialog
	s.line("")
	s.line(paint(brandFace, pad("  "+d.title, s.width)))
	if d.question != "" {
		s.line(safe(d.question))
	}
	for i, opt := range d.options {
		style := emphasis
		if m.focus == optionID(i) {
			style = focusFace
		}
		s.row(optionID(i), "  "+safe(opt.label), style)
	}
	for i := range d.fields {
		f := &d.fields[i]
		s.line("  " + f.label)
		style := emphasis
		if m.focus == fieldID(i) {
			style = focusFace
		}
		s.row(fieldID(i), "  "+fieldView(f, s.width-4, m.focus == fieldID(i)), style)
	}
	if d.problem != "" {
		s.line(paint(badFace, safe(d.problem)))
	}
	buttons := []button{{"cancel", "Cancel", m.busy}}
	if d.save != nil {
		buttons = append(buttons, button{"submit", d.submit, m.busy})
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
	text, style := m.status, emphasis
	if text == "" && m.data.err != nil {
		text, style = m.data.err.Error(), badFace
	}
	if m.failed {
		style = badFace
	}
	if text == "" {
		text = "Ready"
	}
	f.foot.line(paint(style, safe(text)))
	help := "← → Pages  ·  Tab Focus  ·  Enter Activate  ·  r Refresh  ·  q Quit"
	if m.dialog != nil {
		help = "Tab Focus  ·  Enter Confirm  ·  Esc Cancel"
	}
	if width < 65 && m.dialog == nil {
		help = "Tab Focus · Enter · q Quit"
	}
	if m.busy {
		help = "Operation in progress"
	}
	f.foot.line(paint(muted, help))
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
		lines = append(lines, "")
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
	}
	for _, h := range f.body.hits {
		if h.id == target {
			m.scroll = min(m.scroll, h.row)
			m.scroll = max(m.scroll, h.row-f.height+1)
			return
		}
	}
}

func hitAt(hits []hit, x, y int) (hit, bool) {
	for _, h := range hits {
		if h.row == y && x >= h.left && x < h.end {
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
		if id := focusID(h.id); id == "sub-table" || id == "node-table" {
			m.moveRow(delta, "")
			return
		}
	}
	m.scroll = min(max(0, f.scroll+delta), max(0, len(f.body.lines)-f.height))
}
