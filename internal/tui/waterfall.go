package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/wildandhya/devrun/internal/engine"
)

func renderWaterfallModal(theme Theme, entries []engine.TimelineEntry, maxW int) string {
	boxW := min(max(maxW-8, 60), 92)
	innerW := boxW - 6

	var maxEnd int64 = 1
	for _, e := range entries {
		end := e.OffsetMs + e.TotalMs
		if end > maxEnd {
			maxEnd = end
		}
	}

	nameCol := 14
	metaCol := 20
	barW := max(innerW-nameCol-metaCol-4, 16)

	var lines []string
	lines = append(lines, theme.PaneTitle.Render("STARTUP WATERFALL TIMELINE"))
	legend := fmt.Sprintf("%s dep-wait   %s startup/probe   total span: %s",
		lipgloss.NewStyle().Foreground(theme.Yellow).Render("▓▓"),
		lipgloss.NewStyle().Foreground(theme.Green).Render("██"),
		formatMs(maxEnd),
	)
	lines = append(lines, lipgloss.NewStyle().Foreground(theme.Muted).Render(legend))
	lines = append(lines, lipgloss.NewStyle().Foreground(theme.Border).Render(strings.Repeat("─", innerW)))

	for _, e := range entries {
		offsetCols := int((e.OffsetMs * int64(barW)) / maxEnd)
		waitCols := int((e.WaitMs * int64(barW)) / maxEnd)
		startCols := int((e.StartupMs * int64(barW)) / maxEnd)

		if e.WaitMs > 0 && waitCols == 0 {
			waitCols = 1
		}
		if e.StartupMs > 0 && startCols == 0 {
			startCols = 1
		}
		if offsetCols+waitCols+startCols > barW {
			startCols = max(barW-offsetCols-waitCols, 0)
		}
		remCols := max(barW-offsetCols-waitCols-startCols, 0)

		startColor := theme.Green
		if e.Status == engine.StatusFailed {
			startColor = theme.Red
		} else if e.Status == engine.StatusCompleted {
			startColor = theme.Cyan
		} else if e.Status == engine.StatusRunning || e.Status == engine.StatusStarting {
			startColor = theme.Orange
		}

		bar := lipgloss.NewStyle().Foreground(theme.Border).Render(strings.Repeat("·", offsetCols)) +
			lipgloss.NewStyle().Foreground(theme.Yellow).Render(strings.Repeat("▓", waitCols)) +
			lipgloss.NewStyle().Foreground(startColor).Render(strings.Repeat("█", startCols)) +
			lipgloss.NewStyle().Foreground(theme.Border).Render(strings.Repeat("·", remCols))

		nameStr := lipgloss.NewStyle().Foreground(theme.Text).Bold(true).Width(nameCol).Render(truncatePlain(e.Name, nameCol))
		metaStr := lipgloss.NewStyle().Foreground(theme.Muted).Width(metaCol).Render(
			fmt.Sprintf("w:%-6s s:%-6s", formatMs(e.WaitMs), formatMs(e.StartupMs)),
		)

		lines = append(lines, fmt.Sprintf("%s %s %s  %s", theme.StatusIcon(e.Status), nameStr, bar, metaStr))
	}

	lines = append(lines, "")
	lines = append(lines, lipgloss.NewStyle().Foreground(theme.Muted).Render("Press W or Esc to close"))

	return theme.Modal.Width(boxW).Render(strings.Join(lines, "\n"))
}

func formatMs(ms int64) string {
	if ms < 1000 {
		return fmt.Sprintf("%dms", ms)
	}
	return fmt.Sprintf("%.1fs", float64(ms)/1000.0)
}
