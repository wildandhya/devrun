package tui

import (
	"hash/fnv"

	"github.com/charmbracelet/lipgloss"
	"github.com/wildandhya/devrun/internal/engine"
)

// Theme defines the color palette and reusable Lipgloss styles for the TUI.
type Theme struct {
	Bg           lipgloss.Color
	Surface      lipgloss.Color
	Border       lipgloss.Color
	BorderActive lipgloss.Color
	Text         lipgloss.Color
	Muted        lipgloss.Color
	Accent       lipgloss.Color
	AccentSoft   lipgloss.Color
	Green        lipgloss.Color
	Yellow       lipgloss.Color
	Red          lipgloss.Color
	Cyan         lipgloss.Color
	Purple       lipgloss.Color
	Orange       lipgloss.Color

	Header       lipgloss.Style
	Footer       lipgloss.Style
	Sidebar      lipgloss.Style
	LogPane      lipgloss.Style
	PaneTitle    lipgloss.Style
	SelectedRow  lipgloss.Style
	NormalRow    lipgloss.Style
	GroupHeader  lipgloss.Style
	Modal        lipgloss.Style
	Badge        lipgloss.Style
	Timestamp    lipgloss.Style
	FieldKey     lipgloss.Style
	FieldVal     lipgloss.Style
	SystemLog    lipgloss.Style
	SearchBar    lipgloss.Style
	Toast        lipgloss.Style
	ProcessCols  []lipgloss.Color
}

// DefaultTheme returns a Tokyo Night-inspired modern dark theme.
func DefaultTheme() Theme {
	t := Theme{
		Bg:           lipgloss.Color("#1a1b26"),
		Surface:      lipgloss.Color("#24283b"),
		Border:       lipgloss.Color("#3b4261"),
		BorderActive: lipgloss.Color("#7aa2f7"),
		Text:         lipgloss.Color("#c0caf5"),
		Muted:        lipgloss.Color("#565f89"),
		Accent:       lipgloss.Color("#7aa2f7"),
		AccentSoft:   lipgloss.Color("#283457"),
		Green:        lipgloss.Color("#9ece6a"),
		Yellow:       lipgloss.Color("#e0af68"),
		Red:          lipgloss.Color("#f7768e"),
		Cyan:         lipgloss.Color("#7dcfff"),
		Purple:       lipgloss.Color("#bb9af7"),
		Orange:       lipgloss.Color("#ff9e64"),
		ProcessCols: []lipgloss.Color{
			lipgloss.Color("#7aa2f7"),
			lipgloss.Color("#bb9af7"),
			lipgloss.Color("#7dcfff"),
			lipgloss.Color("#9ece6a"),
			lipgloss.Color("#ff9e64"),
			lipgloss.Color("#f7768e"),
			lipgloss.Color("#2ac3de"),
			lipgloss.Color("#e0af68"),
		},
	}

	t.Header = lipgloss.NewStyle().
		Background(t.Surface).
		Foreground(t.Text).
		Padding(0, 1)

	t.Footer = lipgloss.NewStyle().
		Background(t.Surface).
		Foreground(t.Muted).
		Padding(0, 1)

	t.Sidebar = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(t.Border).
		Padding(0, 1)

	t.LogPane = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(t.Border).
		Padding(0, 1)

	t.PaneTitle = lipgloss.NewStyle().
		Bold(true).
		Foreground(t.Accent)

	t.SelectedRow = lipgloss.NewStyle().
		Background(lipgloss.Color("#3d59a1")).
		Foreground(lipgloss.Color("#ffffff")).
		Bold(true)

	t.NormalRow = lipgloss.NewStyle().
		Foreground(t.Text)

	t.GroupHeader = lipgloss.NewStyle().
		Foreground(t.Muted).
		Bold(true)

	t.Modal = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(t.BorderActive).
		Background(t.Surface).
		Foreground(t.Text).
		Padding(1, 2)

	t.Badge = lipgloss.NewStyle().
		Padding(0, 1).
		Bold(true)

	t.Timestamp = lipgloss.NewStyle().Foreground(t.Muted)
	t.FieldKey = lipgloss.NewStyle().Foreground(t.Cyan)
	t.FieldVal = lipgloss.NewStyle().Foreground(t.Text)
	t.SystemLog = lipgloss.NewStyle().Foreground(t.Purple).Italic(true)
	t.SearchBar = lipgloss.NewStyle().Foreground(t.Yellow).Bold(true)
	t.Toast = lipgloss.NewStyle().Background(t.Accent).Foreground(t.Bg).Bold(true).Padding(0, 1)

	return t
}

func (t Theme) StatusIcon(status engine.ProcessStatus) string {
	sym, col := t.statusGlyph(status)
	return lipgloss.NewStyle().Foreground(col).Render(sym)
}

func (t Theme) StatusIconOnBg(status engine.ProcessStatus, bg lipgloss.Color) string {
	sym, col := t.statusGlyph(status)
	return lipgloss.NewStyle().Foreground(col).Background(bg).Bold(true).Render(sym)
}

func (t Theme) statusGlyph(status engine.ProcessStatus) (string, lipgloss.Color) {
	switch status {
	case engine.StatusReady:
		return "●", t.Green
	case engine.StatusRunning:
		return "◉", t.Cyan
	case engine.StatusStarting:
		return "◐", t.Yellow
	case engine.StatusWaiting, engine.StatusPending:
		return "◌", t.Muted
	case engine.StatusCompleted:
		return "✓", t.Cyan
	case engine.StatusFailed:
		return "✕", t.Red
	case engine.StatusStopping:
		return "◑", t.Orange
	case engine.StatusDisabled:
		return "–", t.Muted
	default:
		return "○", t.Muted
	}
}

func (t Theme) LevelBadge(level engine.LogLevel) string {
	switch level {
	case engine.LevelDebug:
		return lipgloss.NewStyle().Foreground(t.Muted).Render("DBG")
	case engine.LevelInfo:
		return lipgloss.NewStyle().Foreground(t.Green).Bold(true).Render("INF")
	case engine.LevelWarn:
		return lipgloss.NewStyle().Foreground(t.Yellow).Bold(true).Render("WRN")
	case engine.LevelError:
		return lipgloss.NewStyle().Foreground(t.Red).Bold(true).Render("ERR")
	default:
		return ""
	}
}

func (t Theme) ProcessColor(name string) lipgloss.Color {
	h := fnv.New32a()
	_, _ = h.Write([]byte(name))
	return t.ProcessCols[int(h.Sum32())%len(t.ProcessCols)]
}
