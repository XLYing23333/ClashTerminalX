package tui

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Atom One Dark palette tuned so TrueColor looks crisp while ANSI256/ANSI16 downsampling
// over SSH (when COLORTERM is unset) maps strictly to neutral dark grays (234-238) instead of navy blue (17).
var (
	colScreenBG   = lipgloss.Color("#282a2e")
	colCardBG     = lipgloss.Color("#1d1f24")
	colZebraBG    = lipgloss.Color("#24262a")
	colRowSelBG   = lipgloss.Color("#323b4a")
	colRowFocusBG = lipgloss.Color("#384252")

	colTextMain   = lipgloss.Color("#abb2bf")
	colTextBright = lipgloss.Color("#e6edf3")
	colTextMuted  = lipgloss.Color("#5c6370")
	colTextDark   = lipgloss.Color("#11161d")

	colBrandBorder = lipgloss.Color("#528bff")
	colCardBorder  = lipgloss.Color("#3e4451")
	colBlue        = lipgloss.Color("#61afef")
	colPrimaryBG   = lipgloss.Color("#1f6feb")
	colPrimaryFoc  = lipgloss.Color("#4a90ff")
	colGreen       = lipgloss.Color("#98c379")
	colSuccessBG   = lipgloss.Color("#38b861")
	colSuccessFoc  = lipgloss.Color("#52d67a")
	colRed         = lipgloss.Color("#e06c75")
	colErrorBG     = lipgloss.Color("#c94053")
	colErrorFoc    = lipgloss.Color("#e55b6e")
	colYellow      = lipgloss.Color("#e5c07b")
	colWarningBG   = lipgloss.Color("#e5991d")
	colWarningFoc  = lipgloss.Color("#f5b23b")
	colCyan        = lipgloss.Color("#56b6c2")
	colInfoBG      = lipgloss.Color("#3a9ba5")
	colInfoFoc     = lipgloss.Color("#56b6c2")
	colMagenta     = lipgloss.Color("#c678dd")
	colDisabledBG  = lipgloss.Color("#323842")
)

// True-color ANSI background sequences to guarantee 100% opaque rendering on transparent terminals
// while downsampling cleanly to neutral dark grays on 256-color SSH sessions.
const (
	bgScreenSeq   = "\x1b[48;2;40;42;46m"
	bgCardSeq     = "\x1b[48;2;29;31;36m"
	bgZebraSeq    = "\x1b[48;2;36;38;42m"
	bgRowSelSeq   = "\x1b[48;2;50;59;74m"
	bgRowFocusSeq = "\x1b[48;2;56;66;82m"
	sgrReset      = "\x1b[0m"
)

// fillOpaqueBG pads text to exact width and re-applies bgSeq after any internal ANSI reset,
// eliminating transparent gaps in transparent terminals.
func fillOpaqueBG(text string, width int, bgSeq string) string {
	if width < 1 {
		return ""
	}
	padded := pad(text, width)
	replaced := strings.ReplaceAll(padded, "\x1b[0m", "\x1b[0m"+bgSeq)
	replaced = strings.ReplaceAll(replaced, "\x1b[m", "\x1b[m"+bgSeq)
	return bgSeq + replaced + sgrReset
}

type btnVariant int

const (
	varPrimary btnVariant = iota
	varSuccess
	varError
	varWarning
	varInfo
)

var (
	stMain    = lipgloss.NewStyle().Foreground(colTextMain)
	stBright  = lipgloss.NewStyle().Foreground(colTextBright).Bold(true)
	stMuted   = lipgloss.NewStyle().Foreground(colTextMuted)
	stTitle   = lipgloss.NewStyle().Foreground(colBlue).Bold(true)
	stGreen   = lipgloss.NewStyle().Foreground(colGreen).Bold(true)
	stRed     = lipgloss.NewStyle().Foreground(colRed).Bold(true)
	stYellow  = lipgloss.NewStyle().Foreground(colYellow).Bold(true)
	stCyan    = lipgloss.NewStyle().Foreground(colCyan).Bold(true)
	stMagenta = lipgloss.NewStyle().Foreground(colMagenta).Bold(true)
	stBlue    = lipgloss.NewStyle().Foreground(colBlue).Bold(true)
)

var shanghaiLoc = loadShanghaiLoc()

func loadShanghaiLoc() *time.Location {
	if loc, err := time.LoadLocation("Asia/Shanghai"); err == nil {
		return loc
	}
	return time.FixedZone("CST", 8*3600)
}

func formatShanghaiTime(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "—" {
		return "never"
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return clip(raw, 19)
	}
	return t.In(shanghaiLoc).Format("2006-01-02 15:04:05")
}

func formatDelayCell(delay any, width int, zh bool) string {
	text := "-"
	st := stMuted
	if n, ok := delay.(int); ok {
		switch {
		case n < 0:
			if zh {
				text = "超时"
			} else {
				text = "Timeout"
			}
			st = stRed
		case n <= 150:
			text = fmt.Sprintf("%d ms", n)
			st = stGreen
		case n <= 400:
			text = fmt.Sprintf("%d ms", n)
			st = stYellow
		default:
			text = fmt.Sprintf("%d ms", n)
			st = stRed
		}
	}
	text = clip(text, width)
	padLeft := max(0, width-ansi.StringWidth(text))
	return strings.Repeat(" ", padLeft) + st.Render(text)
}

func formatStatusBar(message string, failed bool, width int, zh bool) string {
	lower := strings.ToLower(message)
	prefix := stCyan.Render(" ℹ INFO ")
	if zh {
		prefix = stCyan.Render(" ℹ 信息 ")
	}
	switch {
	case failed || containsAny(lower, "failed", "unable", "error", "must", "missing", "invalid", "requires root", "refusing", "失败", "错误"):
		if zh {
			prefix = stRed.Render(" ❌ 失败 ")
		} else {
			prefix = stRed.Render(" ❌ FAILED ")
		}
	case containsAny(lower, "select ", "not listening", "reload failed", "unavailable", "review", "请先", "检查"):
		if zh {
			prefix = stYellow.Render(" ⚠ 提示 ")
		} else {
			prefix = stYellow.Render(" ⚠ NOTICE ")
		}
	case containsAny(lower, "started", "stopped", "restarted", "saved", "enabled", "disabled", "updated", "deleted", "using", "selected", "complete", "switched", "loaded", "refreshed", "applied", "reloaded", "added", "removed", "完成", "已切换"):
		if zh {
			prefix = stGreen.Render(" ✅ 成功 ")
		} else {
			prefix = stGreen.Render(" ✅ SUCCESS ")
		}
	}
	content := prefix + stMain.Render(safe(message))
	return fillOpaqueBG(content, width, bgCardSeq)
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func buttonColors(v btnVariant, focused, disabled bool) (bg, fg color.Color) {
	if disabled {
		return colDisabledBG, colTextMuted
	}
	switch v {
	case varSuccess:
		if focused {
			return colSuccessFoc, colTextDark
		}
		return colSuccessBG, colTextDark
	case varError:
		if focused {
			return colErrorFoc, colTextBright
		}
		return colErrorBG, colTextBright
	case varWarning:
		if focused {
			return colWarningFoc, colTextDark
		}
		return colWarningBG, colTextDark
	case varInfo:
		if focused {
			return colInfoFoc, colTextDark
		}
		return colInfoBG, colTextDark
	default:
		if focused {
			return colPrimaryFoc, colTextBright
		}
		return colPrimaryBG, colTextBright
	}
}

// renderSolidButton renders a Textual-style 3-row solid color button (or 1-row pill when compact).
func renderSolidButton(label string, v btnVariant, focused, disabled, tall bool, maxW int) ([]string, int) {
	txt := safe(label)
	if focused {
		txt = "▸ " + txt
	}
	if !tall {
		inner := clip(" "+txt+" ", max(3, maxW))
		bg, fg := buttonColors(v, focused, disabled)
		st := lipgloss.NewStyle().Background(bg).Foreground(fg).Bold(!disabled)
		rendered := st.Render(inner)
		return []string{rendered}, ansi.StringWidth(inner)
	}
	minW := max(12, ansi.StringWidth(txt)+4)
	w := min(minW, max(4, maxW))
	bg, fg := buttonColors(v, focused, disabled)
	lineSt := lipgloss.NewStyle().Background(bg).Foreground(fg).Bold(!disabled).Width(w).Align(lipgloss.Center)
	blank := lipgloss.NewStyle().Background(bg).Width(w).Render("")
	mid := lineSt.Render(clip(txt, max(1, w-2)))
	return []string{blank, mid, blank}, w
}

// renderCardBox wraps lines in a rounded Atom One Dark card, guaranteed <= width per line and 100% opaque.
func renderCardBox(lines []string, width int, borderCol color.Color) []string {
	if width < 6 {
		out := make([]string, len(lines))
		for i, l := range lines {
			out[i] = fillOpaqueBG(l, width, bgCardSeq)
		}
		return out
	}
	innerW := max(1, width-4)
	borderSt := lipgloss.NewStyle().Foreground(borderCol).Background(colCardBG)
	top := borderSt.Render("╭" + strings.Repeat("─", width-2) + "╮")
	bot := borderSt.Render("╰" + strings.Repeat("─", width-2) + "╯")
	leftB := borderSt.Render("│")
	rightB := borderSt.Render("│")
	padSp := bgCardSeq + " " + sgrReset

	out := make([]string, 0, len(lines)+2)
	out = append(out, top)
	for _, l := range lines {
		inner := fillOpaqueBG(l, innerW, bgCardSeq)
		out = append(out, leftB+padSp+inner+padSp+rightB)
	}
	out = append(out, bot)
	return out
}

func renderHeaderBar(width int, now time.Time) string {
	clock := now.Format("15:04:05")
	left := " ○"
	title := "ClashTX — ClashTerminalX"
	if width < 38 {
		title = "ClashTX"
	}
	right := clock + " "
	leftW := ansi.StringWidth(left)
	rightW := ansi.StringWidth(right)
	titleW := ansi.StringWidth(title)
	avail := width - leftW - rightW
	if avail < titleW {
		return fillOpaqueBG(stBright.Render(" ClashTX "+clock), width, bgCardSeq)
	}
	padL := max(0, (avail-titleW)/2)
	padR := max(0, avail-titleW-padL)
	line := stMuted.Render(left) +
		strings.Repeat(" ", padL) +
		stBright.Render("ClashTX") +
		stMuted.Render(strings.TrimPrefix(title, "ClashTX")) +
		strings.Repeat(" ", padR) +
		stTextMain(right)
	return fillOpaqueBG(line, width, bgCardSeq)
}

func stTextMain(s string) string { return stMain.Render(s) }
