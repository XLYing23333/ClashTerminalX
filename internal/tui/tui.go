package tui

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/XLYing23333/ClashTerminalX/internal/app"
	"github.com/charmbracelet/x/ansi"
	"golang.org/x/sys/unix"
)

type page int

const (
	dashboard page = iota
	network
	subscriptions
	nodes
	rulesPage
)

var pages = []string{"Dashboard", "Proxy", "Subscriptions", "Nodes", "Rules"}
var shortPages = []string{"Home", "Proxy", "Subs", "Nodes", "Rules"}

type model struct {
	a *app.App

	page          page
	width, height int
	focus         string
	scroll        int
	sub, node     int
	ruleIdx       int
	ruleKind      string // "direct" or "proxy"
	lang          string // "en" or "zh"
	group         string
	dialog        *dialog
	data          snapshot
	aiProbes      []app.AIProbe
	tx, rx        []int
	now           time.Time
	busy          bool
	refreshing    bool
	refreshAgain  bool
	status        string
	failed        bool
}

type snapshot struct {
	dashboard, network, nodes map[string]any
	subs                      []map[string]any
	directEntries             []string
	proxyEntries              []string
	traffic                   map[string]int
	progress                  app.Progress
	core                      app.CoreUpdateStatus
	err                       error
}

type snapshotMsg snapshot
type actionMsg struct {
	label    string
	err      error
	group    string
	aiProbes []app.AIProbe
}
type tickMsg time.Time

func refresh(a *app.App) tea.Cmd {
	return func() tea.Msg {
		s := snapshot{
			dashboard: a.Dashboard(),
			network:   a.Network(),
			progress:  a.TestProgress(),
			core:      a.CoreUpdateStatus(),
		}
		s.subs, s.err = a.Subscriptions()
		s.directEntries, _ = a.DirectEntries()
		s.proxyEntries, _ = a.ProxyEntries()
		if s.dashboard["active"] == true {
			s.traffic = a.Traffic()
			var err error
			s.nodes, err = a.Nodes()
			if s.err == nil {
				s.err = err
			}
		}
		return snapshotMsg(s)
	}
}

func ticker() tea.Cmd {
	return tea.Tick(1500*time.Millisecond, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *model) Init() tea.Cmd {
	m.now = time.Now()
	return tea.Batch(m.requestRefresh(), ticker())
}

func (m *model) requestRefresh() tea.Cmd {
	if m.a == nil {
		return nil
	}
	if m.refreshing {
		m.refreshAgain = true
		return nil
	}
	m.refreshing = true
	return refresh(m.a)
}

func safe(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, ansi.Strip(s))
}

func value(v any) string {
	switch x := v.(type) {
	case nil:
		return "—"
	case *string:
		if x != nil {
			return value(*x)
		}
	case string:
		if s := safe(x); s != "" {
			return s
		}
	default:
		return safe(fmt.Sprint(x))
	}
	return "—"
}

func name(row map[string]any, key string) string {
	s, _ := row[key].(string)
	return s
}

func at(rows []map[string]any, i int) map[string]any {
	if i < 0 || i >= len(rows) {
		return nil
	}
	return rows[i]
}

func lookup(rows []map[string]any, key, wanted string) int {
	return slices.IndexFunc(rows, func(row map[string]any) bool { return name(row, key) == wanted })
}

func keepRow(rows []map[string]any, key, selected string, index int) int {
	if i := lookup(rows, key, selected); i >= 0 {
		return i
	}
	return max(0, min(index, len(rows)-1))
}

func (m *model) groups() []map[string]any {
	rows, _ := m.data.nodes["groups"].([]map[string]any)
	return rows
}

func (m *model) groupRow() map[string]any {
	groups := m.groups()
	return at(groups, lookup(groups, "name", m.group))
}

func (m *model) nodes() []map[string]any {
	rows, _ := m.groupRow()["nodes"].([]map[string]any)
	return rows
}

func (m *model) currentRuleKind() string {
	if m.ruleKind == "proxy" {
		return "proxy"
	}
	return "direct"
}

func (m *model) currentRules() []string {
	if m.currentRuleKind() == "proxy" {
		return m.data.proxyEntries
	}
	return m.data.directEntries
}

func (m *model) applySnapshot(data snapshot) {
	selectedSub := name(at(m.data.subs, m.sub), "name")
	selectedNode := name(at(m.nodes(), m.node), "node")
	m.data = data
	if m.lang == "" {
		if l, ok := data.dashboard["language"].(string); ok && (l == "zh" || l == "en") {
			m.lang = l
		}
	}
	if lookup(m.groups(), "name", m.group) < 0 {
		m.group = name(data.nodes, "active_group")
		if lookup(m.groups(), "name", m.group) < 0 {
			m.group = name(at(m.groups(), 0), "name")
		}
	}
	m.sub = keepRow(m.data.subs, "name", selectedSub, m.sub)
	m.node = keepRow(m.nodes(), "node", selectedNode, m.node)
	rules := m.currentRules()
	if len(rules) == 0 {
		m.ruleIdx = 0
	} else {
		m.ruleIdx = max(0, min(m.ruleIdx, len(rules)-1))
	}
	m.tx = appendSample(m.tx, data.traffic["up"])
	m.rx = appendSample(m.rx, data.traffic["down"])
}

func appendSample(history []int, n int) []int {
	const limit = 64
	if len(history) == limit {
		copy(history, history[1:])
		history = history[:limit-1]
	}
	return append(history, n)
}

func (m *model) setPage(p page) {
	m.page, m.scroll, m.focus = p, 0, fmt.Sprintf("tab-%d", p)
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = v.Width, v.Height
		m.revealFocus()
	case tickMsg:
		m.now = time.Time(v)
		if !m.refreshing {
			return m, tea.Batch(ticker(), m.requestRefresh())
		}
		return m, ticker()
	case snapshotMsg:
		m.refreshing = false
		m.applySnapshot(snapshot(v))
		if m.focus == "sub-table" || m.focus == "node-table" || m.focus == "rule-table" {
			m.revealFocus()
		}
		if m.refreshAgain {
			m.refreshAgain = false
			return m, m.requestRefresh()
		}
	case actionMsg:
		m.busy = false
		m.failed = v.err != nil
		if v.aiProbes != nil {
			m.aiProbes = v.aiProbes
		}
		if v.err == nil {
			if v.group != "" {
				m.group, m.node = v.group, 0
			}
			m.status = v.label + " complete."
			m.dismiss()
		} else if m.dialog != nil && len(m.dialog.fields) > 0 {
			m.dialog.problem = v.err.Error()
			m.status = "Review the form."
		} else {
			m.status = v.err.Error()
		}
		return m, m.requestRefresh()
	case tea.KeyPressMsg:
		return m, m.key(v)
	case tea.PasteMsg:
		if f := m.activeField(); f != nil && !m.busy {
			f.insert(v.Content)
		}
	case tea.MouseClickMsg:
		if v.Button == tea.MouseLeft {
			return m, m.click(v.X, v.Y)
		}
	case tea.MouseWheelMsg:
		switch v.Button {
		case tea.MouseWheelUp:
			m.wheel(v.X, v.Y, -3)
		case tea.MouseWheelDown:
			m.wheel(v.X, v.Y, 3)
		}
	}
	return m, nil
}

func terminal(file *os.File) bool {
	_, err := unix.IoctlGetTermios(int(file.Fd()), unix.TCGETS)
	return err == nil
}

func Run(a *app.App) error {
	if !terminal(os.Stdin) || !terminal(os.Stdout) {
		return fmt.Errorf("the TUI needs an interactive terminal (for SSH, use ssh -t); use clashtx help for commands")
	}
	lang := "en"
	if c, err := a.Store.Config(); err == nil && (c.Language == "zh" || c.Language == "en") {
		lang = c.Language
	}
	m := &model{a: a, width: 100, height: 30, focus: "tab-0", ruleKind: "direct", lang: lang, now: time.Now()}
	_, err := tea.NewProgram(m, tea.WithInput(os.Stdin)).Run()
	if a.CoreUpdateStatus().Running {
		fmt.Fprintln(os.Stderr, "Waiting for the core update to finish…")
		a.WaitCoreUpdate()
	}
	return err
}
