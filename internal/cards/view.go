package cards

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/simlf/captain-cards/internal/open"
	"github.com/simlf/captain-cards/internal/reply"
	"github.com/simlf/captain-cards/internal/theme"
	"github.com/simlf/captain-cards/internal/waiting"
)

// wideMin is the popup width from which the card list and the selected card
// sit side by side.
const wideMin = 96

func on(fg lipgloss.Color, bg lipgloss.Color) lipgloss.Style { return theme.On(fg, bg) }

func (m *model) View() string {
	if m.w == 0 {
		return ""
	}
	m.hits = m.hits[:0]
	title := m.titleBar()
	tabs := m.tabBar()
	foot := m.footer()
	bodyH := m.h - 2 - len(foot)
	if bodyH < 3 && len(foot) > 1 {
		foot = foot[len(foot)-1:]
		bodyH = m.h - 2 - len(foot)
	}
	bodyH = max(bodyH, 1)
	m.bodyH = bodyH
	var body []string
	switch {
	case m.help:
		body = m.helpView(bodyH)
	case m.tab == screenReply:
		body = m.replyBody(bodyH)
	case m.tab == screenFYI:
		body = m.columnBody(bodyH)
	case m.w >= wideMin && bodyH >= 6:
		body = m.splitBody(bodyH)
	default:
		m.wide = false
		body = m.columnBody(bodyH)
	}
	m.follow = false
	all := append([]string{title, tabs}, body...)
	all = append(all, foot...)
	return theme.Fill(strings.Join(all, "\n"), m.w, m.h)
}

// ---- bars ----

// barRow lays a left text and right-aligned buttons on one bar line, and
// registers the buttons as clickable on screen row y.
func (m *model) barRow(y int, left string, buttons []chip) string {
	bar := on(theme.Ink, theme.Bar)
	rendered := make([]string, len(buttons))
	rw := 0
	for i, b := range buttons {
		rendered[i] = b.render(m.w)
		rw += lipgloss.Width(rendered[i])
		if i > 0 {
			rw++
		}
	}
	pad := m.w - 2 - lipgloss.Width(left) - rw
	if pad < 1 {
		pad = 1
	}
	x := 1 + lipgloss.Width(left) + pad
	var right []string
	for i, b := range buttons {
		w := lipgloss.Width(rendered[i])
		m.hits = append(m.hits, span{y: y, x0: x, x1: x + w, act: b.act})
		x += w + 1
		right = append(right, rendered[i])
	}
	line := " " + left + bar.Render(strings.Repeat(" ", pad)) + strings.Join(right, bar.Render(" ")) + " "
	return fitBar(line, m.w)
}

func fitBar(line string, w int) string {
	if lw := lipgloss.Width(line); lw < w {
		return line + on(theme.Ink, theme.Bar).Render(strings.Repeat(" ", w-lw))
	}
	return line
}

func (m *model) answeredCount() (done, total int) {
	for _, i := range m.act {
		total++
		if waiting.Answered(m.d.Cards[i], m.a) {
			done++
		}
	}
	return
}

func (m *model) titleBar() string {
	bar := on(theme.Ink, theme.Bar)
	muted := bar.Foreground(theme.Muted)
	done, total := m.answeredCount()
	at := ""
	if !m.in.Reply.At.IsZero() {
		at = m.in.Reply.At.Local().Format("15:04") + " · "
	}
	progress := ""
	switch {
	case m.a != nil && m.a.Sent:
		progress = "sent"
	case total > 0:
		progress = fmt.Sprintf("%d of %d answered", done, total)
	default:
		progress = "nothing to answer"
	}
	name := on(theme.Blue, theme.Bar).Bold(true).Render
	warn := ""
	if !m.d.Structured {
		warn = bar.Foreground(theme.Orange).Render(" · no captain-cards block, split by paragraph")
	}
	words := len(strings.Fields(m.in.Reply.Text))
	lefts := []string{
		name("firstmate · last reply ") + muted.Render(fmt.Sprintf("%s%d words · %s", at, words, progress)) + warn,
		name("firstmate · last reply ") + muted.Render(fmt.Sprintf("%s%s", at, progress)),
		name("firstmate ") + muted.Render(progress),
		name("firstmate"),
	}
	send := on(theme.White, theme.Blue).Bold(true)
	plain := on(theme.Ink, theme.Card)
	sets := [][]chip{
		{{text: "? help", st: plain, act: action{kind: actHelp}}, {text: "⏎ send", st: send, act: action{kind: actSend}}, {text: "esc close", st: plain, act: action{kind: actClose}}},
		{{text: "?", st: plain, act: action{kind: actHelp}}, {text: "⏎ send", st: send, act: action{kind: actSend}}, {text: "esc", st: plain, act: action{kind: actClose}}},
		{{text: "?", st: plain, act: action{kind: actHelp}}, {text: "⏎", st: send, act: action{kind: actSend}}, {text: "esc", st: plain, act: action{kind: actClose}}},
	}
	for _, buttons := range sets {
		w := 2
		for _, b := range buttons {
			w += lipgloss.Width(b.render(m.w)) + 1
		}
		for _, l := range lefts {
			if lipgloss.Width(l)+w < m.w {
				return m.barRow(0, l, buttons)
			}
		}
	}
	return m.barRow(0, lefts[len(lefts)-1], sets[len(sets)-1])
}

// tabCount is the small "2/4" (answered of total) or the plain count on a tab.
func (m *model) tabCount(s screen) string {
	switch s {
	case screenDecisions, screenRun:
		total, done := 0, 0
		for _, i := range m.onScreen(s) {
			total++
			if waiting.Answered(m.d.Cards[i], m.a) {
				done++
			}
		}
		return fmt.Sprintf("%d/%d", done, total)
	case screenFYI:
		return fmt.Sprint(m.d.Count(reply.FYI))
	}
	return ""
}

func (m *model) openOn(s screen) bool {
	if s != screenDecisions && s != screenRun {
		return false
	}
	for _, i := range m.onScreen(s) {
		if !waiting.Answered(m.d.Cards[i], m.a) {
			return true
		}
	}
	return false
}

func (m *model) tabBar() string {
	bar := on(theme.Ink, theme.Bar)
	type tabDef struct {
		s            screen
		full, narrow string
	}
	defs := []tabDef{{screenDecisions, "1 Decisions", "1 Decisions"}, {screenRun, "2 Run", "2 Run"}, {screenFYI, "3 FYI", "3 FYI"}, {screenReply, "4 Full reply", "4 Reply"}}
	build := func(narrow, counts, keysChip bool) []chip {
		var chips []chip
		for _, d := range defs {
			label := d.full
			if narrow {
				label = d.narrow
			}
			if c := m.tabCount(d.s); counts && c != "" {
				label += " " + c
			}
			st := bar
			switch {
			case d.s == m.tab:
				st = on(theme.White, theme.Blue).Bold(true)
			case m.openOn(d.s):
				st = on(theme.Orange, theme.Bar).Bold(true)
			}
			chips = append(chips, chip{text: label, st: st, act: action{kind: actTab, n: int(d.s)}})
		}
		if keysChip {
			chips = append(chips, chip{text: "t Shortcuts", st: bar.Foreground(theme.Muted), act: action{kind: actKeys}})
		}
		return chips
	}
	width := func(cs []chip) int {
		w := 2
		for _, c := range cs {
			w += lipgloss.Width(c.render(m.w)) + 1
		}
		return w
	}
	chips := build(false, true, true)
	for _, try := range [][3]bool{{false, true, true}, {true, true, true}, {true, true, false}, {true, false, false}} {
		chips = build(try[0], try[1], try[2])
		if width(chips) <= m.w {
			break
		}
	}
	x := 1
	var parts []string
	for _, c := range chips {
		t := c.render(m.w)
		m.hits = append(m.hits, span{y: 1, x0: x, x1: x + lipgloss.Width(t), act: c.act})
		x += lipgloss.Width(t) + 1
		parts = append(parts, t)
	}
	return fitBar(" "+strings.Join(parts, bar.Render(" ")), m.w)
}

// ---- footer ----

func (m *model) hints() string {
	switch {
	case m.editing:
		return "writing · ⏎ keep · esc cancel · ctrl+u clear"
	case m.tab == screenReply:
		return "j/k or wheel scroll · pgup/pgdn page · esc back to the cards · 1-4 screens"
	case m.tab == screenFYI:
		return "p open PR · j/k next · wheel scroll · 1-4 or ←/→ screens · f back · ⏎ send everything · esc close"
	case m.tab == screenRun:
		x := "x open in split"
		if c, ok := m.focused(); ok {
			if _, ran := m.ranAt(c.ID); ran {
				x = "x already run, X run again"
			}
		}
		return x + " · y copy · p open PR · o attach output · w note · D dismiss · S dismiss stale · tab next · 1-4 screens · click works too · ⏎ send"
	}
	return "a-h pick · w write · p open PR · D dismiss · S dismiss stale · tab or j/k next card · 1-4 or ←/→ screens · click works too · ⏎ send"
}

func (m *model) footer() []string {
	bar := on(theme.Ink, theme.Bar)
	muted := bar.Foreground(theme.Muted)
	cell := func(st lipgloss.Style, text string) []string {
		var out []string
		for _, l := range wrapLines(text, m.w-2) {
			out = append(out, fitBar(" "+st.Render(l), m.w))
		}
		return out
	}
	var status []string
	switch {
	case m.status != "":
		status = cell(bar.Foreground(theme.Orange), m.status)
	case m.a != nil && m.a.Sent:
		status = cell(muted, "already sent once · ⏎ sends again")
	default:
		p := m.preview()
		if p == "" {
			p = "Nothing answered yet. Pick an option (a, b...) or write (w), then ⏎ sends your answers."
		}
		status = cell(muted, "will send: "+p)
		if m.preview() == "" {
			status = cell(muted, p)
		}
	}
	if m.h < 14 {
		if m.status != "" || len(cell(muted, m.hints())) > 1 {
			return status[:1]
		}
		return cell(muted, m.hints())
	}
	hint := cell(muted, m.hints())
	if len(hint) > 2 {
		hint = hint[:2]
	}
	if len(status) > 2 {
		status = status[:2]
	}
	return append(hint, status...)
}

func (m *model) preview() string {
	var parts []string
	for _, i := range m.act {
		c := m.d.Cards[i]
		if o, ok := m.a.Choice[c.ID]; ok && o < len(c.Options) {
			parts = append(parts, fmt.Sprintf("%s → %c", c.ID, 'a'+o))
		} else if m.a.Note[c.ID] != "" {
			parts = append(parts, c.ID+" → ✎")
		}
		if _, ran := m.outputs[c.ID]; ran && c.Kind == reply.Run && m.attach(c.ID) {
			parts = append(parts, c.ID+" output")
		}
	}
	return strings.Join(parts, " · ")
}

// ---- bodies ----

func (m *model) tldrBox(w int) block {
	var b block
	if strings.TrimSpace(m.d.TLDR) == "" {
		return b
	}
	var in block
	in.add(on(theme.Purple, theme.Card).Bold(true).Render("TL;DR"))
	for _, l := range wrapLines(m.d.TLDR, w-4) {
		in.add(on(theme.Ink, theme.Card).Render(l))
	}
	return in.boxed(theme.Line, w)
}

func (m *model) emptyNote(w int, text string) block {
	var b block
	for _, l := range wrapLines(text, w-2) {
		b.add(on(theme.Muted, theme.Paper).Render(" " + l))
	}
	return b
}

// columnBody is the single-column layout: the TL;DR and every card of the
// screen in full, scrolled to the selected one.
func (m *model) columnBody(h int) []string {
	w := m.w
	var b block
	b.append(m.tldrBox(w - 1))
	first := true
	b.sel0, b.sel1 = 0, 0
	var cards []int
	if m.tab == screenFYI {
		cards = m.onScreen(screenFYI)
	} else {
		cards = m.onScreen(m.tab)
	}
	if len(cards) == 0 {
		b.append(m.emptyNote(w-1, m.emptyText()))
	}
	carriedShown := false
	for n, i := range cards {
		c := m.d.Cards[i]
		if c.Carried && !carriedShown {
			carriedShown = true
			b.append(m.emptyNote(w-1, stillOpen))
		}
		selected := false
		if c.Kind == reply.FYI {
			selected = n == m.fyiSel
		} else if cur, ok := m.curCard(); ok {
			selected = cur.ID == c.ID
		}
		top := len(b.lines)
		cb := m.cardBlock(c, selected, w-1)
		b.append(cb)
		if selected {
			b.sel0, b.sel1 = top, len(b.lines)-1
			if first {
				b.sel0 = 0
			}
		}
		first = false
	}
	return m.viewport(b, 0, 2, w, h, &m.lscroll, m.follow)
}

// openAge is "open 3d", plus "stale" past the threshold.
func openAge(c reply.Card) string {
	s := "open " + age(c.Since)
	if open.Stale(c, time.Now()) {
		s += " · stale"
	}
	return s
}

const stillOpen = "Still open, from earlier replies (oldest first)"

// age is how long a carried card has waited: "5m", "3h", "2d".
func age(since int64) string {
	d := time.Since(time.Unix(since, 0))
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%dm", max(1, int(d.Minutes())))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

func (m *model) emptyText() string {
	switch m.tab {
	case screenRun:
		return "No command for you in this reply."
	case screenFYI:
		return "No news in this reply."
	}
	return "No decision for you in this reply."
}

// splitBody is the wide layout: the list of cards on the left, the selected
// card in full on the right.
func (m *model) splitBody(h int) []string {
	m.wide = true
	lw := min(52, max(32, m.w*36/100))
	rw := m.w - lw - 1
	m.leftEnd = lw + 1
	var left block
	left.append(m.tldrBox(lw - 1))
	cur, hasCur := m.curCard()
	cards := m.onScreen(m.tab)
	if len(cards) == 0 {
		left.append(m.emptyNote(lw-1, m.emptyText()))
	}
	carriedShown := false
	for n, i := range cards {
		c := m.d.Cards[i]
		if c.Carried && !carriedShown {
			carriedShown = true
			left.append(m.emptyNote(lw-1, stillOpen))
		}
		selected := hasCur && cur.ID == c.ID
		top := len(left.lines)
		row := m.listRow(c, selected, lw-1)
		left.append(row)
		if selected {
			left.sel0, left.sel1 = top, len(left.lines)-1
			if n == 0 {
				left.sel0 = 0
			}
		}
	}
	var right block
	if hasCur && len(cards) > 0 {
		right = m.cardBlock(cur, true, rw-1)
		right.sel0, right.sel1 = 0, 0
	} else {
		right = m.emptyNote(rw-1, m.emptyText())
	}
	l := m.viewport(left, 0, 2, lw, h, &m.lscroll, m.follow)
	r := m.viewport(right, lw+1, 2, rw, h, &m.dscroll, false)
	gap := on(theme.Ink, theme.Paper).Render(" ")
	out := make([]string, h)
	for i := range out {
		out[i] = l[i] + gap + r[i]
	}
	return out
}

func (m *model) replyBody(h int) []string {
	var b block
	for _, l := range renderMarkdown(m.d.Body, m.w-4) {
		b.add(on(theme.Ink, theme.Paper).Render("  ") + l)
	}
	return m.viewport(b, 0, 2, m.w, h, &m.rscroll, false)
}

func (m *model) helpView(h int) []string {
	rows := [][2]string{
		{"Move", "tab, j or down: next card · shift+tab, k or up: previous · home, end: first, last"},
		{"Screens", "1 decisions · 2 run · 3 FYI · 4 full reply · left and right or [ ] switch · f FYI · r full reply · t shortcut trainer"},
		{"Answer", "a to h pick an option (again to undo) · w write your own · enter sends every answer to firstmate"},
		{"Run cards", "x opens a shell with the command typed, not run · X run it again · y copy · o attach the output or not"},
		{"PR links", "p opens a pull request listed on the card in the browser (a number picks one of several) · click a link, or ctrl/cmd-click it in terminals that support links"},
		{"Dismiss", "D (shift+d) drops the selected card for good; sending your answers also closes the cards you answered. S dismisses every stale card (open longer than CAPTAIN_CARDS_STALE_DAYS, default 2)"},
		{"Scroll", "pgup, pgdn, ctrl+u, ctrl+d or the mouse wheel"},
		{"Mouse", "click a card to select it, an option to answer, a tab to switch, a button to act"},
		{"Close", "esc or q closes (in the full reply it goes back to the cards) · any key closes this help"},
	}
	iw := min(m.w-6, 90)
	var in block
	in.add(on(theme.Blue, theme.Card).Bold(true).Render("Keys and mouse"))
	in.add("")
	for _, r := range rows {
		for i, l := range hang(fmt.Sprintf("%-11s", r[0]), r[1], iw-4) {
			if i == 0 {
				in.add(on(theme.Purple, theme.Card).Bold(true).Render(l[:11]) + on(theme.Ink, theme.Card).Render(l[11:]))
			} else {
				in.add(on(theme.Ink, theme.Card).Render(l))
			}
		}
	}
	box := in.boxed(theme.Blue, iw)
	lines := box.lines
	if len(lines) > h {
		lines = lines[:h]
	}
	placed := lipgloss.Place(m.w, h, lipgloss.Center, lipgloss.Center, strings.Join(lines, "\n"),
		lipgloss.WithWhitespaceBackground(theme.Paper))
	return strings.Split(placed, "\n")
}

// ---- cards ----

func (m *model) answerText(c reply.Card) (string, bool) {
	var parts []string
	switch c.Kind {
	case reply.Decide:
		if o, ok := m.a.Choice[c.ID]; ok && o < len(c.Options) {
			parts = append(parts, fmt.Sprintf("%c · %s", 'a'+o, c.Options[o]))
		}
	case reply.Run:
		if at, ran := m.ranAt(c.ID); ran {
			s := "ran at " + at
			if _, has := m.outputs[c.ID]; has {
				if m.attach(c.ID) {
					s += ", output attached"
				} else {
					s += ", output not sent"
				}
			}
			parts = append(parts, s)
		}
	}
	if n := m.a.Note[c.ID]; n != "" {
		parts = append(parts, "✎ "+n)
	}
	return strings.Join(parts, " · "), len(parts) > 0
}

// listRow is one card in the list pane: status, id, project and the full
// question or reason, wrapped (never cut), plus the answer once given.
func (m *model) listRow(c reply.Card, selected bool, w int) block {
	iw := w - 4
	mark, col := "○", theme.Orange
	if waiting.Answered(c, m.a) {
		mark, col = "✓", theme.Green
	}
	var in block
	cursor := "  "
	if selected {
		cursor = "▶ "
	}
	head := cursor + mark + " " + c.ID + "  " + c.Project
	if c.Carried {
		head += " · " + openAge(c)
	}
	for _, l := range wrapLines(head, iw) {
		in.add(on(col, theme.Card).Bold(true).Render(l))
	}
	for _, l := range wrapLines(c.Text, iw) {
		in.add(on(theme.Ink, theme.Card).Bold(selected).Render(l))
	}
	if c.Kind == reply.Run {
		for _, l := range wrapLines("$ "+c.Command, iw) {
			in.add(on(theme.Muted, theme.Code).Render(l))
		}
	}
	if ans, ok := m.answerText(c); ok {
		for _, l := range hang("→ ", ans, iw) {
			in.add(on(theme.Green, theme.Card).Render(l))
		}
	}
	border := theme.Line
	if selected {
		border = theme.Blue
	}
	box := in.boxed(border, w)
	for y := range box.lines {
		box.spans = append(box.spans, span{y: y, x0: 0, x1: w, act: action{kind: actSelect, id: c.ID}})
	}
	return box
}

// badge is the right-aligned state of a card.
func (m *model) badge(c reply.Card) (string, lipgloss.Color) {
	switch c.Kind {
	case reply.Run:
		if at, ran := m.ranAt(c.ID); ran {
			return "✓ ran " + at, theme.Green
		}
		if m.a.Note[c.ID] != "" {
			return "✎ noted", theme.Green
		}
		return "not run yet", theme.Orange
	case reply.Decide:
		if waiting.Answered(c, m.a) {
			return "✓ answered", theme.Green
		}
		return "waiting for you", theme.Orange
	}
	return "", theme.Muted
}

// headLine is "D1 project" on the left and the card state on the right.
func (m *model) headLine(b *block, c reply.Card, idColor lipgloss.Color, extra string, extraColor lipgloss.Color, iw int) {
	badge, bcol := m.badge(c)
	if c.Carried {
		if extra != "" {
			extra += " · "
		}
		extra += openAge(c)
	}
	left := c.ID + " " + c.Project
	if extra != "" {
		left += " · " + extra
	}
	gap := iw - lipgloss.Width(left) - lipgloss.Width(badge)
	if badge == "" || gap < 1 {
		for _, l := range wrapLines(left, iw) {
			b.add(on(idColor, theme.Card).Bold(true).Render(l))
		}
		if badge != "" {
			b.add(on(bcol, theme.Card).Bold(true).Render(badge))
		}
		return
	}
	line := on(idColor, theme.Card).Bold(true).Render(c.ID) + on(theme.Muted, theme.Card).Render(" "+c.Project)
	if extra != "" {
		line += on(theme.Muted, theme.Card).Render(" · ") + on(extraColor, theme.Card).Render(extra)
	}
	b.add(line + on(theme.Ink, theme.Card).Render(strings.Repeat(" ", gap)) + on(bcol, theme.Card).Bold(true).Render(badge))
}

func (m *model) noteLines(b *block, c reply.Card, focused bool, iw int) {
	if m.editing && focused {
		for _, l := range wrapLines(string(m.buf)+"▏", iw) {
			b.add(on(theme.Ink, theme.Code).Width(iw).Render(l))
		}
		b.add(on(theme.Muted, theme.Card).Render("⏎ keep · esc cancel · ctrl+u clear"))
	} else if n := m.a.Note[c.ID]; n != "" {
		for _, l := range hang("✎ ", n, iw) {
			b.addAct(on(theme.Purple, theme.Card).Render(l), action{kind: actWrite, id: c.ID})
		}
	}
}

// cardBlock draws one card in full inside a box of outer width w.
func (m *model) cardBlock(c reply.Card, focused bool, w int) block {
	iw := w - 4
	var in block
	border := theme.Line
	switch c.Kind {
	case reply.Decide:
		if focused {
			border = theme.Orange
		}
		m.headLine(&in, c, theme.Orange, "", theme.Muted, iw)
		for _, l := range wrapLines(c.Text, iw) {
			in.add(on(theme.Ink, theme.Card).Bold(true).Render(l))
		}
		if c.Why != "" {
			for _, l := range hang("why · ", c.Why, iw) {
				in.add(on(theme.Muted, theme.Card).Render(l))
			}
		}
		in.add("")
		chosen, has := m.a.Choice[c.ID]
		for i, o := range c.Options {
			mark := "○ "
			st := on(theme.Ink, theme.Card)
			if has && chosen == i {
				mark = "● "
				st = on(theme.White, theme.Blue).Bold(true)
			}
			for _, l := range hang(fmt.Sprintf("%s%c  ", mark, 'a'+i), o, iw) {
				in.addAct(st.Width(iw).Render(l), action{kind: actPick, id: c.ID, n: i})
			}
		}
		label := "w  write your answer"
		if len(c.Options) > 0 {
			label = "w  or write your own answer"
		}
		if m.a.Note[c.ID] != "" {
			label = "w  edit your written answer"
		}
		if !(m.editing && focused) {
			in.addAct(on(theme.Ink, theme.Bar).Width(iw).Render(label), action{kind: actWrite, id: c.ID})
		}
		m.noteLines(&in, c, focused, iw)
	case reply.Run:
		risk, riskColor := "read-only", theme.Green
		if c.Changes {
			risk, riskColor = "changes things", theme.Orange
		}
		if focused {
			border = riskColor
		}
		m.headLine(&in, c, theme.Green, risk, riskColor, iw)
		if c.Text != "" {
			for _, l := range hang("why · ", c.Text, iw) {
				in.add(on(theme.Ink, theme.Card).Render(l))
			}
		}
		in.add("")
		for _, l := range wrapLines("$ "+c.Command, iw) {
			in.add(on(theme.Ink, theme.Code).Width(iw).Render(l))
		}
		in.add("")
		var chips []chip
		if _, ran := m.ranAt(c.ID); ran {
			chips = append(chips, chip{text: "X · run again in split (typed, not run)", short: "X run again", st: on(theme.White, theme.Orange).Bold(true), act: action{kind: actRun, id: c.ID, n: 1}})
		} else {
			chips = append(chips, chip{text: "x · open in split (typed, not run)", short: "x split", st: on(theme.White, theme.Green).Bold(true), act: action{kind: actRun, id: c.ID}})
		}
		chips = append(chips, chip{text: "y · copy", st: on(theme.Ink, theme.Bar), act: action{kind: actCopy, id: c.ID}})
		out, hasOut := m.outputs[c.ID]
		if hasOut {
			label := "o · output attached ✓"
			if !m.attach(c.ID) {
				label = "o · output not sent"
			}
			chips = append(chips, chip{text: label, st: on(theme.Ink, theme.Bar), act: action{kind: actAttach, id: c.ID}})
		}
		chips = append(chips, chip{text: "w · note", st: on(theme.Ink, theme.Bar), act: action{kind: actWrite, id: c.ID}})
		in.addChips(chips, iw, on(theme.Ink, theme.Card).Render(" "))
		if pane, ok := m.a.Split[c.ID]; ok && !hasOut {
			in.add(on(theme.Muted, theme.Card).Render("typed in " + pane + ", not run yet. Run it, then reopen the cards."))
		}
		if hasOut {
			title := "output, sent with your answers"
			if !m.attach(c.ID) {
				title = "output, not sent"
			}
			in.add("")
			in.add(on(theme.Muted, theme.Card).Bold(true).Render(title))
			for _, line := range strings.Split(out, "\n") {
				for _, l := range wrapLines(line, iw) {
					in.add(on(theme.Ink, theme.Code).Width(iw).Render(l))
				}
			}
		}
		m.noteLines(&in, c, focused, iw)
	case reply.FYI:
		if focused {
			border = theme.Blue
		}
		head := c.ID
		if c.Project != "" {
			head += " " + c.Project
		}
		in.add(on(theme.Green, theme.Card).Bold(true).Render(head))
		for _, l := range wrapLines(c.Text, iw) {
			in.add(on(theme.Ink, theme.Card).Render(l))
		}
	}
	m.prLines(&in, c, iw)
	box := in.boxed(border, w)
	if c.Kind == reply.FYI {
		for y := range box.lines {
			box.spans = append(box.spans, span{y: y, x0: 0, x1: w, act: action{kind: actSelect, id: c.ID}})
		}
	} else {
		// a click on the card's text (not on an option or button) selects it
		box.spans = append([]span{{y: 0, x0: 0, x1: w, act: action{kind: actSelect, id: c.ID}}}, box.spans...)
		for y := 1; y < len(box.lines); y++ {
			box.spans = append([]span{{y: y, x0: 0, x1: w, act: action{kind: actSelect, id: c.ID}}}, box.spans...)
		}
	}
	return box
}

// prLines lists the card's PR links, clickable and as terminal hyperlinks.
func (m *model) prLines(b *block, c reply.Card, iw int) {
	urls := c.PRURLs()
	if len(urls) == 0 {
		return
	}
	b.add("")
	for i, u := range urls {
		label := "p  ↗ " + prLabel(u)
		if len(urls) > 1 {
			label = fmt.Sprintf("p %d ↗ %s", i+1, prLabel(u))
		}
		link := "\x1b]8;;" + u + "\x1b\\" + on(theme.Blue, theme.Card).Underline(true).Render(label) + "\x1b]8;;\x1b\\"
		if len(urls) > 1 {
			b.addAct(link, action{kind: actOpenPR, id: c.ID, n: i})
		} else {
			b.addAct(link, action{kind: actOpenPR, id: c.ID})
		}
	}
}
