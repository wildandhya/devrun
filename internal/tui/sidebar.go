package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/wildandhya/devrun/internal/engine"
	"github.com/wildandhya/devrun/internal/metrics"
)

func renderSidebar(theme Theme, snaps []engine.ProcessSnapshot, selected int, pinned string, width, height int, focused bool) string {
	innerW := max(width-4, 18)
	innerH := max(height-2, 6)

	// Reserve 4 lines at the bottom for the live telemetry card when there is room.
	showTelemetry := innerH >= 10 && len(snaps) > 0 && selected >= 0 && selected < len(snaps)
	listH := innerH
	if showTelemetry {
		listH = innerH - 4
	}

	headerLines := []string{
		theme.PaneTitle.Render("PROCESSES"),
		lipgloss.NewStyle().Foreground(theme.Border).Render(strings.Repeat("─", innerW)),
	}

	selBg := lipgloss.Color("#3d59a1")
	selTextStyle := lipgloss.NewStyle().Background(selBg).Foreground(lipgloss.Color("#ffffff")).Bold(true)
	selMetaStyle := lipgloss.NewStyle().Background(selBg).Foreground(lipgloss.Color("#c0caf5"))
	selArrow := lipgloss.NewStyle().Background(selBg).Foreground(theme.Cyan).Bold(true).Render("▸ ")
	selSpace := lipgloss.NewStyle().Background(selBg).Render(" ")

	var itemLines []string
	selectedLineIdx := 0
	lastGroup := ""
	for i, s := range snaps {
		if s.Group != lastGroup {
			if lastGroup != "" {
				itemLines = append(itemLines, "")
			}
			itemLines = append(itemLines, theme.GroupHeader.Render(strings.ToUpper(s.Group)))
			lastGroup = s.Group
		}

		name := s.Name
		if pinned != "" && s.Name == pinned {
			name += " *"
		}

		rightMeta := formatProcessMeta(s)
		// Reserve 4 cols for "▸ ● " (or "  ● ") + 1 col gap.
		availName := max(innerW-lipgloss.Width(rightMeta)-5, 6)
		if len(name) > availName {
			name = name[:availName-1] + "…"
		}

		gap := max(innerW-4-lipgloss.Width(name)-lipgloss.Width(rightMeta), 1)

		if i == selected {
			selectedLineIdx = len(itemLines)
			icon := theme.StatusIconOnBg(s.Status, selBg)
			row := selArrow +
				icon +
				selSpace +
				selTextStyle.Render(name) +
				selTextStyle.Render(strings.Repeat(" ", gap)) +
				selMetaStyle.Render(rightMeta)
			// Pad to full innerW with solid selection background.
			if pad := innerW - lipgloss.Width(row); pad > 0 {
				row += selTextStyle.Render(strings.Repeat(" ", pad))
			}
			itemLines = append(itemLines, row)
		} else {
			icon := theme.StatusIcon(s.Status)
			metaStyled := lipgloss.NewStyle().Foreground(theme.Muted).Render(rightMeta)
			row := fmt.Sprintf("  %s %s%s%s", icon, theme.NormalRow.Render(name), strings.Repeat(" ", gap), metaStyled)
			itemLines = append(itemLines, row)
		}
	}

	// Keep the selected process scrolled into view if the list exceeds available height.
	availListLines := max(listH-len(headerLines), 1)
	if len(itemLines) > availListLines {
		start := 0
		if selectedLineIdx >= availListLines {
			start = selectedLineIdx - availListLines + 1
		}
		if start+availListLines > len(itemLines) {
			start = max(len(itemLines)-availListLines, 0)
		}
		itemLines = itemLines[start : start+availListLines]
	}

	lines := append(headerLines, itemLines...)

	if showTelemetry {
		for len(lines) < listH {
			lines = append(lines, "")
		}
		sel := snaps[selected]
		lines = append(lines, lipgloss.NewStyle().Foreground(theme.Border).Render(strings.Repeat("─", innerW)))

		sparkW := max(innerW-15, 6)
		spark := metrics.Sparkline(sel.CPUHistory, sparkW)
		cpuLine := fmt.Sprintf("%s %4.1f%% %s",
			lipgloss.NewStyle().Foreground(theme.Muted).Render("CPU"),
			sel.CPUPercent,
			lipgloss.NewStyle().Foreground(theme.Green).Render(spark),
		)
		memLine := fmt.Sprintf("%s %-8s",
			lipgloss.NewStyle().Foreground(theme.Muted).Render("MEM"),
			metrics.FormatBytes(sel.MemBytes),
		)
		if sel.PID > 0 {
			memLine += lipgloss.NewStyle().Foreground(theme.Muted).Render(fmt.Sprintf(" PID %d", sel.PID))
		}

		portStr := "none"
		if len(sel.Ports) > 0 {
			ps := make([]string, len(sel.Ports))
			for i, p := range sel.Ports {
				ps[i] = fmt.Sprintf(":%d", p)
			}
			portStr = lipgloss.NewStyle().Foreground(theme.Cyan).Bold(true).Render(strings.Join(ps, " "))
		}
		portLine := fmt.Sprintf("%s %s", lipgloss.NewStyle().Foreground(theme.Muted).Render("PRT"), portStr)

		lines = append(lines, cpuLine, memLine, portLine)
	}

	style := theme.Sidebar.Width(width - 2).Height(height - 2)
	if focused {
		style = style.BorderForeground(theme.BorderActive)
	}
	return style.Render(strings.Join(lines, "\n"))
}

func formatProcessMeta(s engine.ProcessSnapshot) string {
	var parts []string
	if len(s.Ports) > 0 {
		parts = append(parts, fmt.Sprintf(":%d", s.Ports[0]))
	}
	if s.Restarts > 0 {
		parts = append(parts, fmt.Sprintf("↻%d", s.Restarts))
	}
	switch s.Status {
	case engine.StatusReady, engine.StatusRunning, engine.StatusStarting:
		parts = append(parts, formatShortDuration(s.Uptime()))
	case engine.StatusCompleted:
		parts = append(parts, "done")
	case engine.StatusFailed:
		parts = append(parts, fmt.Sprintf("exit:%d", s.ExitCode))
	case engine.StatusWaiting:
		parts = append(parts, "wait")
	case engine.StatusStopped:
		parts = append(parts, "stop")
	}
	return strings.Join(parts, " ")
}

func formatShortDuration(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
}
