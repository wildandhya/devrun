package tui

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/wildandhya/devrun/internal/api"
	"github.com/wildandhya/devrun/internal/engine"
)

type viewMode int

const (
	modeSingle viewMode = iota
	modeAll
	modeSplit
)

type tickMsg time.Time
type engineEventMsg engine.Event

type model struct {
	ctrl  Controller
	evCh  <-chan engine.Event
	theme Theme

	width  int
	height int

	snaps    []engine.ProcessSnapshot
	selected int

	mode           viewMode
	pinnedProc     string
	prettyJSON     bool
	showTimestamps bool
	wrapLines      bool
	follow         bool
	scrollOffset   int // lines scrolled up from bottom
	minLevel       engine.LogLevel

	searching   bool
	searchInput string
	searchRegex *regexp.Regexp

	paletteOpen   bool
	paletteQuery  string
	paletteCursor int

	helpOpen      bool
	waterfallOpen bool

	toastText string
	toastExp  time.Time
}

// Run launches the interactive Bubble Tea TUI attached to a local Manager.
func Run(mgr *engine.Manager) error {
	return runWithController(NewLocalController(mgr))
}

// RunRemote launches the interactive Bubble Tea TUI attached to a background daemon.
func RunRemote(client *api.Client) error {
	rc, err := NewRemoteController(client)
	if err != nil {
		return err
	}
	return runWithController(rc)
}

func runWithController(ctrl Controller) error {
	evCh, unsub := ctrl.Subscribe()
	defer unsub()

	m := &model{
		ctrl:           ctrl,
		evCh:           evCh,
		theme:          DefaultTheme(),
		snaps:          ctrl.Snapshots(),
		prettyJSON:     true,
		showTimestamps: true,
		wrapLines:      false,
		follow:         true,
	}

	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())
	_, err := p.Run()
	return err
}

func (m *model) Init() tea.Cmd {
	return tea.Batch(
		waitForEvent(m.evCh),
		tickEvery(500*time.Millisecond),
	)
}

func waitForEvent(ch <-chan engine.Event) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-ch
		if !ok {
			return nil
		}
		return engineEventMsg(ev)
	}
}

func tickEvery(d time.Duration) tea.Cmd {
	return tea.Tick(d, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

func (m *model) selectedProcessName() string {
	if len(m.snaps) == 0 || m.selected < 0 || m.selected >= len(m.snaps) {
		return ""
	}
	return m.snaps[m.selected].Name
}

func (m *model) setToast(msg string) {
	m.toastText = msg
	m.toastExp = time.Now().Add(2500 * time.Millisecond)
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case tickMsg:
		m.snaps = m.ctrl.Snapshots()
		if m.selected >= len(m.snaps) && len(m.snaps) > 0 {
			m.selected = len(m.snaps) - 1
		}
		if m.toastText != "" && time.Now().After(m.toastExp) {
			m.toastText = ""
		}
		return m, tickEvery(500 * time.Millisecond)

	case engineEventMsg:
		ev := engine.Event(msg)
		if ev.Type == engine.EventStatus {
			m.snaps = m.ctrl.Snapshots()
		}
		if ev.Type == engine.EventShutdown {
			return m, tea.Quit
		}
		return m, waitForEvent(m.evCh)

	case tea.MouseMsg:
		if msg.Button == tea.MouseButtonWheelUp {
			m.follow = false
			m.scrollOffset += 3
		} else if msg.Button == tea.MouseButtonWheelDown {
			m.scrollOffset = max(m.scrollOffset-3, 0)
			if m.scrollOffset == 0 {
				m.follow = true
			}
		}
		return m, nil

	case tea.KeyMsg:
		return m.handleKey(msg)
	}

	return m, nil
}

func (m *model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()

	// Always allow Ctrl+C to quit gracefully.
	if key == "ctrl+c" {
		return m, tea.Quit
	}

	// Help modal intercepts keys.
	if m.helpOpen {
		if key == "?" || key == "esc" || key == "q" {
			m.helpOpen = false
		}
		return m, nil
	}

	// Waterfall modal intercepts keys.
	if m.waterfallOpen {
		if key == "W" || key == "esc" || key == "q" {
			m.waterfallOpen = false
		}
		return m, nil
	}

	// Command palette intercepts keys.
	if m.paletteOpen {
		return m.handlePaletteKey(msg)
	}

	// Search bar intercepts keys.
	if m.searching {
		return m.handleSearchKey(msg)
	}

	switch key {
	case "q":
		return m, tea.Quit
	case "?":
		m.helpOpen = true
	case "W":
		m.waterfallOpen = true
	case "ctrl+p":
		m.paletteOpen = true
		m.paletteQuery = ""
		m.paletteCursor = 0
	case "/":
		m.searching = true
	case "esc":
		if m.searchInput != "" {
			m.searchInput = ""
			m.searchRegex = nil
			m.setToast("Cleared search filter")
		}
	case "up", "k":
		if len(m.snaps) > 0 {
			m.selected = (m.selected - 1 + len(m.snaps)) % len(m.snaps)
			m.scrollOffset = 0
			m.follow = true
		}
	case "down", "j":
		if len(m.snaps) > 0 {
			m.selected = (m.selected + 1) % len(m.snaps)
			m.scrollOffset = 0
			m.follow = true
		}
	case "pgup", "ctrl+u":
		m.follow = false
		m.scrollOffset += 12
	case "pgdown", "ctrl+d":
		m.scrollOffset = max(m.scrollOffset-12, 0)
		if m.scrollOffset == 0 {
			m.follow = true
		}
	case "g":
		m.follow = false
		m.scrollOffset = 100000
	case "G", "f":
		m.follow = true
		m.scrollOffset = 0
		m.setToast("Following live logs")
	case "a":
		if m.mode == modeAll {
			m.mode = modeSingle
			m.setToast("View: Single process")
		} else {
			m.mode = modeAll
			m.setToast("View: All logs interleaved")
		}
		m.scrollOffset = 0
	case "v":
		if m.mode == modeSplit {
			m.mode = modeSingle
			m.pinnedProc = ""
			m.setToast("View: Single process")
		} else {
			m.mode = modeSplit
			m.pinnedProc = m.selectedProcessName()
			m.setToast("View: Split pane (pinned " + m.pinnedProc + ")")
		}
		m.scrollOffset = 0
	case "p":
		m.prettyJSON = !m.prettyJSON
		if m.prettyJSON {
			m.setToast("JSON Pretty-Print: ON")
		} else {
			m.setToast("JSON Pretty-Print: RAW")
		}
	case "t":
		m.showTimestamps = !m.showTimestamps
	case "w":
		m.wrapLines = !m.wrapLines
	case "0":
		m.minLevel = engine.LevelUnknown
		m.setToast("Level filter: ALL")
	case "1":
		m.minLevel = engine.LevelDebug
		m.setToast("Level filter: DEBUG+")
	case "2":
		m.minLevel = engine.LevelInfo
		m.setToast("Level filter: INFO+")
	case "3":
		m.minLevel = engine.LevelWarn
		m.setToast("Level filter: WARN+")
	case "4":
		m.minLevel = engine.LevelError
		m.setToast("Level filter: ERROR")
	case "r":
		if name := m.selectedProcessName(); name != "" {
			go func(n string) { _ = m.ctrl.RestartProcess(n) }(name)
			m.setToast("Restarting " + name + "...")
		}
	case "R":
		go m.ctrl.RestartAll()
		m.setToast("Restarting all processes...")
	case "s":
		if name := m.selectedProcessName(); name != "" {
			go func(n string) { _ = m.ctrl.StartProcess(n) }(name)
			m.setToast("Starting " + name + "...")
		}
	case "x":
		if name := m.selectedProcessName(); name != "" {
			go func(n string) { _ = m.ctrl.StopProcess(n) }(name)
			m.setToast("Stopping " + name + "...")
		}
	case "c":
		if name := m.selectedProcessName(); name != "" {
			m.ctrl.ClearLogs(name)
			m.scrollOffset = 0
			m.setToast("Cleared logs for " + name)
		}
	case "C":
		m.ctrl.ClearLogs("")
		m.scrollOffset = 0
		m.setToast("Cleared all logs")
	}

	return m, nil
}

func (m *model) handleSearchKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.searching = false
		m.searchInput = ""
		m.searchRegex = nil
	case tea.KeyEnter:
		m.searching = false
	case tea.KeyBackspace:
		if len(m.searchInput) > 0 {
			m.searchInput = m.searchInput[:len(m.searchInput)-1]
			m.compileSearch()
		}
	default:
		if msg.Type == tea.KeyRunes {
			m.searchInput += string(msg.Runes)
			m.compileSearch()
		}
	}
	return m, nil
}

func (m *model) compileSearch() {
	if m.searchInput == "" {
		m.searchRegex = nil
		return
	}
	if re, err := regexp.Compile("(?i)" + m.searchInput); err == nil {
		m.searchRegex = re
	} else {
		m.searchRegex = nil
	}
}

func (m *model) handlePaletteKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	actions := filterPalette(defaultPaletteActions(m.selectedProcessName()), m.paletteQuery)
	switch msg.Type {
	case tea.KeyEsc:
		m.paletteOpen = false
	case tea.KeyUp:
		if len(actions) > 0 {
			m.paletteCursor = (m.paletteCursor - 1 + len(actions)) % len(actions)
		}
	case tea.KeyDown:
		if len(actions) > 0 {
			m.paletteCursor = (m.paletteCursor + 1) % len(actions)
		}
	case tea.KeyBackspace:
		if len(m.paletteQuery) > 0 {
			m.paletteQuery = m.paletteQuery[:len(m.paletteQuery)-1]
			m.paletteCursor = 0
		}
	case tea.KeyEnter:
		m.paletteOpen = false
		if len(actions) > 0 && m.paletteCursor < len(actions) {
			return m.executePaletteAction(actions[m.paletteCursor].ID)
		}
	default:
		if msg.Type == tea.KeyRunes {
			m.paletteQuery += string(msg.Runes)
			m.paletteCursor = 0
		}
	}
	return m, nil
}

func (m *model) executePaletteAction(id string) (tea.Model, tea.Cmd) {
	name := m.selectedProcessName()
	switch id {
	case "restart":
		if name != "" {
			go func() { _ = m.ctrl.RestartProcess(name) }()
			m.setToast("Restarting " + name + "...")
		}
	case "start":
		if name != "" {
			go func() { _ = m.ctrl.StartProcess(name) }()
			m.setToast("Starting " + name + "...")
		}
	case "stop":
		if name != "" {
			go func() { _ = m.ctrl.StopProcess(name) }()
			m.setToast("Stopping " + name + "...")
		}
	case "restart_all":
		go m.ctrl.RestartAll()
		m.setToast("Restarting all processes...")
	case "toggle_all":
		if m.mode == modeAll {
			m.mode = modeSingle
		} else {
			m.mode = modeAll
		}
	case "toggle_split":
		if m.mode == modeSplit {
			m.mode = modeSingle
			m.pinnedProc = ""
		} else {
			m.mode = modeSplit
			m.pinnedProc = name
		}
	case "waterfall":
		m.waterfallOpen = true
	case "toggle_pretty":
		m.prettyJSON = !m.prettyJSON
	case "toggle_wrap":
		m.wrapLines = !m.wrapLines
	case "toggle_timestamps":
		m.showTimestamps = !m.showTimestamps
	case "clear_logs":
		if name != "" {
			m.ctrl.ClearLogs(name)
			m.setToast("Cleared logs for " + name)
		}
	case "clear_all_logs":
		m.ctrl.ClearLogs("")
		m.setToast("Cleared all logs")
	case "help":
		m.helpOpen = true
	case "quit":
		return m, tea.Quit
	}
	return m, nil
}

func (m *model) View() string {
	if m.width == 0 || m.height == 0 {
		return "Starting devrun..."
	}

	if m.helpOpen {
		modal := renderHelpModal(m.theme, m.width)
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, modal)
	}

	if m.waterfallOpen {
		modal := renderWaterfallModal(m.theme, m.ctrl.Timeline(), m.width)
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, modal)
	}

	if m.paletteOpen {
		actions := filterPalette(defaultPaletteActions(m.selectedProcessName()), m.paletteQuery)
		if m.paletteCursor >= len(actions) {
			m.paletteCursor = 0
		}
		modal := renderPalette(m.theme, m.paletteQuery, actions, m.paletteCursor, m.width)
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, modal)
	}

	header := m.renderHeader()
	footer := m.renderFooter()
	bodyH := max(m.height-lipgloss.Height(header)-lipgloss.Height(footer), 6)

	sidebarW := min(max(m.width/4, 24), 34)
	logW := max(m.width-sidebarW, 30)

	sidebar := renderSidebar(m.theme, m.snaps, m.selected, m.pinnedProc, sidebarW, bodyH, true)
	logArea := m.renderLogArea(logW, bodyH)

	body := lipgloss.JoinHorizontal(lipgloss.Top, sidebar, logArea)
	return lipgloss.JoinVertical(lipgloss.Left, header, body, footer)
}

func (m *model) renderHeader() string {
	ready, running, done, failed := 0, 0, 0, 0
	for _, s := range m.snaps {
		switch s.Status {
		case engine.StatusReady:
			ready++
		case engine.StatusRunning, engine.StatusStarting:
			running++
		case engine.StatusCompleted:
			done++
		case engine.StatusFailed:
			failed++
		}
	}

	brand := m.theme.Badge.Background(m.theme.Accent).Foreground(m.theme.Bg).Render("DEVRUN")
	if m.ctrl.IsRemote() {
		brand += " " + m.theme.Badge.Background(m.theme.Purple).Foreground(m.theme.Bg).Render("ATTACHED")
	}
	proj := lipgloss.NewStyle().Bold(true).Foreground(m.theme.Text).Render(" " + m.ctrl.ProjectName())

	stats := fmt.Sprintf("  %s %d ready  %s %d run  %s %d done  %s %d fail",
		lipgloss.NewStyle().Foreground(m.theme.Green).Render("●"), ready,
		lipgloss.NewStyle().Foreground(m.theme.Yellow).Render("◐"), running,
		lipgloss.NewStyle().Foreground(m.theme.Cyan).Render("✓"), done,
		lipgloss.NewStyle().Foreground(m.theme.Red).Render("✕"), failed,
	)

	modeLabel := "SINGLE"
	if m.mode == modeAll {
		modeLabel = "ALL LOGS"
	} else if m.mode == modeSplit {
		modeLabel = "SPLIT"
	}
	modePill := m.theme.Badge.Background(m.theme.AccentSoft).Foreground(m.theme.Cyan).Render(modeLabel)
	right := modePill + " " + lipgloss.NewStyle().Foreground(m.theme.Muted).Render("Ctrl+P Palette · ? Help")

	left := brand + proj + stats
	gap := max(m.width-2-lipgloss.Width(left)-lipgloss.Width(right), 1)
	return m.theme.Header.Width(m.width).Render(left + strings.Repeat(" ", gap) + right)
}

func (m *model) renderLogArea(width, height int) string {
	if m.mode == modeSplit {
		topH := height / 2
		botH := height - topH
		pinned := m.pinnedProc
		if pinned == "" {
			pinned = m.selectedProcessName()
		}
		curr := m.selectedProcessName()
		topPane := m.renderSingleLogPane("PINNED: "+pinned, m.ctrl.ProcessLogs(pinned), false, width, topH, false)
		botPane := m.renderSingleLogPane("ACTIVE: "+curr, m.ctrl.ProcessLogs(curr), false, width, botH, true)
		return lipgloss.JoinVertical(lipgloss.Left, topPane, botPane)
	}

	if m.mode == modeAll {
		return m.renderSingleLogPane("ALL PROCESSES (INTERLEAVED)", m.ctrl.AllLogs(), true, width, height, true)
	}

	name := m.selectedProcessName()
	title := "LOGS"
	if name != "" {
		if snap, ok := m.ctrl.Snapshot(name); ok {
			title = fmt.Sprintf("%s  (%s)", strings.ToUpper(name), snap.Status)
			if snap.PID > 0 {
				title += fmt.Sprintf("  pid:%d", snap.PID)
			}
			if len(snap.Ports) > 0 {
				ps := make([]string, len(snap.Ports))
				for i, p := range snap.Ports {
					ps[i] = fmt.Sprintf(":%d", p)
				}
				title += "  " + strings.Join(ps, ",")
			}
		}
	}
	return m.renderSingleLogPane(title, m.ctrl.ProcessLogs(name), false, width, height, true)
}

func (m *model) renderSingleLogPane(title string, entries []engine.LogEntry, showProc bool, width, height int, interactive bool) string {
	innerW := max(width-4, 20)
	innerH := max(height-2, 4)

	opts := logRenderOpts{
		ShowProcess:    showProc,
		ShowTimestamps: m.showTimestamps,
		PrettyJSON:     m.prettyJSON,
		Wrap:           m.wrapLines,
		MinLevel:       m.minLevel,
		SearchQuery:    m.searchInput,
		SearchRegex:    m.searchRegex,
	}

	lines, matches := filterAndFormatLogs(m.theme, entries, opts, innerW)

	// Header row inside log pane.
	var pills []string
	if m.prettyJSON {
		pills = append(pills, lipgloss.NewStyle().Foreground(m.theme.Green).Render("JSON"))
	} else {
		pills = append(pills, lipgloss.NewStyle().Foreground(m.theme.Muted).Render("RAW"))
	}
	if m.minLevel != engine.LevelUnknown {
		pills = append(pills, lipgloss.NewStyle().Foreground(m.theme.Yellow).Render(m.minLevel.String()+"+"))
	}
	if m.searchInput != "" {
		pills = append(pills, lipgloss.NewStyle().Foreground(m.theme.Yellow).Render(fmt.Sprintf("/%s (%d)", m.searchInput, matches)))
	}
	if interactive {
		if m.follow {
			pills = append(pills, lipgloss.NewStyle().Foreground(m.theme.Cyan).Render("FOLLOW"))
		} else {
			pills = append(pills, lipgloss.NewStyle().Foreground(m.theme.Orange).Render("PAUSED"))
		}
	}

	rightHeader := strings.Join(pills, " · ")
	leftHeader := m.theme.PaneTitle.Render(title)
	gap := max(innerW-lipgloss.Width(leftHeader)-lipgloss.Width(rightHeader), 1)
	headerLine := leftHeader + strings.Repeat(" ", gap) + rightHeader
	divider := lipgloss.NewStyle().Foreground(m.theme.Border).Render(strings.Repeat("─", innerW))

	contentH := max(innerH-2, 1)
	if m.searching && interactive {
		contentH = max(contentH-1, 1)
	}

	// Slice visible window.
	var visible []string
	if len(lines) == 0 {
		visible = []string{lipgloss.NewStyle().Foreground(m.theme.Muted).Render("No logs yet...")}
	} else {
		maxOffset := max(len(lines)-contentH, 0)
		offset := 0
		if interactive && !m.follow {
			offset = min(m.scrollOffset, maxOffset)
			m.scrollOffset = offset
		}
		end := len(lines) - offset
		start := max(end-contentH, 0)
		visible = lines[start:end]
	}

	out := []string{headerLine, divider}
	out = append(out, visible...)

	for len(out) < innerH-(boolToInt(m.searching && interactive)) {
		out = append(out, "")
	}
	if m.searching && interactive {
		out = append(out, m.theme.SearchBar.Render("Search /: "+m.searchInput+"█"))
	}

	style := m.theme.LogPane.Width(width - 2).Height(height - 2)
	if interactive {
		style = style.BorderForeground(m.theme.BorderActive)
	}
	return style.Render(strings.Join(out, "\n"))
}

func (m *model) renderFooter() string {
	hints := "↑/↓ nav · s start · x stop · r restart · / search · a all · v split · W waterfall · p json · ? help · q quit"
	if m.ctrl.IsRemote() {
		hints = "↑/↓ nav · s start · x stop · r restart · / search · a all · v split · W waterfall · ? help · q detach"
	}
	if m.toastText != "" {
		toast := m.theme.Toast.Render(m.toastText)
		gap := max(m.width-2-lipgloss.Width(hints)-lipgloss.Width(toast), 1)
		return m.theme.Footer.Width(m.width).Render(hints + strings.Repeat(" ", gap) + toast)
	}
	return m.theme.Footer.Width(m.width).Render(hints)
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
