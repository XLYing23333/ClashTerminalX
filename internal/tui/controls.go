package tui

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
)

type option struct {
	label, value string
}

type dialog struct {
	title, question, submit, problem string
	fields                           []field
	options                          []option
	choose                           func(string) tea.Cmd
	save                             func() tea.Cmd
	parentFocus                      string
	parentScroll                     int
}

type field struct {
	label  string
	text   []rune
	pos    int
	masked bool
}

func newField(label, text string, masked bool) field {
	runes := []rune(text)
	return field{label: label, text: runes, pos: len(runes), masked: masked}
}

func (f *field) insert(text string) {
	// Single-line fields accept bracketed paste without executing pasted keys.
	runes := []rune(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, text))
	room := 16384 - len(f.text)
	if room <= 0 {
		return
	}
	runes = runes[:min(room, len(runes))]
	end := append([]rune(nil), f.text[f.pos:]...)
	f.text = append(append(f.text[:f.pos], runes...), end...)
	f.pos += len(runes)
}

func (f *field) key(k tea.KeyPressMsg) {
	switch k.String() {
	case "left":
		f.pos = max(0, f.pos-1)
	case "right":
		f.pos = min(len(f.text), f.pos+1)
	case "home", "ctrl+a":
		f.pos = 0
	case "end", "ctrl+e":
		f.pos = len(f.text)
	case "backspace":
		if f.pos > 0 {
			f.text = append(f.text[:f.pos-1], f.text[f.pos:]...)
			f.pos--
		}
	case "delete":
		if f.pos < len(f.text) {
			f.text = append(f.text[:f.pos], f.text[f.pos+1:]...)
		}
	case "ctrl+u":
		f.text, f.pos = nil, 0
	default:
		f.insert(k.Text)
	}
}

func (m *model) activeField() *field {
	if m.dialog != nil {
		for i := range m.dialog.fields {
			if m.focus == fieldID(i) {
				return &m.dialog.fields[i]
			}
		}
	}
	return nil
}

func fieldID(i int) string  { return fmt.Sprintf("field-%d", i) }
func optionID(i int) string { return fmt.Sprintf("option-%d", i) }

func (m *model) show(d *dialog, focus string) {
	d.parentFocus, d.parentScroll = m.focus, m.scroll
	m.dialog, m.focus, m.scroll = d, focus, 0
	m.revealFocus()
}

func (m *model) dismiss() {
	if m.dialog != nil {
		m.focus, m.scroll, m.dialog = m.dialog.parentFocus, m.dialog.parentScroll, nil
		m.revealFocus()
	}
}

func (m *model) choose(title string, options []option, current string, fn func(string) tea.Cmd) {
	if len(options) == 0 {
		return
	}
	d := &dialog{title: title, options: options, choose: fn}
	i := 0
	for j, opt := range options {
		if opt.value == current {
			i = j
			break
		}
	}
	m.show(d, optionID(i))
}

func (m *model) confirm(title, question, label string, fn func() tea.Cmd) {
	m.show(&dialog{title: title, question: question, submit: label, save: fn}, "cancel")
}

func (m *model) action(label string, fn func() error) tea.Cmd {
	return m.runAction(label, func() actionMsg { return actionMsg{label: label, err: fn()} })
}

func (m *model) runAction(label string, fn func() actionMsg) tea.Cmd {
	m.busy, m.failed, m.status = true, false, label+"…"
	if m.dialog != nil {
		m.dialog.problem = ""
	}
	return func() tea.Msg { return fn() }
}

func (m *model) editSubscription(add bool) {
	d := &dialog{title: "Add subscription", submit: "Save"}
	var original, currentURL string
	if !add {
		row := at(m.data.subs, m.sub)
		original, currentURL = name(row, "name"), name(row, "url")
		d.title = "Edit subscription"
		d.question = original
	}
	d.fields = []field{newField("Name", original, false), newField("Subscription URL", currentURL, true)}
	if !add {
		d.fields = d.fields[1:]
	}
	d.save = func() tea.Cmd {
		label, urlIndex := original, 0
		if add {
			label, urlIndex = strings.TrimSpace(string(d.fields[0].text)), 1
		}
		raw := strings.TrimSpace(string(d.fields[urlIndex].text))
		if label == "" {
			d.problem = "Enter a subscription name."
			m.focus = fieldID(0)
			return nil
		}
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			d.problem = "Enter a valid HTTP or HTTPS URL."
			m.focus = fieldID(urlIndex)
			return nil
		}
		return m.action("Save subscription", func() error { return m.a.SaveSubscription(label, raw) })
	}
	m.show(d, fieldID(0))
}

func (m *model) editProxy() {
	p, _ := m.data.network["proxy"].(map[string]any)
	d := &dialog{title: "System proxy settings", submit: "Apply", fields: []field{
		newField("Host", name(p, "host"), false),
		newField("Port", value(p["port"]), false),
		newField("No proxy", name(p, "no_proxy"), false),
	}}
	d.save = func() tea.Cmd {
		host := strings.TrimSpace(string(d.fields[0].text))
		port, err := strconv.Atoi(strings.TrimSpace(string(d.fields[1].text)))
		noProxy := strings.TrimSpace(string(d.fields[2].text))
		if err != nil || port < 1 || port > 65535 {
			d.problem = "Enter a port from 1 to 65535."
			m.focus = fieldID(1)
			return nil
		}
		return m.action("Apply proxy", func() error { return m.a.ApplyProxy(host, port, noProxy) })
	}
	m.show(d, fieldID(0))
}

func (m *model) editAddRule() {
	kind := m.currentRuleKind()
	title := "Add DIRECT rule (direct.txt)"
	if kind == "proxy" {
		title = "Add PROXY rule (proxy.txt)"
	}
	d := &dialog{
		title:    title,
		question: "Examples: example.com, =exact.host, ~keyword, 10.0.0.0/8, @geosite:cn, @geoip:cn",
		submit:   "Add",
		fields:   []field{newField("Rule entry", "", false)},
	}
	d.save = func() tea.Cmd {
		entry := strings.TrimSpace(string(d.fields[0].text))
		if entry == "" {
			d.problem = "Enter a rule entry."
			m.focus = fieldID(0)
			return nil
		}
		if kind == "proxy" {
			return m.action("Add PROXY rule", func() error { return m.a.AddProxyEntry(entry) })
		}
		return m.action("Add DIRECT rule", func() error { return m.a.AddDirectEntry(entry) })
	}
	m.show(d, fieldID(0))
}

func (m *model) activate(id string) tea.Cmd {
	if m.busy {
		return nil
	}
	if d := m.dialog; d != nil {
		var cmd tea.Cmd
		switch id {
		case "cancel":
			m.dismiss()
		case "submit":
			cmd = d.save()
		default:
			for i, opt := range d.options {
				if id == optionID(i) {
					m.dismiss()
					return d.choose(opt.value)
				}
			}
		}
		m.revealFocus()
		return cmd
	}
	return m.activatePage(id)
}

func (m *model) activatePage(id string) tea.Cmd {
	if id == "" {
		return nil
	}
	// Quick keys and focused controls share the same availability checks.
	for _, h := range m.body(max(1, m.width)).hits {
		if h.id == id && h.disabled {
			return nil
		}
	}
	sub := name(at(m.data.subs, m.sub), "name")
	row := at(m.nodes(), m.node)
	node, group := name(row, "node"), m.group

	switch id {
	case "refresh":
		return m.requestRefresh()
	case "quit":
		return tea.Quit
	case "start", "stop", "restart":
		action := id
		label := map[string]string{"start": "Start core", "stop": "Stop core", "restart": "Restart core"}[id]
		return m.action(label, func() error { return m.a.Service(action) })
	case "check-ai":
		return m.runAction(m.tr("Check AI connectivity", "AI 连通性诊断"), func() actionMsg {
			probes, err := m.a.CheckAI()
			return actionMsg{label: m.tr("Check AI connectivity", "AI 连通性诊断"), err: err, aiProbes: probes}
		})
	case "toggle-lang":
		if m.isZH() {
			m.lang = "en"
			m.status = "Switched language to English."
		} else {
			m.lang = "zh"
			m.status = "已切换界面语言为简体中文。"
		}
		m.failed = false
		if m.a != nil {
			lang := m.lang
			go func() { _ = m.a.SetLanguage(lang) }()
		}
		return nil
	case "rule-direct":
		m.ruleKind, m.ruleIdx = "direct", 0
	case "rule-proxy":
		m.ruleKind, m.ruleIdx = "proxy", 0
	case "add-rule":
		m.editAddRule()
	case "del-rule":
		entries := m.currentRules()
		if m.ruleIdx >= 0 && m.ruleIdx < len(entries) {
			entry := entries[m.ruleIdx]
			kind := m.currentRuleKind()
			m.confirm("Delete rule", fmt.Sprintf("Remove %q from %s.txt?", safe(entry), kind), "Delete", func() tea.Cmd {
				m.dismiss()
				if kind == "proxy" {
					return m.action("Remove PROXY rule", func() error { return m.a.RemoveProxyEntry(entry) })
				}
				return m.action("Remove DIRECT rule", func() error { return m.a.RemoveDirectEntry(entry) })
			})
		}
	case "preset-cn":
		return m.action("Apply LAN+CN DIRECT preset", func() error { _, err := m.a.ApplyDirectPreset("cn"); return err })
	case "preset-ai":
		return m.action("Apply AI PROXY preset", func() error { _, err := m.a.ApplyProxyPreset("ai"); return err })
	case "reload-rules":
		return m.action("Reload rules", m.a.ReloadDirect)
	case "check-core":
		return m.action("Check core update", func() error {
			info, err := m.a.CheckCoreUpdate()
			if err == nil {
				m.a.SetCoreCheck(info)
			}
			return err
		})
	case "update-core":
		if !m.data.core.Running {
			m.confirm("Update Mihomo", "The core may restart during the update.", "Update", func() tea.Cmd {
				m.dismiss()
				return m.action("Begin core update", m.a.StartCoreUpdate)
			})
		}
	case "system", "tun":
		return m.action("Switch network mode", func() error { return m.a.SetNetwork(id) })
	case "proxy-on", "proxy-off":
		return m.action("Change system proxy", func() error { return m.a.SetProxy(id == "proxy-on") })
	case "edit-proxy":
		m.editProxy()
	case "add-sub":
		m.editSubscription(true)
	case "edit-sub":
		if sub != "" {
			m.editSubscription(false)
		}
	case "use-sub":
		if sub != "" {
			return m.action("Activate subscription", func() error { return m.a.Activate(sub) })
		}
	case "refresh-sub":
		if sub != "" {
			return m.action("Refresh subscription", func() error { return m.a.RefreshSubscription(sub) })
		}
	case "refresh-all":
		return m.action("Refresh all subscriptions", func() error {
			result := m.a.RefreshAll()
			if message, ok := result["error"].(string); ok {
				return fmt.Errorf("%s", message)
			}
			if count, _ := result["failure_count"].(int); count > 0 {
				return fmt.Errorf("%d subscriptions failed to refresh", count)
			}
			return nil
		})
	case "delete-sub":
		if sub != "" {
			m.confirm("Delete subscription", fmt.Sprintf("Delete %q?", safe(sub)), "Delete", func() tea.Cmd {
				m.dismiss()
				return m.action("Delete subscription", func() error { return m.a.DeleteSubscription(sub) })
			})
		}
	case "group":
		var options []option
		for _, g := range m.groups() {
			groupName := name(g, "name")
			options = append(options, option{groupName, groupName})
		}
		m.choose("Proxy group", options, group, m.selectGroup)
	case "mode":
		options := []option{{"Rule", "rule"}, {"Global", "global"}, {"Direct", "direct"}}
		m.choose("Routing mode", options, name(m.data.nodes, "mode"), func(mode string) tea.Cmd {
			return m.action("Change routing mode", func() error { return m.a.SetMode(mode) })
		})
	case "sort":
		options := []option{{"Latency", "latency"}, {"Name A–Z", "a-z"}, {"Name Z–A", "z-a"}}
		m.choose("Sort nodes", options, name(m.data.nodes, "sort_mode"), func(sort string) tea.Cmd {
			return m.action("Sort nodes", func() error { return m.a.SetSort(sort) })
		})
	case "use-node":
		if node != "" && row["selectable"] == true {
			return m.action("Select node", func() error { _, err := m.a.SelectNode(group, node); return err })
		}
	case "test-node":
		if node != "" && !m.data.progress.Running {
			return m.action("Test node", func() error { _, err := m.a.Delay(node, true); return err })
		}
	case "test-all":
		if len(m.groups()) > 0 && !m.data.progress.Running {
			return m.action("Start latency tests", m.a.StartTestAll)
		}
	}
	return nil
}

func (m *model) selectGroup(group string) tea.Cmd {
	return m.runAction("Choose proxy group", func() actionMsg {
		return actionMsg{label: "Choose proxy group", err: m.a.SetGroup(group), group: group}
	})
}

func (m *model) key(k tea.KeyPressMsg) tea.Cmd {
	key := k.String()
	if key == "ctrl+c" {
		if m.busy {
			return nil
		}
		return tea.Quit
	}
	if m.dialog != nil {
		return m.dialogKey(k)
	}
	switch key {
	case "1", "2", "3", "4", "5":
		m.setPage(page(key[0] - '1'))
	case "tab":
		m.moveFocus(1)
	case "shift+tab":
		m.moveFocus(-1)
	case "left", "right":
		delta := 1
		if key == "left" {
			delta = -1
		}
		if strings.HasPrefix(m.focus, "tab-") {
			m.setPage(page((int(m.page) + delta + len(pages)) % len(pages)))
		} else {
			m.moveFocus(delta)
		}
	case "up", "k", "down", "j", "pgup", "pgdown", "home", "end":
		m.navigateRows(key)
	case "enter", "space", " ":
		switch m.focus {
		case "sub-table":
			return m.activate("use-sub")
		case "node-table":
			return m.activate("use-node")
		default:
			return m.activate(m.focus)
		}
	case "q":
		return m.activate("quit")
	case "r":
		return m.activate("refresh")
	case "s":
		return m.activate("start")
	case "x":
		return m.activate("stop")
	case "R":
		return m.activate("restart")
	case "L":
		return m.activate("toggle-lang")
	default:
		switch m.page {
		case dashboard:
			return m.activate(map[string]string{"c": "check-core", "u": "update-core", "i": "check-ai"}[key])
		case network:
			if key == "m" {
				if m.data.network["mode"] == "tun" {
					return m.activate("system")
				}
				return m.activate("tun")
			}
			return m.activate(map[string]string{"e": "edit-proxy", "p": "proxy-on", "o": "proxy-off"}[key])
		case subscriptions:
			return m.activate(map[string]string{"a": "add-sub", "e": "edit-sub", "u": "refresh-sub", "U": "refresh-all", "d": "delete-sub"}[key])
		case nodes:
			if key == "[" || key == "]" {
				groups := m.groups()
				i := lookup(groups, "name", m.group)
				if key == "[" {
					i--
				} else {
					i++
				}
				if target := name(at(groups, i), "name"); target != "" && !m.busy {
					return m.selectGroup(target)
				}
			}
			return m.activate(map[string]string{"g": "group", "m": "mode", "z": "sort", "t": "test-node", "a": "test-all"}[key])
		case rulesPage:
			return m.activate(map[string]string{"a": "add-rule", "d": "del-rule", "c": "preset-cn", "p": "preset-ai", "l": "reload-rules"}[key])
		}
	}
	return nil
}

func (m *model) dialogKey(k tea.KeyPressMsg) tea.Cmd {
	if m.busy {
		return nil
	}
	switch k.String() {
	case "esc":
		m.dismiss()
	case "tab":
		m.moveFocus(1)
	case "shift+tab":
		m.moveFocus(-1)
	case "enter":
		if m.activeField() != nil {
			return m.activate("submit")
		}
		return m.activate(m.focus)
	case "up", "down":
		if k.String() == "up" {
			m.moveFocus(-1)
		} else {
			m.moveFocus(1)
		}
	default:
		if f := m.activeField(); f != nil {
			f.key(k)
		} else if k.Code == tea.KeySpace {
			return m.activate(m.focus)
		} else if k.String() == "left" || k.String() == "right" {
			if k.String() == "left" {
				m.moveFocus(-1)
			} else {
				m.moveFocus(1)
			}
		}
	}
	return nil
}

func (m *model) navigateRows(key string) {
	delta := map[string]int{"up": -1, "k": -1, "down": 1, "j": 1, "pgup": -m.tableHeight(), "pgdown": m.tableHeight()}[key]
	if m.page == subscriptions && len(m.data.subs) > 0 || m.page == nodes && len(m.nodes()) > 0 || m.page == rulesPage && len(m.currentRules()) > 0 {
		m.moveRow(delta, key)
		return
	}
	m.moveFocus(delta)
}

func (m *model) moveRow(delta int, key string) {
	index, count, focus := &m.sub, len(m.data.subs), "sub-table"
	if m.page == nodes {
		index, count, focus = &m.node, len(m.nodes()), "node-table"
	} else if m.page == rulesPage {
		index, count, focus = &m.ruleIdx, len(m.currentRules()), "rule-table"
	}
	if count == 0 {
		return
	}
	switch key {
	case "home":
		*index = 0
	case "end":
		*index = count - 1
	default:
		if m.focus == focus || key != "down" && key != "j" {
			*index = min(max(0, *index+delta), count-1)
		}
	}
	m.focus = focus
	m.revealFocus()
}
