package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const (
	refreshEvery = 2 * time.Second
	itemH        = 3 // two lines of content + one spacer
)

type focus int

const (
	focusList focus = iota
	focusDetail
)

type (
	notifsMsg struct {
		items []Notification
		err   error
	}
	tickMsg   struct{}
	actionMsg struct {
		ok  string
		err error
	}
)

type model struct {
	all    []Notification
	view   []int // indices into all, after filtering
	cursor int   // position in view
	offset int   // first visible item in the list

	vp       viewport.Model
	detailID int

	filter    textinput.Model
	filtering bool
	focus     focus

	width, height int
	loaded        bool
	err           error

	status      string
	statusErr   bool
	statusUntil time.Time
}

func newModel() model {
	ti := textinput.New()
	ti.Prompt = "/ "
	ti.PromptStyle = lipgloss.NewStyle().Foreground(cAccent).Bold(true)
	ti.TextStyle = lipgloss.NewStyle().Foreground(cTextBright)
	ti.Placeholder = "filter…"
	ti.PlaceholderStyle = lipgloss.NewStyle().Foreground(cDim)
	ti.Cursor.Style = lipgloss.NewStyle().Foreground(cAccent)
	return model{filter: ti, vp: viewport.New(0, 0), detailID: -1}
}

func fetchCmd() tea.Msg {
	items, err := fetchNotifications()
	return notifsMsg{items: items, err: err}
}

func tickCmd() tea.Cmd {
	return tea.Tick(refreshEvery, func(time.Time) tea.Msg { return tickMsg{} })
}

func (m model) Init() tea.Cmd {
	return tea.Batch(fetchCmd, tickCmd())
}

// ---------------------------------------------------------------- geometry

func (m model) leftWidth() int {
	lw := m.width * 2 / 5
	return min(max(lw, 30), 64, m.width/2+8)
}

func (m model) paneHeight() int { return m.height - 2 } // header + footer

func (m model) showFilter() bool { return m.filtering || m.filter.Value() != "" }

func (m model) listRows() int {
	h := m.paneHeight() - 2
	if m.showFilter() {
		h -= 2
	}
	return max(1, (h+1)/itemH)
}

// ---------------------------------------------------------------- state helpers

func (m *model) selected() (Notification, bool) {
	if m.cursor < 0 || m.cursor >= len(m.view) {
		return Notification{}, false
	}
	return m.all[m.view[m.cursor]], true
}

func (m *model) applyFilter(keepID int) {
	terms := strings.Fields(strings.ToLower(m.filter.Value()))
	m.view = m.view[:0]
outer:
	for i, n := range m.all {
		for _, t := range terms {
			if !strings.Contains(n.search, t) {
				continue outer
			}
		}
		m.view = append(m.view, i)
	}

	m.cursor = min(m.cursor, max(len(m.view)-1, 0))
	if keepID >= 0 {
		for i, idx := range m.view {
			if m.all[idx].ID == keepID {
				m.cursor = i
				break
			}
		}
	}
	m.clampOffset()
	m.syncDetail()
}

func (m *model) move(delta int) {
	if len(m.view) == 0 {
		return
	}
	m.cursor = min(max(m.cursor+delta, 0), len(m.view)-1)
	m.clampOffset()
	m.syncDetail()
}

func (m *model) clampOffset() {
	rows := m.listRows()
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+rows {
		m.offset = m.cursor - rows + 1
	}
	m.offset = max(0, min(m.offset, len(m.view)-rows))
}

func (m *model) resize() {
	rw := m.width - m.leftWidth()
	m.vp.Width = max(rw-4, 1)
	m.vp.Height = max(m.paneHeight()-2, 1)
	m.filter.Width = max(m.leftWidth()-8, 1)
	m.clampOffset()
	m.syncDetail()
}

// syncDetail re-renders the detail pane; scroll resets only when the
// selection changes.
func (m *model) syncDetail() {
	n, ok := m.selected()
	id := -1
	if ok {
		id = n.ID
	}
	if ok {
		m.vp.SetContent(renderDetail(n, m.vp.Width))
	} else {
		m.vp.SetContent("")
	}
	if id != m.detailID {
		m.vp.GotoTop()
		m.detailID = id
	}
}

func (m *model) setStatus(s string, isErr bool) {
	m.status, m.statusErr, m.statusUntil = s, isErr, time.Now().Add(3*time.Second)
}

// ---------------------------------------------------------------- actions

func makoAction(okMsg string, args ...string) tea.Cmd {
	return func() tea.Msg {
		if _, err := runMakoctl(args...); err != nil {
			return actionMsg{err: err}
		}
		return actionMsg{ok: okMsg}
	}
}

func copyCmd(text string) tea.Cmd {
	return func() tea.Msg {
		var cmd *exec.Cmd
		switch {
		case os.Getenv("WAYLAND_DISPLAY") != "":
			cmd = exec.Command("wl-copy")
		default:
			cmd = exec.Command("xclip", "-selection", "clipboard")
		}
		cmd.Stdin = strings.NewReader(text)
		if err := cmd.Run(); err != nil {
			return actionMsg{err: fmt.Errorf("copy failed: %w", err)}
		}
		return actionMsg{ok: "Copied to clipboard"}
	}
}

func (m *model) invoke(i int) tea.Cmd {
	n, ok := m.selected()
	if !ok {
		return nil
	}
	if i < 0 || i >= len(n.Actions) {
		if len(n.Actions) == 0 {
			m.setStatus("This notification has no actions", true)
		}
		return nil
	}
	if !n.Active {
		m.setStatus("Actions work only while the notification is on screen", true)
		return nil
	}
	a := n.Actions[i]
	label := a.Label
	if label == "" {
		label = a.Key
	}
	return makoAction("Invoked “"+label+"”", "invoke", "-n", fmt.Sprint(n.ID), a.Key)
}

// ---------------------------------------------------------------- update

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.resize()
		return m, nil

	case tickMsg:
		return m, tea.Batch(fetchCmd, tickCmd())

	case notifsMsg:
		m.err = msg.err
		if msg.err != nil {
			return m, nil
		}
		keep := -1
		if n, ok := m.selected(); ok && m.cursor > 0 {
			keep = n.ID // stay on the same item; when at the top, follow new arrivals
		}
		m.all = msg.items
		m.loaded = true
		m.applyFilter(keep)
		return m, nil

	case actionMsg:
		if msg.err != nil {
			m.setStatus(msg.err.Error(), true)
		} else {
			m.setStatus(msg.ok, false)
		}
		return m, fetchCmd

	case tea.MouseMsg:
		return m.handleMouse(msg), nil

	case tea.KeyMsg:
		if m.filtering {
			return m.handleFilterKey(msg)
		}
		return m.handleKey(msg)
	}
	return m, nil
}

func (m model) handleFilterKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc":
		m.filtering = false
		m.filter.Blur()
		m.filter.SetValue("")
		m.applyFilter(m.detailID)
		return m, nil
	case "enter":
		m.filtering = false
		m.filter.Blur()
		m.clampOffset()
		return m, nil
	case "up", "ctrl+p", "ctrl+k":
		m.move(-1)
		return m, nil
	case "down", "ctrl+n", "ctrl+j":
		m.move(1)
		return m, nil
	}
	var cmd tea.Cmd
	before := m.filter.Value()
	m.filter, cmd = m.filter.Update(msg)
	if m.filter.Value() != before {
		m.cursor = 0
		m.applyFilter(-1)
	}
	return m, cmd
}

func (m model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	inList := m.focus == focusList
	switch k := msg.String(); k {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "esc":
		if m.filter.Value() != "" {
			m.filter.SetValue("")
			m.applyFilter(m.detailID)
		} else if !inList {
			m.focus = focusList
		}
	case "/":
		m.filtering = true
		m.clampOffset()
		return m, m.filter.Focus()
	case "tab", "shift+tab":
		if inList {
			m.focus = focusDetail
		} else {
			m.focus = focusList
		}
	case "l", "right":
		m.focus = focusDetail
	case "h", "left":
		m.focus = focusList
	case "j", "down":
		if inList {
			m.move(1)
		} else {
			m.vp.ScrollDown(1)
		}
	case "k", "up":
		if inList {
			m.move(-1)
		} else {
			m.vp.ScrollUp(1)
		}
	case "J":
		m.vp.ScrollDown(1)
	case "K":
		m.vp.ScrollUp(1)
	case "ctrl+d", "pgdown":
		if inList {
			m.move(m.listRows())
		} else {
			m.vp.HalfPageDown()
		}
	case "ctrl+u", "pgup":
		if inList {
			m.move(-m.listRows())
		} else {
			m.vp.HalfPageUp()
		}
	case "g", "home":
		if inList {
			m.move(-len(m.view))
		} else {
			m.vp.GotoTop()
		}
	case "G", "end":
		if inList {
			m.move(len(m.view))
		} else {
			m.vp.GotoBottom()
		}
	case "r":
		m.setStatus("Refreshed", false)
		return m, fetchCmd
	case "enter":
		n, ok := m.selected()
		if !ok {
			return m, nil
		}
		for i, a := range n.Actions {
			if a.Key == "default" {
				return m, m.invoke(i)
			}
		}
		if len(n.Actions) > 0 {
			return m, m.invoke(0)
		}
		m.setStatus("This notification has no actions", true)
	case "1", "2", "3", "4", "5", "6", "7", "8", "9":
		return m, m.invoke(int(k[0] - '1'))
	case "d", "x":
		n, ok := m.selected()
		if !ok {
			return m, nil
		}
		if !n.Active {
			m.setStatus("Already dismissed — it lives in history now", true)
			return m, nil
		}
		return m, makoAction("Dismissed", "dismiss", "-n", fmt.Sprint(n.ID))
	case "y", "c":
		n, ok := m.selected()
		if !ok {
			return m, nil
		}
		text := n.Summary
		if n.Body != "" {
			text += "\n\n" + n.Body
		}
		return m, copyCmd(text)
	}
	return m, nil
}

func (m model) handleMouse(msg tea.MouseMsg) model {
	if msg.Action != tea.MouseActionPress {
		return m
	}
	inList := msg.X < m.leftWidth()
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		if inList {
			m.move(-1)
		} else {
			m.vp.ScrollUp(3)
		}
	case tea.MouseButtonWheelDown:
		if inList {
			m.move(1)
		} else {
			m.vp.ScrollDown(3)
		}
	case tea.MouseButtonLeft:
		if !inList {
			m.focus = focusDetail
			return m
		}
		m.focus = focusList
		row := msg.Y - 2 // header + top border
		if m.showFilter() {
			row -= 2
		}
		if row < 0 || row%itemH == itemH-1 {
			return m
		}
		if idx := m.offset + row/itemH; idx < len(m.view) {
			m.cursor = idx
			m.syncDetail()
		}
	}
	return m
}

func main() {
	themeName := os.Getenv("MAKOHIST_THEME")
	for i := 1; i < len(os.Args); i++ {
		switch a := os.Args[i]; {
		case a == "-h" || a == "--help":
			fmt.Printf("makohist — browse recent mako notifications\n\n"+
				"Usage: makohist [--theme NAME]\n\n"+
				"  --theme NAME   color theme (default %s; also $MAKOHIST_THEME)\n"+
				"                 available: %s\n\n"+
				"Key bindings are shown in the footer.\n",
				defaultTheme, strings.Join(themeNames(), ", "))
			return
		case a == "--theme" || a == "-t":
			if i+1 >= len(os.Args) {
				fmt.Fprintln(os.Stderr, "makohist: --theme needs a value")
				os.Exit(2)
			}
			i++
			themeName = os.Args[i]
		case strings.HasPrefix(a, "--theme="):
			themeName = strings.TrimPrefix(a, "--theme=")
		default:
			fmt.Fprintf(os.Stderr, "makohist: unknown argument %q (see --help)\n", a)
			os.Exit(2)
		}
	}
	if themeName != "" {
		if err := applyTheme(themeName); err != nil {
			fmt.Fprintln(os.Stderr, "makohist:", err)
			os.Exit(2)
		}
	}
	if _, err := exec.LookPath("makoctl"); err != nil {
		fmt.Fprintln(os.Stderr, "makohist: makoctl not found in PATH")
		os.Exit(1)
	}
	p := tea.NewProgram(newModel(), tea.WithAltScreen(), tea.WithMouseCellMotion())
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "makohist:", err)
		os.Exit(1)
	}
}
