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

	var lines []string
	title := theme.PaneTitle.Render("PROCESSES")
	lines = append(lines, title)
	lines = append(lines, lipgloss.NewStyle().Foreground(theme.Border).Render(strings.Repeat("─", innerW)))

	lastGroup := ""
	for i, s := range snaps {
		if s.Group != lastGroup {
			if lastGroup != "" {
				lines = append(lines, "")
			}
			lines = append(lines, theme.GroupHeader.Render(strings.ToUpper(s.Group)))
			lastGroup = s.Group
		}

		icon := theme.StatusIcon(s.Status)
		name := s.Name
		if pinned != "" && s.Name == pinned {
			name += " *"
		}

		rightMeta := formatProcessMeta(s)
		availName := max(innerW-lipgloss.Width(rightMeta)-4, 6)
		if len(name) > availName {
			name = name[:availName-1] + "…"
		}

		gap := max(innerW-2-lipgloss.Width(name)-lipgloss.Width(rightMeta), 1)
		rowText := fmt.Sprintf("%s %s%s%s", icon, name, strings.Repeat(" ", gap), rightMeta)

		if i == selected {
			lines = append(lines, theme.SelectedRow.Width(innerW).Render(rowText))
		} else {
			lines = append(lines, theme.NormalRow.Width(innerW).Render(rowText))
		}
	}

	if len(lines) > listH {
		lines = lines[:listH]
	}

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
