package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

type paletteAction struct {
	ID       string
	Title    string
	Shortcut string
	Category string
}

func defaultPaletteActions(selectedProc string) []paletteAction {
	procLabel := selectedProc
	if procLabel == "" {
		procLabel = "selected"
	}
	return []paletteAction{
		{ID: "restart", Title: fmt.Sprintf("Restart %s", procLabel), Shortcut: "r", Category: "Process"},
		{ID: "start", Title: fmt.Sprintf("Start %s", procLabel), Shortcut: "s", Category: "Process"},
		{ID: "stop", Title: fmt.Sprintf("Stop %s", procLabel), Shortcut: "x", Category: "Process"},
		{ID: "restart_all", Title: "Restart all processes", Shortcut: "R", Category: "Process"},
		{ID: "toggle_all", Title: "Toggle All-Logs interleaved view", Shortcut: "a", Category: "View"},
		{ID: "toggle_split", Title: "Toggle Split-Pane 2-process view", Shortcut: "v", Category: "View"},
		{ID: "waterfall", Title: "Show Startup Waterfall Timeline", Shortcut: "W", Category: "View"},
		{ID: "toggle_pretty", Title: "Toggle JSON Pretty-Print", Shortcut: "p", Category: "View"},
		{ID: "toggle_wrap", Title: "Toggle Line Wrap", Shortcut: "w", Category: "View"},
		{ID: "toggle_timestamps", Title: "Toggle Timestamps", Shortcut: "t", Category: "View"},
		{ID: "clear_logs", Title: fmt.Sprintf("Clear logs (%s)", procLabel), Shortcut: "c", Category: "Logs"},
		{ID: "clear_all_logs", Title: "Clear all logs", Shortcut: "C", Category: "Logs"},
		{ID: "help", Title: "Show Keyboard Shortcuts", Shortcut: "?", Category: "Help"},
		{ID: "quit", Title: "Graceful Shutdown & Quit", Shortcut: "q", Category: "System"},
	}
}

func filterPalette(actions []paletteAction, query string) []paletteAction {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return actions
	}
	var out []paletteAction
	for _, a := range actions {
		hay := strings.ToLower(a.Title + " " + a.Category)
		if fuzzySubseq(hay, q) {
			out = append(out, a)
		}
	}
	return out
}

func fuzzySubseq(haystack, needle string) bool {
	if strings.Contains(haystack, needle) {
		return true
	}
	ni := 0
	for hi := 0; hi < len(haystack) && ni < len(needle); hi++ {
		if haystack[hi] == needle[ni] {
			ni++
		}
	}
	return ni == len(needle)
}

func renderPalette(theme Theme, query string, actions []paletteAction, cursor int, maxW int) string {
	boxW := min(max(maxW-10, 44), 64)
	innerW := boxW - 6

	var lines []string
	lines = append(lines, theme.PaneTitle.Render("COMMAND PALETTE"))
	prompt := lipgloss.NewStyle().Foreground(theme.Yellow).Bold(true).Render("› ") + query + "█"
	lines = append(lines, prompt)
	lines = append(lines, lipgloss.NewStyle().Foreground(theme.Border).Render(strings.Repeat("─", innerW)))

	if len(actions) == 0 {
		lines = append(lines, lipgloss.NewStyle().Foreground(theme.Muted).Render("No matching commands"))
	} else {
		limit := min(len(actions), 10)
		for i := 0; i < limit; i++ {
			a := actions[i]
			left := fmt.Sprintf("[%s] %s", a.Category, a.Title)
			right := lipgloss.NewStyle().Foreground(theme.Muted).Render(a.Shortcut)
			gap := max(innerW-lipgloss.Width(left)-lipgloss.Width(right), 1)
			row := left + strings.Repeat(" ", gap) + right
			if i == cursor {
				lines = append(lines, theme.SelectedRow.Width(innerW).Render(row))
			} else {
				lines = append(lines, theme.NormalRow.Width(innerW).Render(row))
			}
		}
	}
	lines = append(lines, "")
	lines = append(lines, lipgloss.NewStyle().Foreground(theme.Muted).Render("↑/↓ select · Enter run · Esc close"))

	return theme.Modal.Width(boxW).Render(strings.Join(lines, "\n"))
}

func renderHelpModal(theme Theme, maxW int) string {
	boxW := min(max(maxW-10, 50), 68)
	rows := [][2]string{
		{"↑/↓  or  j/k", "Select process"},
		{"PgUp / PgDn / g / G", "Scroll logs / Jump top or bottom"},
		{"f", "Follow live log tail"},
		{"/", "Search / filter logs (substring or regex)"},
		{"0 / 1 / 2 / 3 / 4", "Filter level: ALL / DBG+ / INF+ / WRN+ / ERR"},
		{"a", "Toggle All-Logs interleaved view"},
		{"v", "Toggle Split-Pane 2-process view"},
		{"W", "Show Startup Waterfall Timeline"},
		{"p", "Toggle Pretty JSON log formatting"},
		{"t / w", "Toggle Timestamps / Line Wrap"},
		{"s / x / r / R", "Start / Stop / Restart / Restart All"},
		{"c / C", "Clear selected logs / Clear all logs"},
		{"Ctrl+P", "Open Command Palette"},
		{"q  or  Ctrl+C", "Graceful shutdown & quit"},
	}

	var lines []string
	lines = append(lines, theme.PaneTitle.Render("DEVRUN KEYBOARD SHORTCUTS"))
	lines = append(lines, "")
	for _, r := range rows {
		k := lipgloss.NewStyle().Foreground(theme.Cyan).Bold(true).Width(22).Render(r[0])
		v := lipgloss.NewStyle().Foreground(theme.Text).Render(r[1])
		lines = append(lines, k+v)
	}
	lines = append(lines, "")
	lines = append(lines, lipgloss.NewStyle().Foreground(theme.Muted).Render("Press ? or Esc to close"))

	return theme.Modal.Width(boxW).Render(strings.Join(lines, "\n"))
}
