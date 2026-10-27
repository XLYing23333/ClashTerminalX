package tui

import (
	"fmt"
	"os"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/XLYing23333/ClashTerminalX/internal/app"
	"github.com/charmbracelet/x/ansi"
)

type model struct {
	a                  *app.App
	tab, width, height int
	cursor, group      int
	data               snapshot
	busy               bool
	status             string
	form               string
	fields             []string
	field              int
}
type snapshot struct {
	dashboard, network, nodes map[string]any
	subs                      []map[string]any
	traffic                   map[string]int
	progress                  app.Progress
	core                      app.CoreUpdateStatus
	err                       error
}
type snapshotMsg snapshot
type actionMsg struct {
	err     error
	message string
}
type tickMsg time.Time

func refresh(a *app.App) tea.Cmd {
	return func() tea.Msg {
		s := snapshot{dashboard: a.Dashboard(), network: a.Network(), traffic: a.Traffic(), progress: a.TestProgress(), core: a.CoreUpdateStatus()}
		s.subs, s.err = a.Subscriptions()
		if a.Active() {
			s.nodes, s.err = a.Nodes()
		}
		return snapshotMsg(s)
	}
}
func ticker() tea.Cmd {
	return tea.Tick(1500*time.Millisecond, func(t time.Time) tea.Msg { return tickMsg(t) })
}
func (m model) Init() tea.Cmd { return tea.Batch(refresh(m.a), ticker()) }
func safe(v any) string {
	s := fmt.Sprint(v)
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}
func (m model) action(fn func() error, text string) (tea.Model, tea.Cmd) {
	m.busy = true
	m.status = text + "…"
	return m, func() tea.Msg { return actionMsg{fn(), text} }
}
func (m model) groups() []map[string]any {
	if m.data.nodes == nil {
		return nil
	}
	v, _ := m.data.nodes["groups"].([]map[string]any)
	return v
}
func (m model) nodes() []map[string]any {
	g := m.groups()
	if m.group < 0 || m.group >= len(g) {
		return nil
	}
	v, _ := g[m.group]["nodes"].([]map[string]any)
	return v
}
func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = v.Width
		m.height = v.Height
	case tickMsg:
		return m, tea.Batch(refresh(m.a), ticker())
	case snapshotMsg:
		first := m.data.nodes == nil
		m.data = snapshot(v)
		if first && m.data.nodes != nil {
			for i, g := range m.groups() {
				if g["name"] == m.data.nodes["active_group"] {
					m.group = i
				}
			}
		}
		if v.err != nil && !m.busy {
			m.status = v.err.Error()
		}
		if m.group >= len(m.groups()) {
			m.group = 0
		}
		max := len(m.data.subs)
		if m.tab == 3 {
			max = len(m.nodes())
		}
		if m.cursor >= max {
			m.cursor = 0
		}
	case actionMsg:
		m.busy = false
		if v.err != nil {
			m.status = "Error: " + v.err.Error()
		} else {
			m.status = v.message + " completed."
		}
		return m, refresh(m.a)
	case tea.KeyPressMsg:
		key := v.String()
		if key == "ctrl+c" {
			return m, tea.Quit
		}
		if m.form != "" {
			switch key {
			case "esc":
				m.form = ""
			case "tab":
				m.field = (m.field + 1) % len(m.fields)
			case "shift+tab":
				m.field = (m.field + len(m.fields) - 1) % len(m.fields)
			case "backspace":
				r := []rune(m.fields[m.field])
				if len(r) > 0 {
					m.fields[m.field] = string(r[:len(r)-1])
				}
			case "enter":
				fields := append([]string(nil), m.fields...)
				form := m.form
				m.form = ""
				if form == "subscription" {
					return m.action(func() error { return m.a.SaveSubscription(fields[0], fields[1]) }, "Save subscription")
				}
				if form == "proxy" {
					var port int
					if _, e := fmt.Sscanf(fields[1], "%d", &port); e != nil {
						m.status = "Invalid port"
						return m, nil
					}
					return m.action(func() error { return m.a.ApplyProxy(fields[0], port, fields[2]) }, "Apply proxy")
				}
			default:
				if key == "space" {
					m.fields[m.field] += " "
				} else if len([]rune(key)) == 1 {
					m.fields[m.field] += key
				}
			}
			return m, nil
		}
		if key == "q" {
			return m, tea.Quit
		}
		if m.busy {
			return m, nil
		}
		switch key {
		case "1", "2", "3", "4":
			m.tab = int(key[0] - '1')
			m.cursor = 0
		case "tab":
			m.tab = (m.tab + 1) % 4
			m.cursor = 0
		case "shift+tab":
			m.tab = (m.tab + 3) % 4
			m.cursor = 0
		case "r":
			return m, refresh(m.a)
		case "s":
			return m.action(func() error { return m.a.Service("start") }, "Start core")
		case "x":
			return m.action(func() error { return m.a.Service("stop") }, "Stop core")
		case "R":
			return m.action(func() error { return m.a.Service("restart") }, "Restart core")
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			}
		case "down", "j":
			max := len(m.data.subs)
			if m.tab == 3 {
				max = len(m.nodes())
			}
			if m.cursor+1 < max {
				m.cursor++
			}
		}
		switch m.tab {
		case 0:
			if key == "c" {
				return m.action(func() error {
					info, e := m.a.CheckCoreUpdate()
					if e == nil {
						m.a.SetCoreCheck(info)
					}
					return e
				}, "Check core update")
			}
			if key == "u" {
				return m.action(m.a.StartCoreUpdate, "Update core")
			}
		case 1:
			switch key {
			case "m":
				mode := "tun"
				if m.data.network["mode"] == "tun" {
					mode = "system"
				}
				return m.action(func() error { return m.a.SetNetwork(mode) }, "Switch to "+mode)
			case "p":
				return m.action(func() error { return m.a.SetProxy(true) }, "Enable proxy")
			case "o":
				return m.action(func() error { return m.a.SetProxy(false) }, "Disable proxy")
			case "e":
				c, e := m.a.Store.Config()
				if e != nil {
					m.status = e.Error()
					break
				}
				m.form = "proxy"
				m.fields = []string{c.SystemProxyHost, fmt.Sprint(c.MixedPort), c.SystemProxyNoProxy}
				m.field = 0
			}
		case 2:
			switch key {
			case "a":
				m.form = "subscription"
				m.fields = []string{"", ""}
				m.field = 0
			case "U":
				return m.action(func() error {
					v := m.a.RefreshAll()
					if n, _ := v["failure_count"].(int); n > 0 {
						return fmt.Errorf("%d subscriptions failed", n)
					}
					return nil
				}, "Refresh all subscriptions")
			case "enter", "u", "d":
				if m.cursor >= len(m.data.subs) {
					break
				}
				name := m.data.subs[m.cursor]["name"].(string)
				switch key {
				case "enter":
					return m.action(func() error { return m.a.Activate(name) }, "Activate subscription")
				case "u":
					return m.action(func() error { return m.a.RefreshSubscription(name) }, "Refresh subscription")
				case "d":
					return m.action(func() error { return m.a.DeleteSubscription(name) }, "Delete subscription")
				}
			}
		case 3:
			switch key {
			case "[":
				if m.group > 0 {
					m.group--
					m.cursor = 0
					group := m.groups()[m.group]["name"].(string)
					return m.action(func() error { return m.a.SetGroup(group) }, "Choose group")
				}
			case "]":
				if m.group+1 < len(m.groups()) {
					m.group++
					m.cursor = 0
					group := m.groups()[m.group]["name"].(string)
					return m.action(func() error { return m.a.SetGroup(group) }, "Choose group")
				}
			case "a":
				return m.action(m.a.StartTestAll, "Start batch latency test")
			case "m":
				c, e := m.a.Store.Config()
				if e != nil {
					break
				}
				next := map[string]string{"rule": "global", "global": "direct", "direct": "rule"}[c.ProxyMode]
				return m.action(func() error { return m.a.SetMode(next) }, "Set "+next+" mode")
			case "z":
				c, e := m.a.Store.Config()
				if e != nil {
					break
				}
				next := map[string]string{"latency": "a-z", "a-z": "z-a", "z-a": "latency"}[c.SortMode]
				return m.action(func() error { return m.a.SetSort(next) }, "Sort "+next)
			case "enter", "t":
				nodes := m.nodes()
				if m.cursor >= len(nodes) {
					break
				}
				node := nodes[m.cursor]["node"].(string)
				if key == "t" {
					return m.action(func() error { _, e := m.a.Delay(node, true); return e }, "Test node")
				}
				group := m.groups()[m.group]["name"].(string)
				return m.action(func() error { _, e := m.a.SelectNode(group, node); return e }, "Select node")
			}
		}
	}
	return m, nil
}

func (m model) View() tea.View {
	var b strings.Builder
	b.WriteString("ClashTerminalX " + app.Version + "  ·  Mihomo\n\n")
	tabs := []string{"Dashboard 仪表盘", "Proxy 网络", "Subscriptions 订阅", "Nodes 节点"}
	for i, t := range tabs {
		if m.tab == i {
			fmt.Fprintf(&b, "[%d %s]  ", i+1, t)
		} else {
			fmt.Fprintf(&b, " %d %s   ", i+1, t)
		}
	}
	b.WriteString("\n\n")
	if m.form != "" {
		fmt.Fprintf(&b, "%s — Tab: next field · Enter: save · Esc: cancel\n\n", m.form)
		names := []string{"Name 名称", "URL 地址"}
		if m.form == "proxy" {
			names = []string{"Host", "Port", "No proxy"}
		}
		for i, f := range m.fields {
			mark := " "
			if i == m.field {
				mark = ">"
			}
			fmt.Fprintf(&b, "%s %s: %s\n", mark, names[i], safe(f))
		}
	} else {
		switch m.tab {
		case 0:
			d := m.data.dashboard
			fmt.Fprintf(&b, "Running 运行: %v\nMode 模式: %v / %v\nProxy: %v:%v\nSubscription: %v\nNode: %s\nCore: %s\n\n↑ %d B/s  ↓ %d B/s\n\nData: %s\n", d["active"], d["mode"], d["network_mode"], d["proxy_host"], d["proxy_port"], d["subscription"], safe(d["node"]), safe(d["core_version"]), m.data.traffic["up"], m.data.traffic["down"], safe(m.a.Store.Paths.Home))
			fmt.Fprintf(&b, "\n[c] Check core update  [u] Update core\nCore update: %s\n", safe(m.data.core.Phase))
			if m.data.core.Release != nil {
				fmt.Fprintf(&b, "Latest: %s  Available: %v\n", safe(m.data.core.Release.Latest), m.data.core.Release.Available)
			}
			if m.data.core.Error != "" {
				fmt.Fprintf(&b, "%s\n", safe(m.data.core.Error))
			}
		case 1:
			n := m.data.network
			p, _ := n["proxy"].(map[string]any)
			t, _ := n["tun"].(map[string]any)
			fmt.Fprintf(&b, "Network mode: %s\nProxy enabled: %v  Listening: %v\nHost: %s  Port: %v\nNo proxy: %s\nEnvironment: %s\n\nTUN enabled: %v  Device: %v\n%s\n\n[m] System/TUN  [e] Edit  [p] Enable  [o] Disable\n", safe(n["mode"]), p["enabled"], p["port_listening"], safe(p["host"]), p["port"], safe(p["no_proxy"]), safe(p["env_file"]), t["enabled"], t["device_available"], safe(t["message"]))
		case 2:
			b.WriteString("[a] Add/replace  [Enter] Activate  [u] Refresh  [U] Refresh all  [d] Delete\n\n")
			start, end := window(m.cursor, len(m.data.subs), m.height-13)
			for i := start; i < end; i++ {
				s := m.data.subs[i]
				mark := " "
				if i == m.cursor {
					mark = ">"
				}
				active := " "
				if s["active"] == true {
					active = "*"
				}
				fmt.Fprintf(&b, "%s%s %s  %s\n", mark, active, safe(s["name"]), safe(s["url"]))
			}
			if len(m.data.subs) == 0 {
				b.WriteString("No subscriptions. Press a to add one.\n")
			}
		case 3:
			b.WriteString("[ / ] Group  [Enter] Select  [t] Test  [a] Test all  [m] Mode  [z] Sort\n\n")
			groups := m.groups()
			if len(groups) > 0 && m.group < len(groups) {
				g := groups[m.group]
				fmt.Fprintf(&b, "%s (%s) → %s\n\n", safe(g["name"]), safe(g["type"]), safe(g["now"]))
				nodes := m.nodes()
				start, end := window(m.cursor, len(nodes), m.height-16)
				for i := start; i < end; i++ {
					n := nodes[i]
					mark := " "
					if i == m.cursor {
						mark = ">"
					}
					sel := " "
					if n["selected"] == true {
						sel = "*"
					}
					delay := "—"
					if n["delay"] != nil {
						delay = fmt.Sprint(n["delay"]) + " ms"
					}
					fmt.Fprintf(&b, "%s%s %s  %s\n", mark, sel, safe(n["node"]), delay)
				}
			} else {
				b.WriteString("Start core and activate a subscription to see nodes.\n")
			}
			p := m.data.progress
			if p.Running {
				fmt.Fprintf(&b, "\nLatency test: %d/%d\n", p.Done, p.Total)
			} else if p.Result != nil {
				fmt.Fprintf(&b, "\n%s\n", safe(p.Result))
			}
		}
	}
	fmt.Fprintf(&b, "\n%s\n\n[r] Refresh  [s] Start  [x] Stop  [R] Restart  [q] Quit  [Tab] Page\n", safe(m.status))
	lines := strings.Split(b.String(), "\n")
	for i, line := range lines {
		lines[i] = ansi.Truncate(line, max(10, m.width), "…")
	}
	if len(lines) > max(8, m.height) {
		lines = append(lines[:max(5, m.height-3)], lines[len(lines)-3:]...)
	}
	view := tea.NewView(strings.Join(lines, "\n"))
	view.AltScreen = true
	return view
}
func window(cursor, total, height int) (int, int) {
	if height < 3 {
		height = 3
	}
	start := 0
	if cursor >= height {
		start = cursor - height + 1
	}
	end := start + height
	if end > total {
		end = total
	}
	return start, end
}
func Run(a *app.App) error {
	if os.Geteuid() != 0 {
		return fmt.Errorf("run the TUI with sudo clashtx")
	}
	_, e := tea.NewProgram(model{a: a, width: 80, height: 24, status: "Ready"}).Run()
	if a.CoreUpdateStatus().Running {
		fmt.Fprintln(os.Stderr, "Waiting for the core update to finish…")
		a.WaitCoreUpdate()
	}
	return e
}
