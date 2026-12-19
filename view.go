package main

import (
	"fmt"
	"hash/fnv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func appColor(app string) lipgloss.Color {
	h := fnv.New32a()
	h.Write([]byte(strings.ToLower(app)))
	return appPalette[h.Sum32()%uint32(len(appPalette))]
}

func fg(c lipgloss.TerminalColor) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }

func padRight(s string, w int, st lipgloss.Style) string {
	if gap := w - lipgloss.Width(s); gap > 0 {
		return s + st.Render(strings.Repeat(" ", gap))
	}
	return s
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func firstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if l = oneLine(l); l != "" {
			return l
		}
	}
	return ""
}

func appLabel(n Notification) string {
	if n.AppName != "" {
		return n.AppName
	}
	if n.DesktopEntry != "" {
		return n.DesktopEntry
	}
	return "unknown"
}

// ---------------------------------------------------------------- frame

func (m model) View() string {
	if m.width == 0 {
		return ""
	}
	if m.width < 50 || m.height < 12 {
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center,
			fg(cSub).Render("terminal too small"))
	}

	lw := m.leftWidth()
	rw := m.width - lw
	ph := m.paneHeight()

	listInfo := ""
	if len(m.view) > 0 {
		listInfo = fmt.Sprintf("%d/%d", m.cursor+1, len(m.view))
	}
	detailInfo := ""
	if m.vp.TotalLineCount() > m.vp.Height {
		detailInfo = fmt.Sprintf("%3.0f%%", m.vp.ScrollPercent()*100)
	}

	left := panel("Notifications", listInfo, m.renderList(lw-4, ph-2), lw, ph, m.focus == focusList)
	right := panel("Details", detailInfo, m.renderDetailPane(), rw, ph, m.focus == focusDetail)

	return lipgloss.JoinVertical(lipgloss.Left,
		m.renderHeader(),
		lipgloss.JoinHorizontal(lipgloss.Top, left, right),
		m.renderFooter(),
	)
}

// panel draws a rounded box with a title in the top border and an optional
// info label in the bottom border.
func panel(title, info, content string, w, h int, focused bool) string {
	bc, tc := cSurface, cSub
	if focused {
		bc, tc = cAccent, cAccent
	}
	b := fg(bc)
	innerW := w - 4 // borders + 1 space padding each side

	t := fg(tc).Bold(focused).Render(" " + title + " ")
	top := b.Render("╭─") + t + b.Render(strings.Repeat("─", max(w-3-lipgloss.Width(t), 0))+"╮")

	bottom := b.Render("╰" + strings.Repeat("─", max(w-2, 0)) + "╯")
	if info != "" {
		i := fg(cDim).Render(" " + info + " ")
		bottom = b.Render("╰"+strings.Repeat("─", max(w-3-lipgloss.Width(i), 0))) + i + b.Render("─╯")
	}

	lines := strings.Split(content, "\n")
	var sb strings.Builder
	sb.WriteString(top + "\n")
	for i := 0; i < h-2; i++ {
		l := ""
		if i < len(lines) {
			l = ansi.Truncate(lines[i], innerW, "")
		}
		sb.WriteString(b.Render("│") + " " + padRight(l, innerW, lipgloss.NewStyle()) + " " + b.Render("│") + "\n")
	}
	sb.WriteString(bottom)
	return sb.String()
}

func (m model) renderHeader() string {
	logo := lipgloss.NewStyle().Background(cAccent).Foreground(cBase).Bold(true).Padding(0, 1).Render("mako")
	title := fg(cTextBright).Bold(true).Render(" notification history")

	active := 0
	for _, n := range m.all {
		if n.Active {
			active++
		}
	}
	var right string
	switch {
	case m.err != nil:
		right = fg(cRed).Render("● error")
	case !m.loaded:
		right = fg(cDim).Render("loading…")
	default:
		right = fg(cSub).Render(fmt.Sprintf("%d notifications", len(m.all)))
		if active > 0 {
			right += fg(cDim).Render(" · ") + fg(cGreen).Render(fmt.Sprintf("● %d on screen", active))
		}
	}
	right += " "

	left := " " + logo + title
	gap := max(m.width-lipgloss.Width(left)-lipgloss.Width(right), 1)
	return left + strings.Repeat(" ", gap) + right
}

func (m model) renderFooter() string {
	type kv struct{ k, v string }
	var keys []kv
	if m.filtering {
		keys = []kv{{"type", "filter"}, {"↑↓", "move"}, {"enter", "apply"}, {"esc", "clear"}}
	} else {
		keys = []kv{{"j/k", "move"}, {"tab", "focus"}, {"/", "filter"}, {"enter", "open"},
			{"1-9", "action"}, {"d", "dismiss"}, {"y", "copy"}, {"q", "quit"}}
	}
	var parts []string
	for _, p := range keys {
		parts = append(parts, fg(cAccent).Bold(true).Render(p.k)+" "+fg(cDim).Render(p.v))
	}
	sep := fg(cSurface).Render("  ")
	help := " " + strings.Join(parts, sep)

	status := ""
	if m.status != "" && time.Now().Before(m.statusUntil) {
		c, icon := cGreen, "✓ "
		if m.statusErr {
			c, icon = cYellow, "! "
		}
		status = fg(c).Render(icon+m.status) + " "
	}

	// Drop help items from the right until everything fits.
	for len(parts) > 1 && lipgloss.Width(help)+lipgloss.Width(status)+1 > m.width {
		parts = parts[:len(parts)-1]
		help = " " + strings.Join(parts, sep)
	}
	if lipgloss.Width(help)+lipgloss.Width(status) > m.width {
		status = ansi.Truncate(status, max(m.width-lipgloss.Width(help)-1, 0), "…")
	}
	gap := max(m.width-lipgloss.Width(help)-lipgloss.Width(status), 0)
	return help + strings.Repeat(" ", gap) + status
}

// ---------------------------------------------------------------- list

func (m model) renderList(w, h int) string {
	var out []string
	if m.showFilter() {
		out = append(out, m.filter.View(), fg(cSurface).Render(strings.Repeat("─", w)))
		h -= 2
	}

	switch {
	case m.err != nil && !m.loaded:
		return strings.Join(append(out, "", fg(cRed).Render(ansi.Wordwrap(m.err.Error(), w, " "))), "\n")
	case !m.loaded:
		return strings.Join(append(out, "", fg(cDim).Render("loading…")), "\n")
	case len(m.view) == 0:
		msg := "No notifications yet"
		if m.filter.Value() != "" {
			msg = "Nothing matches the filter"
		}
		empty := lipgloss.Place(w, max(h, 1), lipgloss.Center, lipgloss.Center,
			fg(cDim).Italic(true).Render(msg))
		return strings.Join(append(out, empty), "\n")
	}

	end := min(m.offset+m.listRows(), len(m.view))
	for i := m.offset; i < end; i++ {
		out = append(out, renderItem(m.all[m.view[i]], i == m.cursor, m.focus == focusList, w))
		if i != end-1 {
			out = append(out, "")
		}
	}
	return strings.Join(out, "\n")
}

func renderItem(n Notification, sel, focused bool, w int) string {
	base := lipgloss.NewStyle()
	if sel {
		base = base.Background(cSelBg)
	}

	barCh, barCol := "│", cSurface
	if sel {
		barCh, barCol = "▌", cAccent
		if !focused {
			barCol = cSub
		}
	}
	if n.Urgency == "critical" {
		barCol = cRed
		if !sel {
			barCh = "┃"
		}
	}
	bar := base.Foreground(barCol).Render(barCh) + base.Render(" ")

	// line 1: summary ............ ● #id
	right := base.Foreground(cDim).Render(fmt.Sprintf("#%d", n.ID))
	if n.Active {
		right = base.Foreground(cGreen).Render("● ") + right
	}
	right = base.Render(" ") + right
	sumW := w - lipgloss.Width(bar) - lipgloss.Width(right)

	sumStyle := base.Foreground(cText)
	if sel {
		sumStyle = sumStyle.Foreground(cTextBright).Bold(true)
	}
	summary := oneLine(n.Summary)
	if summary == "" {
		summary = "(no summary)"
		sumStyle = sumStyle.Foreground(cDim).Italic(true)
	}
	l1 := bar + sumStyle.Render(ansi.Truncate(summary, sumW, "…"))
	l1 = padRight(l1, w-lipgloss.Width(right), base) + right

	// line 2: app · body preview
	app := ansi.Truncate(appLabel(n), max((w-2)/2, 8), "…")
	l2 := bar + base.Foreground(appColor(n.AppName)).Render(app)
	if prev := firstLine(n.Body); prev != "" {
		if rest := w - lipgloss.Width(l2) - 3; rest > 3 {
			l2 += base.Foreground(cDim).Render(" · ") +
				base.Foreground(cSub).Render(ansi.Truncate(prev, rest, "…"))
		}
	}
	l2 = padRight(l2, w, base)

	return l1 + "\n" + l2
}

// ---------------------------------------------------------------- detail

func (m model) renderDetailPane() string {
	if _, ok := m.selected(); !ok {
		return lipgloss.Place(m.vp.Width, m.vp.Height, lipgloss.Center, lipgloss.Center,
			fg(cDim).Italic(true).Render("Select a notification"))
	}
	return m.vp.View()
}

func renderDetail(n Notification, w int) string {
	if w < 10 {
		return ""
	}
	ac := appColor(n.AppName)
	var b strings.Builder

	// badge row
	badge := lipgloss.NewStyle().Background(ac).Foreground(cBase).Bold(true).Padding(0, 1).
		Render(ansi.Truncate(appLabel(n), max(w-16, 4), "…"))
	state := fg(cDim).Render("◌ history")
	if n.Active {
		state = fg(cGreen).Render("● on screen")
	}
	b.WriteString(badge + strings.Repeat(" ", max(w-lipgloss.Width(badge)-lipgloss.Width(state), 1)) + state)
	b.WriteString("\n\n")

	// summary
	summary := n.Summary
	sumStyle := lipgloss.NewStyle().Bold(true).Foreground(cTextBright).Width(w)
	if summary == "" {
		summary = "(no summary)"
		sumStyle = sumStyle.Foreground(cDim).Italic(true).Bold(false)
	}
	b.WriteString(sumStyle.Render(summary))
	b.WriteString("\n")

	// metadata
	dot := fg(cSurface).Render(" · ")
	meta := []string{fg(cDim).Render(fmt.Sprintf("#%d", n.ID))}
	switch n.Urgency {
	case "critical":
		meta = append(meta, fg(cRed).Bold(true).Render("▲ critical"))
	case "low":
		meta = append(meta, fg(cDim).Render("▽ low"))
	default:
		meta = append(meta, fg(cSub).Render("normal"))
	}
	if n.DesktopEntry != "" && !strings.EqualFold(n.DesktopEntry, n.AppName) {
		meta = append(meta, fg(cDim).Render(n.DesktopEntry))
	}
	if n.Category != "" {
		meta = append(meta, fg(cDim).Render(n.Category))
	}
	b.WriteString(lipgloss.NewStyle().Width(w).Render(strings.Join(meta, dot)))
	b.WriteString("\n")
	b.WriteString(fg(cSurface).Render(strings.Repeat("─", w)))
	b.WriteString("\n\n")

	// body
	if n.Body != "" {
		b.WriteString(lipgloss.NewStyle().Foreground(cText).Width(w).Render(n.Body))
	} else {
		b.WriteString(fg(cDim).Italic(true).Render("No body text"))
	}
	b.WriteString("\n")

	// actions
	if len(n.Actions) > 0 {
		b.WriteString("\n")
		b.WriteString(fg(cAccent).Bold(true).Render("ACTIONS"))
		if !n.Active {
			b.WriteString(fg(cDim).Italic(true).Render("  unavailable — dismissed"))
		}
		b.WriteString("\n")
		for i, a := range n.Actions {
			if i >= 9 {
				break
			}
			keyBg, labelC := cSurface, cText
			if !n.Active {
				keyBg, labelC = cSelBg, cDim
			}
			key := lipgloss.NewStyle().Background(keyBg).Foreground(cTextBright).Bold(true).Padding(0, 1).
				Render(fmt.Sprint(i + 1))
			label := a.Label
			if label == "" {
				label = a.Key
			}
			line := key + " " + fg(labelC).Render(label)
			if a.Key == "default" {
				line += fg(cDim).Render("  ⏎ default")
			} else if a.Label != "" {
				line += fg(cDim).Render("  " + a.Key)
			}
			b.WriteString(ansi.Truncate(line, w, "…") + "\n")
		}
	}

	return strings.TrimRight(b.String(), "\n")
}
