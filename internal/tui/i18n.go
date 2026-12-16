package tui

func (m *model) isZH() bool { return m.lang == "zh" }

func (m *model) tr(en, zh string) string {
	if m.isZH() {
		return zh
	}
	return en
}

func (m *model) pageLabels(compact bool) []string {
	if m.isZH() {
		return []string{"仪表盘", "代理", "订阅", "节点", "规则"}
	}
	if compact {
		return shortPages
	}
	return pages
}
