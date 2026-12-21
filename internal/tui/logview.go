package tui

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/wildandhya/devrun/internal/engine"
)

type logRenderOpts struct {
	ShowProcess    bool
	ShowTimestamps bool
	PrettyJSON     bool
	Wrap           bool
	MinLevel       engine.LogLevel
	SearchQuery    string
	SearchRegex    *regexp.Regexp
}

func filterAndFormatLogs(theme Theme, entries []engine.LogEntry, opts logRenderOpts, width int) ([]string, int) {
	if width < 20 {
		width = 20
	}
	queryLower := strings.ToLower(opts.SearchQuery)
	lines := make([]string, 0, len(entries))
	matches := 0

	for _, e := range entries {
		if opts.MinLevel != engine.LevelUnknown && e.Level < opts.MinLevel {
			continue
		}
		if opts.SearchQuery != "" {
			if opts.SearchRegex != nil {
				if !opts.SearchRegex.MatchString(e.Raw) && !opts.SearchRegex.MatchString(e.Message) {
					continue
				}
			} else {
				if !strings.Contains(strings.ToLower(e.Raw), queryLower) &&
					!strings.Contains(strings.ToLower(e.Message), queryLower) {
					continue
				}
			}
		}
		matches++
		formatted := formatLogEntry(theme, e, opts)
		if opts.Wrap {
			wrapped := lipgloss.NewStyle().Width(width).Render(formatted)
			lines = append(lines, strings.Split(wrapped, "\n")...)
		} else {
			lines = append(lines, truncateVisible(formatted, width))
		}
	}
	return lines, matches
}

func formatLogEntry(theme Theme, e engine.LogEntry, opts logRenderOpts) string {
	var b strings.Builder

	if opts.ShowTimestamps {
		b.WriteString(theme.Timestamp.Render(e.Timestamp.Format("15:04:05")))
		b.WriteByte(' ')
	}

	if opts.ShowProcess {
		pStyle := lipgloss.NewStyle().Foreground(theme.ProcessColor(e.Process)).Bold(true)
		b.WriteString(pStyle.Render(fmt.Sprintf("%-10s", truncatePlain(e.Process, 10))))
		b.WriteByte(' ')
	}

	if e.Stream == "system" {
		b.WriteString(theme.SystemLog.Render("» " + e.Message))
		return b.String()
	}

	if e.IsJSON && opts.PrettyJSON {
		if badge := theme.LevelBadge(e.Level); badge != "" {
			b.WriteString(badge)
			b.WriteByte(' ')
		}
		b.WriteString(lipgloss.NewStyle().Foreground(theme.Text).Render(e.Message))
		for _, f := range e.Fields {
			b.WriteByte(' ')
			b.WriteString(theme.FieldKey.Render(f.Key + "="))
			b.WriteString(theme.FieldVal.Render(f.Value))
		}
		return b.String()
	}

	if badge := theme.LevelBadge(e.Level); badge != "" && opts.PrettyJSON {
		b.WriteString(badge)
		b.WriteByte(' ')
	}
	if e.Stream == "stderr" {
		b.WriteString(lipgloss.NewStyle().Foreground(theme.Red).Render(e.Raw))
	} else {
		b.WriteString(lipgloss.NewStyle().Foreground(theme.Text).Render(e.Raw))
	}
	return b.String()
}

func truncatePlain(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	if maxLen <= 1 {
		return s[:maxLen]
	}
	return s[:maxLen-1] + "…"
}

func truncateVisible(s string, maxWidth int) string {
	if lipgloss.Width(s) <= maxWidth {
		return s
	}
	// Use lipgloss MaxWidth for ANSI-safe truncation.
	return lipgloss.NewStyle().MaxWidth(maxWidth).Render(s)
}
