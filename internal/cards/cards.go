// Package cards is the reply-cards popup: firstmate's latest reply split into
// a TL;DR, decision cards, run-by-you command cards and FYI cards, answered in
// place and sent back as one message.
package cards

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/simlf/captain-cards/internal/reply"
	"github.com/simlf/captain-cards/internal/state"
	"github.com/simlf/captain-cards/internal/term"
	"github.com/simlf/captain-cards/internal/theme"
)

const stateFile = "answers.json"

// outputLines caps how much command output goes back to firstmate.
const outputLines = 30

// Input is what the popup needs to start.
type Input struct {
	Reply   reply.Reply
	Host    term.Host
	Captain term.Captain
	Found   bool // Captain is a live pane
	Home    string
}

type model struct {
	in      Input
	d       reply.Digest
	file    *state.File
	a       *state.Answers
	act     []int // indexes of actionable cards (decide, run) in d.Cards
	focus   int
	editing bool
	buf     []rune
	showFYI bool
	reading bool // full reply view
	scroll  int
	outputs map[string]string
	status  string
	w, h    int
	quitMsg string
}

// Run starts the popup and returns a line to print after it closes.
func Run(in Input) (string, error) {
	m := &model{in: in, d: reply.Parse(in.Reply.Text), file: &state.File{}, outputs: map[string]string{}}
	if err := state.Load(stateFile, m.file); err != nil {
		return "", err
	}
	m.a = m.file.For(in.Reply.ID())
	for i, c := range m.d.Cards {
		if c.Kind != reply.FYI {
			m.act = append(m.act, i)
		}
	}
	m.captureOutputs()
	p := tea.NewProgram(m, tea.WithAltScreen())
	_, err := p.Run()
	_ = state.Save(stateFile, m.file)
	return m.quitMsg, err
}

// captureOutputs reads back what the captain ran in each split.
func (m *model) captureOutputs() {
	for id, pane := range m.a.Split {
		c, ok := m.card(id)
		if !ok {
			continue
		}
		raw, err := m.in.Host.Read(pane, 200)
		if err != nil {
			continue // pane closed: nothing to attach
		}
		if out, ran := Extract(c.Command, raw); ran {
			m.outputs[id] = out
			if _, seen := m.a.Ran[id]; !seen {
				m.a.Ran[id] = time.Now().Unix()
			}
		}
	}
}

// Extract returns the output printed after the last line that shows the
// command, without trailing blank lines and without the next prompt line.
func Extract(command, raw string) (string, bool) {
	lines := strings.Split(strings.ReplaceAll(raw, "\r", ""), "\n")
	at := -1
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.Contains(lines[i], command) {
			at = i
			break
		}
	}
	if at < 0 {
		return "", false
	}
	out := lines[at+1:]
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
		out = out[:len(out)-1]
	}
	if len(out) == 0 {
		return "", false // typed but not run yet
	}
	// the last line is the fresh prompt when the command has finished
	if len(out) > 1 {
		out = out[:len(out)-1]
	}
	if len(out) > outputLines {
		out = append([]string{fmt.Sprintf("… %d earlier lines cut", len(out)-outputLines)}, out[len(out)-outputLines:]...)
	}
	return strings.Join(out, "\n"), true
}

func (m *model) card(id string) (reply.Card, bool) {
	for _, c := range m.d.Cards {
		if c.ID == id {
			return c, true
		}
	}
	return reply.Card{}, false
}

func (m *model) focused() (reply.Card, bool) {
	if len(m.act) == 0 {
		return reply.Card{}, false
	}
	return m.d.Cards[m.act[m.focus]], true
}

func (m *model) Init() tea.Cmd { return nil }

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tea.KeyMsg:
		if m.editing {
			return m, m.editKey(msg)
		}
		if m.reading {
			switch msg.String() {
			case "j", "down":
				m.scroll++
			case "k", "up":
				if m.scroll > 0 {
					m.scroll--
				}
			case "r", "esc", "q":
				m.reading, m.scroll = false, 0
			}
			return m, nil
		}
		return m, m.key(msg)
	}
	return m, nil
}

func (m *model) key(msg tea.KeyMsg) tea.Cmd {
	m.status = ""
	c, has := m.focused()
	k := msg.String()
	switch k {
	case "q", "esc", "ctrl+c":
		return tea.Quit
	case "tab", "j", "down":
		if len(m.act) > 0 {
			m.focus = (m.focus + 1) % len(m.act)
		}
	case "shift+tab", "k", "up":
		if len(m.act) > 0 {
			m.focus = (m.focus + len(m.act) - 1) % len(m.act)
		}
	case "f":
		m.showFYI = !m.showFYI
	case "r":
		m.reading = true
	case "w":
		if has {
			m.editing = true
			m.buf = []rune(m.a.Note[c.ID])
		}
	case "x", "X":
		if has && c.Kind == reply.Run {
			if at, ran := m.ranAt(c.ID); ran && k == "x" {
				m.status = fmt.Sprintf("already run at %s: press X (shift+x) to run again", at)
				return nil
			}
			return m.openSplit(c)
		}
	case "y":
		if has && c.Kind == reply.Run {
			if err := copyText(c.Command); err != nil {
				m.status = "copy failed: " + err.Error()
			} else {
				m.status = "copied: " + c.Command
			}
		}
	case "o":
		if has && c.Kind == reply.Run {
			m.a.Attach[c.ID] = !m.attach(c.ID)
		}
	case "enter":
		return m.send()
	default:
		if has && c.Kind == reply.Decide && len(k) == 1 && k[0] >= 'a' && k[0] <= 'h' {
			i := int(k[0] - 'a')
			if i < len(c.Options) {
				if cur, ok := m.a.Choice[c.ID]; ok && cur == i {
					delete(m.a.Choice, c.ID)
				} else {
					m.a.Choice[c.ID] = i
				}
			}
		}
	}
	return nil
}

func (m *model) editKey(msg tea.KeyMsg) tea.Cmd {
	c, _ := m.focused()
	switch msg.Type {
	case tea.KeyEsc:
		m.editing = false
	case tea.KeyEnter:
		if s := strings.TrimSpace(string(m.buf)); s != "" {
			m.a.Note[c.ID] = s
		} else {
			delete(m.a.Note, c.ID)
		}
		m.editing = false
		_ = state.Save(stateFile, m.file)
	case tea.KeyBackspace:
		if len(m.buf) > 0 {
			m.buf = m.buf[:len(m.buf)-1]
		}
	case tea.KeyCtrlU:
		m.buf = nil
	case tea.KeySpace:
		m.buf = append(m.buf, ' ')
	case tea.KeyRunes:
		m.buf = append(m.buf, msg.Runes...)
	}
	return nil
}

// ranAt is the HH:MM a run card's output was first seen, when it was run.
func (m *model) ranAt(id string) (string, bool) {
	t, ok := m.a.Ran[id]
	if !ok {
		return "", false
	}
	return time.Unix(t, 0).Format("15:04"), true
}

// attach defaults to true once a split exists.
func (m *model) attach(id string) bool {
	v, set := m.a.Attach[id]
	return !set || v
}

// openSplit opens a shell under the captain pane and TYPES the command there.
// It never presses Enter: the captain reads it and runs it by hand.
func (m *model) openSplit(c reply.Card) tea.Cmd {
	if !m.in.Found {
		m.status = "no captain pane found: y copies the command instead"
		return nil
	}
	if strings.ContainsAny(c.Command, "\n\r") {
		m.status = "multi-line command: copy it with y"
		return nil
	}
	pane, err := m.in.Host.SplitTyped(m.in.Captain, c.Command, homeDir())
	if err != nil {
		m.status = err.Error()
		return nil
	}
	m.a.Split[c.ID] = pane
	m.quitMsg = fmt.Sprintf("%s typed in pane %s, not run. Run it, then reopen the cards to attach its output.", c.ID, pane)
	return tea.Quit
}

// Message builds what goes back to firstmate. Empty when nothing is answered.
func (m *model) Message() string {
	var lines []string
	for _, i := range m.act {
		c := m.d.Cards[i]
		switch c.Kind {
		case reply.Decide:
			var parts []string
			if o, ok := m.a.Choice[c.ID]; ok && o < len(c.Options) {
				parts = append(parts, c.Options[o])
			}
			if n := m.a.Note[c.ID]; n != "" {
				parts = append(parts, n)
			}
			if len(parts) > 0 {
				lines = append(lines, fmt.Sprintf("- %s (%s: %s) → %s", c.ID, c.Project, c.Text, strings.Join(parts, " — ")))
			}
		case reply.Run:
			out, ran := m.outputs[c.ID]
			note := m.a.Note[c.ID]
			if ran && m.attach(c.ID) {
				lines = append(lines, fmt.Sprintf("- %s ran `%s`, output:\n```\n%s\n```", c.ID, c.Command, out))
			}
			if note != "" {
				lines = append(lines, fmt.Sprintf("- %s (`%s`): %s", c.ID, c.Command, note))
			}
		}
	}
	if len(lines) == 0 {
		return ""
	}
	head := "Answers to your last reply"
	if !m.in.Reply.At.IsZero() {
		head += " of " + m.in.Reply.At.Local().Format("15:04")
	}
	return head + " (captain-cards):\n" + strings.Join(lines, "\n")
}

func (m *model) send() tea.Cmd {
	msg := m.Message()
	if msg == "" {
		m.status = "nothing answered yet: pick an option (a, b…) or write (w)"
		return nil
	}
	if !m.in.Found {
		if err := copyText(msg); err != nil {
			m.status = "no captain pane and copy failed: " + err.Error()
			return nil
		}
		m.quitMsg = "No captain pane found: answers copied to the clipboard."
		return tea.Quit
	}
	if err := m.in.Host.Prompt(m.in.Captain, msg); err != nil {
		m.status = err.Error()
		return nil
	}
	m.a.Sent = true
	m.quitMsg = "Sent to firstmate."
	return tea.Quit
}

func copyText(s string) error {
	cmd := exec.Command("pbcopy")
	if _, err := exec.LookPath("pbcopy"); err != nil {
		cmd = exec.Command("wl-copy")
	}
	cmd.Stdin = strings.NewReader(s)
	return cmd.Run()
}

func homeDir() string {
	h, _ := os.UserHomeDir()
	return h
}

// ---- view ----

func (m *model) View() string {
	if m.w == 0 {
		return ""
	}
	if m.reading {
		return m.readView()
	}
	header := m.header()
	footer := m.footer()
	bodyH := m.h - lipgloss.Height(header) - lipgloss.Height(footer)
	var body string
	if m.w >= 110 {
		leftW := m.w * 36 / 100
		rightW := m.w - leftW - 3
		left := m.leftColumn(leftW)
		right, focusTop := m.rightColumn(rightW)
		right = clip(right, bodyH, focusTop)
		left = clip(left, bodyH, 0)
		gap := theme.On(theme.Ink, theme.Paper).Render(" ")
		body = lipgloss.JoinHorizontal(lipgloss.Top, gap, left, gap, right)
	} else {
		left := m.leftColumn(m.w - 2)
		right, focusTop := m.rightColumn(m.w - 2)
		all := lipgloss.JoinVertical(lipgloss.Left, left, right)
		body = clip(all, bodyH, lipgloss.Height(left)+focusTop)
	}
	body = lipgloss.NewStyle().Background(theme.Paper).Width(m.w).Height(bodyH).MaxHeight(bodyH).Render(body)
	return theme.Fill(lipgloss.JoinVertical(lipgloss.Left, header, body, footer), m.w, m.h)
}

func (m *model) header() string {
	bar := theme.On(theme.Ink, theme.Bar)
	at := ""
	if !m.in.Reply.At.IsZero() {
		at = m.in.Reply.At.Local().Format("15:04") + " · "
	}
	words := len(strings.Fields(m.in.Reply.Text))
	left := theme.On(theme.Blue, theme.Bar).Bold(true).Render("firstmate · last reply ") +
		bar.Foreground(theme.Muted).Render(fmt.Sprintf("%s%d words → %d cards", at, words, len(m.d.Cards)+1))
	if !m.d.Structured {
		left += bar.Foreground(theme.Orange).Render("  · no captain-cards block, split by paragraph")
	}
	right := bar.Foreground(theme.Muted).Render("r full reply · esc close")
	pad := m.w - lipgloss.Width(left) - lipgloss.Width(right) - 2
	if pad < 1 {
		pad = 1
	}
	return bar.Width(m.w).Padding(0, 1).Render(left + bar.Render(strings.Repeat(" ", pad)) + right)
}

func (m *model) leftColumn(w int) string {
	paper := theme.On(theme.Ink, theme.Paper)
	var parts []string
	tl := theme.On(theme.Purple, theme.Card).Bold(true).Render("TL;DR") + "\n" +
		theme.On(theme.Ink, theme.Card).Render(wrap(m.d.TLDR, w-4))
	parts = append(parts, theme.Box(theme.Line, w-2).Render(tl))

	fyis := 0
	for _, c := range m.d.Cards {
		if c.Kind == reply.FYI {
			fyis++
		}
	}
	if fyis > 0 {
		arrow := "▸"
		if m.showFYI {
			arrow = "▾"
		}
		parts = append(parts, paper.Foreground(theme.Green).Bold(true).Render(fmt.Sprintf("FYI · %d  ", fyis))+paper.Foreground(theme.Muted).Render("f "+arrow))
		for _, c := range m.d.Cards {
			if c.Kind != reply.FYI {
				continue
			}
			text := c.Text
			if c.Project != "" {
				text = c.Project + " · " + text
			}
			if !m.showFYI {
				text = firstLine(text, w-6)
			}
			parts = append(parts, theme.Box(theme.Line, w-2).Render(theme.On(theme.Ink, theme.Card).Render(wrap(text, w-4))))
		}
	}
	for _, i := range m.act {
		c := m.d.Cards[i]
		if out, ok := m.outputs[c.ID]; ok {
			s := theme.On(theme.Muted, theme.Card).Bold(true).Render("SHELL · "+c.ID) + "\n" +
				theme.On(theme.Ink, theme.Card).Render("$ "+c.Command) + "\n" +
				theme.On(theme.Muted, theme.Card).Render(lastLines(out, 6, w-4))
			parts = append(parts, theme.Box(theme.Line, w-2).Render(s))
		}
	}
	return lipgloss.NewStyle().Background(theme.Paper).Width(w).Render(lipgloss.JoinVertical(lipgloss.Left, parts...))
}

// rightColumn renders decision and run cards and returns the line where the
// focused card starts, so the caller can scroll to it.
func (m *model) rightColumn(w int) (string, int) {
	paper := theme.On(theme.Ink, theme.Paper)
	var parts []string
	focusTop, line := 0, 0
	add := func(s string) {
		parts = append(parts, s)
		line += lipgloss.Height(s)
	}
	sections := []struct {
		kind  reply.Kind
		title string
		color lipgloss.Color
	}{{reply.Decide, "DECISIONS", theme.Orange}, {reply.Run, "RUN BY YOU", theme.Green}}
	for _, s := range sections {
		n := m.d.Count(s.kind)
		if n == 0 {
			continue
		}
		add(paper.Foreground(s.color).Bold(true).Render(fmt.Sprintf("%s · %d", s.title, n)))
		for ai, i := range m.act {
			c := m.d.Cards[i]
			if c.Kind != s.kind {
				continue
			}
			if ai == m.focus {
				focusTop = line
			}
			add(m.cardView(c, ai == m.focus, w-2))
		}
	}
	if len(parts) == 0 {
		add(paper.Foreground(theme.Muted).Render("Nothing needs you in this reply."))
	}
	return lipgloss.NewStyle().Background(theme.Paper).Width(w).Render(lipgloss.JoinVertical(lipgloss.Left, parts...)), focusTop
}

func (m *model) cardView(c reply.Card, focused bool, w int) string {
	on := func(fg lipgloss.Color) lipgloss.Style { return theme.On(fg, theme.Card) }
	border := theme.Line
	var b strings.Builder
	switch c.Kind {
	case reply.Decide:
		if focused {
			border = theme.Orange
		}
		b.WriteString(on(theme.Orange).Bold(true).Render(c.ID) + on(theme.Muted).Render(" "+c.Project) + "\n")
		b.WriteString(on(theme.Ink).Bold(true).Render(wrap(c.Text, w-4)) + "\n")
		if c.Why != "" {
			b.WriteString(on(theme.Muted).Render(wrap(c.Why, w-4)) + "\n")
		}
		chosen, has := m.a.Choice[c.ID]
		var opts []string
		for i, o := range c.Options {
			label := fmt.Sprintf(" %c · %s ", 'a'+i, o)
			st := theme.On(theme.Ink, theme.Bar)
			if has && chosen == i {
				st = theme.On(theme.White, theme.Blue).Bold(true)
				label = strings.TrimRight(label, " ") + " ✓ "
			}
			opts = append(opts, st.Render(label))
		}
		opts = append(opts, theme.On(theme.Ink, theme.Bar).Render(" w · write "))
		b.WriteString(joinWrap(opts, w-4, on(theme.Ink).Render(" ")))
	case reply.Run:
		risk, riskColor := "read-only", theme.Green
		if c.Changes {
			risk, riskColor = "changes things", theme.Orange
		}
		if focused {
			border = riskColor
		}
		b.WriteString(on(theme.Green).Bold(true).Render(c.ID) + on(theme.Muted).Render(" "+c.Project+" · ") + on(riskColor).Render(risk) + "\n")
		if c.Text != "" {
			b.WriteString(on(theme.Ink).Render(wrap(c.Text, w-4)) + "\n")
		}
		b.WriteString(theme.On(theme.Ink, theme.Code).Width(w-4).Render(wrap("$ "+c.Command, w-4)) + "\n")
		var acts []string
		if _, ran := m.ranAt(c.ID); ran {
			acts = append(acts, theme.On(theme.White, theme.Orange).Bold(true).Render(" X · run again in split (typed, not run) "))
		} else {
			acts = append(acts, theme.On(theme.White, theme.Green).Bold(true).Render(" x · open in split (typed, not run) "))
		}
		acts = append(acts, theme.On(theme.Ink, theme.Bar).Render(" y · copy "))
		if pane, ok := m.a.Split[c.ID]; ok {
			if _, ran := m.outputs[c.ID]; ran {
				if m.attach(c.ID) {
					acts = append(acts, on(theme.Green).Render(" ✓ output attached (o drops it)"))
				} else {
					acts = append(acts, on(theme.Muted).Render(" output not sent (o attaches it)"))
				}
			} else {
				acts = append(acts, on(theme.Muted).Render(" typed in "+pane+", not run yet"))
			}
		}
		b.WriteString(joinWrap(acts, w-4, on(theme.Ink).Render(" ")))
	}
	if m.editing && focused {
		b.WriteString("\n" + theme.On(theme.Ink, theme.Code).Width(w-4).Render(wrap(string(m.buf)+"▏", w-4)))
	} else if n := m.a.Note[c.ID]; n != "" {
		b.WriteString("\n" + on(theme.Purple).Render(wrap("✎ "+n, w-4)))
	}
	return theme.Box(border, w).Render(b.String())
}

func (m *model) footer() string {
	bar := theme.On(theme.Ink, theme.Bar)
	var left string
	switch {
	case m.status != "":
		left = bar.Foreground(theme.Orange).Render(m.status)
	case m.editing:
		left = bar.Foreground(theme.Muted).Render("writing · enter keep · esc cancel · ctrl+u clear")
	default:
		preview := m.preview()
		if preview == "" {
			preview = "nothing yet"
		}
		left = bar.Foreground(theme.Muted).Render("will send: ") + bar.Render(preview)
	}
	keys := "tab next · a-h pick · w write · x split · y copy · ⏎ send"
	if c, ok := m.focused(); ok && c.Kind == reply.Run {
		if _, ran := m.ranAt(c.ID); ran {
			keys = "tab next · w write · x already run · X run again · y copy · ⏎ send"
		}
	}
	if m.a.Sent {
		keys = "already sent once · ⏎ sends again"
	}
	right := bar.Foreground(theme.Muted).Render(keys)
	pad := m.w - lipgloss.Width(left) - lipgloss.Width(right) - 2
	if pad < 1 {
		left = firstLine(left, m.w-lipgloss.Width(right)-6)
		pad = 1
	}
	return bar.Width(m.w).Padding(0, 1).Render(left + bar.Render(strings.Repeat(" ", pad)) + right)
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

func (m *model) readView() string {
	text := wrap(m.d.Body, m.w-4)
	lines := strings.Split(text, "\n")
	h := m.h - 2
	if m.scroll > len(lines)-h {
		m.scroll = max(0, len(lines)-h)
	}
	end := min(len(lines), m.scroll+h)
	bar := theme.On(theme.Ink, theme.Bar)
	head := bar.Width(m.w).Padding(0, 1).Render(theme.On(theme.Blue, theme.Bar).Bold(true).Render("full reply") + bar.Foreground(theme.Muted).Render("  j/k scroll · r or esc back to cards"))
	body := theme.On(theme.Ink, theme.Paper).Padding(0, 2).Render(strings.Join(lines[m.scroll:end], "\n"))
	return theme.Fill(lipgloss.JoinVertical(lipgloss.Left, head, body), m.w, m.h)
}

// ---- text helpers ----

func wrap(s string, w int) string {
	if w < 10 {
		w = 10
	}
	return lipgloss.NewStyle().Width(w).Render(s)
}

func firstLine(s string, w int) string {
	s = strings.SplitN(s, "\n", 2)[0]
	r := []rune(s)
	if w > 1 && len(r) > w {
		return string(r[:w-1]) + "…"
	}
	return s
}

func lastLines(s string, n, w int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	for i, l := range lines {
		lines[i] = firstLine(l, w)
	}
	return strings.Join(lines, "\n")
}

// joinWrap lays out chips left to right, wrapping when the row is full.
func joinWrap(chips []string, w int, gap string) string {
	var rows []string
	row, rowW := "", 0
	for _, c := range chips {
		cw := lipgloss.Width(c)
		if rowW > 0 && rowW+1+cw > w {
			rows = append(rows, row)
			row, rowW = "", 0
		}
		if rowW > 0 {
			row += gap
			rowW++
		}
		row += c
		rowW += cw
	}
	if row != "" {
		rows = append(rows, row)
	}
	return strings.Join(rows, "\n")
}

// clip keeps h lines of s, scrolled so line `want` is visible.
func clip(s string, h, want int) string {
	lines := strings.Split(s, "\n")
	if len(lines) <= h || h <= 0 {
		return s
	}
	start := 0
	if want > h/3 {
		start = want - h/3
	}
	if start > len(lines)-h {
		start = len(lines) - h
	}
	return strings.Join(lines[start:start+h], "\n")
}
