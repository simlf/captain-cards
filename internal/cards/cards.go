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

	"github.com/simlf/captain-cards/internal/keys"
	"github.com/simlf/captain-cards/internal/open"
	"github.com/simlf/captain-cards/internal/reply"
	"github.com/simlf/captain-cards/internal/state"
	"github.com/simlf/captain-cards/internal/term"
	"github.com/simlf/captain-cards/internal/waiting"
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

// screen is one of the popup's tabs.
type screen int

const (
	screenDecisions screen = iota
	screenRun
	screenFYI
	screenReply
)

type model struct {
	in      Input
	d       reply.Digest
	file    *state.File
	a       *state.Answers
	act     []int // indexes of actionable cards (decide, run) in d.Cards
	focus   int   // index into act
	fyiSel  int   // selected FYI card, among the FYI cards
	tab     screen
	prev    screen // the screen before this one: where esc in the full reply goes
	last    map[screen]int
	editing bool
	buf     []rune
	help    bool
	outputs map[string]string
	status  string
	w, h    int
	quitMsg string
	keysReq bool     // the captain asked for the shortcut trainer
	picking []string // PR URLs waiting for a number key

	// scrolling and mouse: set by View, used by Update
	lscroll, dscroll, rscroll int
	follow                    bool
	hits                      []span
	wide                      bool
	leftEnd                   int // columns before the detail pane start (wide layout)
	bodyH                     int
}

// Run starts the popup and returns a line to print after it closes.
func Run(in Input) (string, error) {
	m := &model{in: in, d: reply.Parse(in.Reply.Text), file: &state.File{}, outputs: map[string]string{}}
	if err := open.Apply(&m.d, in.Reply.ID(), time.Now()); err != nil {
		return "", err
	}
	if err := state.Load(stateFile, m.file); err != nil {
		return "", err
	}
	m.a = m.file.For(in.Reply.ID())
	m.indexActionable()
	m.captureOutputs()
	m.start()
	var err error
	for {
		p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())
		if _, err = p.Run(); err != nil || !m.keysReq {
			break
		}
		// The shortcut trainer is its own screen: run it in this same popup,
		// then come back to the cards.
		m.keysReq = false
		_ = state.Save(stateFile, m.file)
		if err = keys.TrainFromCards(); err != nil {
			break
		}
	}
	_ = state.Save(stateFile, m.file)
	m.syncWaiting()
	return m.quitMsg, err
}

func (m *model) indexActionable() {
	m.act = m.act[:0]
	for i, c := range m.d.Cards {
		if c.Kind != reply.FYI {
			m.act = append(m.act, i)
		}
	}
}

// dismiss drops a card from the list for good: it will not come back carried.
func (m *model) dismiss(c reply.Card) {
	if err := open.Mark(open.Key(c), open.Dismissed); err != nil {
		m.status = "could not dismiss: " + err.Error()
		return
	}
	kept := m.d.Cards[:0:0]
	for _, o := range m.d.Cards {
		if o.ID != c.ID {
			kept = append(kept, o)
		}
	}
	m.d.Cards = kept
	m.indexActionable()
	m.focus = max(0, min(m.focus, len(m.act)-1))
	m.switchTo(m.tab)
	m.status = "dismissed " + c.ID
}

// dismissStale drops every carried card older than the stale threshold.
func (m *model) dismissStale() {
	now := time.Now()
	n := 0
	for _, c := range append([]reply.Card(nil), m.d.Cards...) {
		if open.Stale(c, now) {
			m.dismiss(c)
			n++
		}
	}
	m.status = fmt.Sprintf("dismissed %d stale", n)
}

// syncWaiting refreshes the durable "waiting on you" mark in the host UI.
func (m *model) syncWaiting() {
	if !m.in.Found {
		return
	}
	_ = m.in.Host.Waiting(m.in.Captain, waiting.Of(m.d, m.a).Label())
}

// start picks the first screen that has something for the captain.
func (m *model) start() {
	switch {
	case m.d.Count(reply.Decide) > 0:
		m.switchTo(screenDecisions)
	case m.d.Count(reply.Run) > 0:
		m.switchTo(screenRun)
	case m.d.Count(reply.FYI) > 0:
		m.switchTo(screenFYI)
	default:
		m.switchTo(screenReply)
	}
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

// focused is the selected decide or run card, when the screen shows one.
func (m *model) focused() (reply.Card, bool) {
	if len(m.act) == 0 || m.tab == screenFYI || m.tab == screenReply {
		return reply.Card{}, false
	}
	return m.d.Cards[m.act[m.focus]], true
}

// selected is the card under the cursor on the current screen, FYI included.
func (m *model) selected() reply.Card {
	if m.tab == screenFYI {
		if on := m.onScreen(screenFYI); m.fyiSel < len(on) {
			return m.d.Cards[on[m.fyiSel]]
		}
	}
	c, _ := m.focused()
	return c
}

// openPR opens the card's PR in the browser; with several it asks for a number.
func (m *model) openPR(c reply.Card) {
	switch urls := c.PRURLs(); len(urls) {
	case 0:
		m.status = "no pull request link on this card"
	case 1:
		m.browse(urls[0])
	default:
		m.picking = urls
		m.status = "open which PR? " + pickList(urls) + " · esc cancels"
	}
}

func (m *model) pickURL(k string) {
	urls := m.picking
	m.picking, m.status = nil, ""
	if n := int(k[0]-'1') + 1; len(k) == 1 && n >= 1 && n <= len(urls) {
		m.browse(urls[n-1])
	}
}

func (m *model) browse(u string) {
	bin := "open"
	if _, err := exec.LookPath(bin); err != nil {
		bin = "xdg-open"
	}
	if err := exec.Command(bin, u).Start(); err != nil {
		m.status = "cannot open " + u + ": " + err.Error()
		return
	}
	m.status = "opened " + prLabel(u)
}

// prLabel is "owner/repo#n" for a pull request URL.
func prLabel(u string) string {
	p := strings.Split(strings.TrimPrefix(u, "https://github.com/"), "/")
	return p[0] + "/" + p[1] + "#" + p[3]
}

func pickList(urls []string) string {
	var parts []string
	for i, u := range urls {
		parts = append(parts, fmt.Sprintf("%d %s", i+1, prLabel(u)))
	}
	return strings.Join(parts, " · ")
}

// kindOf is the card kind a screen lists.
func kindOf(s screen) reply.Kind {
	switch s {
	case screenRun:
		return reply.Run
	case screenFYI:
		return reply.FYI
	}
	return reply.Decide
}

// screenOf is the screen a card lives on.
func screenOf(k reply.Kind) screen {
	switch k {
	case reply.Run:
		return screenRun
	case reply.FYI:
		return screenFYI
	}
	return screenDecisions
}

// onScreen lists the card indexes (into d.Cards) of a card screen.
func (m *model) onScreen(s screen) []int {
	var out []int
	for i, c := range m.d.Cards {
		if c.Kind == kindOf(s) {
			out = append(out, i)
		}
	}
	return out
}

// switchTo changes screen. Decisions and run keep their own cursor.
func (m *model) switchTo(s screen) {
	if s != m.tab {
		m.prev = m.tab
	}
	m.tab = s
	m.follow, m.dscroll, m.lscroll, m.rscroll = true, 0, 0, 0
	m.editing = false
	if s == screenDecisions || s == screenRun {
		if m.last == nil {
			m.last = map[screen]int{}
		}
		if c, ok := m.curCard(); ok && screenOf(c.Kind) == s {
			return
		}
		for ai, i := range m.act {
			if screenOf(m.d.Cards[i].Kind) == s {
				if want, ok := m.last[s]; ok && want < len(m.act) && screenOf(m.d.Cards[m.act[want]].Kind) == s {
					ai = want
				}
				m.focus = ai
				return
			}
		}
	}
}

// curCard is the card the cursor is on, whatever the screen.
func (m *model) curCard() (reply.Card, bool) {
	if len(m.act) == 0 || m.focus >= len(m.act) {
		return reply.Card{}, false
	}
	return m.d.Cards[m.act[m.focus]], true
}

// move steps the cursor: through all decide and run cards in order (crossing
// from decisions to run), through the FYI cards, or scrolls the full reply.
func (m *model) move(d int) {
	switch m.tab {
	case screenFYI:
		if n := len(m.onScreen(screenFYI)); n > 0 {
			m.fyiSel = (m.fyiSel + d + n) % n
		}
	case screenReply:
		m.rscroll = max(0, m.rscroll+d)
		return
	default:
		if n := len(m.act); n > 0 {
			m.focus = (m.focus + d + n) % n
			m.tab = screenOf(m.d.Cards[m.act[m.focus]].Kind)
			if m.last == nil {
				m.last = map[screen]int{}
			}
			m.last[m.tab] = m.focus
		}
	}
	m.follow, m.dscroll = true, 0
}

// edge jumps to the first or last card of the screen.
func (m *model) edge(last bool) {
	switch m.tab {
	case screenReply:
		if last {
			m.rscroll = 1 << 20
		} else {
			m.rscroll = 0
		}
		return
	case screenFYI:
		m.fyiSel = 0
		if last {
			m.fyiSel = max(0, len(m.onScreen(screenFYI))-1)
		}
	default:
		var mine []int
		for ai, i := range m.act {
			if screenOf(m.d.Cards[i].Kind) == m.tab {
				mine = append(mine, ai)
			}
		}
		if len(mine) == 0 {
			return
		}
		m.focus = mine[0]
		if last {
			m.focus = mine[len(mine)-1]
		}
		m.last[m.tab] = m.focus
	}
	m.follow, m.dscroll = true, 0
}

// scrollBy scrolls the detail pane, or the single column.
func (m *model) scrollBy(n int) {
	m.follow = false
	switch {
	case m.tab == screenReply:
		m.rscroll = max(0, m.rscroll+n)
	case m.wide && (m.tab == screenDecisions || m.tab == screenRun):
		m.dscroll = max(0, m.dscroll+n)
	default:
		m.lscroll = max(0, m.lscroll+n)
	}
}

func (m *model) Init() tea.Cmd { return nil }

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.follow = true
	case tea.KeyMsg:
		if m.help {
			if msg.String() == "ctrl+c" {
				return m, tea.Quit
			}
			m.help = false
			return m, nil
		}
		if m.editing {
			return m, m.editKey(msg)
		}
		if m.picking != nil {
			m.pickURL(msg.String())
			return m, nil
		}
		return m, m.key(msg)
	case tea.MouseMsg:
		return m, m.mouse(msg)
	}
	return m, nil
}

// mouse handles a click on a visible region and the wheel.
func (m *model) mouse(msg tea.MouseMsg) tea.Cmd {
	switch {
	case msg.Button == tea.MouseButtonWheelUp && msg.Action == tea.MouseActionPress:
		m.wheel(msg.X, -3)
	case msg.Button == tea.MouseButtonWheelDown && msg.Action == tea.MouseActionPress:
		m.wheel(msg.X, 3)
	case msg.Button == tea.MouseButtonLeft && msg.Action == tea.MouseActionPress:
		if m.help {
			m.help = false
			return nil
		}
		if m.editing {
			return nil // finish or cancel the answer first
		}
		if a, ok := m.hitAt(msg.X, msg.Y); ok {
			m.status = ""
			return m.do(a)
		}
	}
	return nil
}

// wheel scrolls the pane under the pointer.
func (m *model) wheel(x, n int) {
	if m.help {
		return
	}
	m.follow = false
	switch {
	case m.tab == screenReply:
		m.rscroll = max(0, m.rscroll+n)
	case m.wide && x >= m.leftEnd && m.tab != screenFYI:
		m.dscroll = max(0, m.dscroll+n)
	default:
		m.lscroll = max(0, m.lscroll+n)
	}
}

// hitAt finds the clickable region under a screen cell. Later regions win.
func (m *model) hitAt(x, y int) (action, bool) {
	for i := len(m.hits) - 1; i >= 0; i-- {
		s := m.hits[i]
		if s.y == y && x >= s.x0 && x < s.x1 {
			return s.act, true
		}
	}
	return action{}, false
}

// do runs what a click asks for, through the same methods the keys use.
func (m *model) do(a action) tea.Cmd {
	switch a.kind {
	case actTab:
		m.switchTo(screen(a.n))
	case actSend:
		return m.send()
	case actClose:
		if m.tab == screenReply {
			m.switchTo(m.prev)
			return nil
		}
		return tea.Quit
	case actHelp:
		m.help = true
	case actKeys:
		m.keysReq = true
		return tea.Quit
	case actSelect, actPick, actWrite, actRun, actCopy, actAttach, actOpenPR:
		if !m.selectCard(a.id) {
			return nil
		}
		c, _ := m.focused()
		switch a.kind {
		case actPick:
			m.pick(c, a.n)
		case actWrite:
			m.beginWrite(c)
		case actRun:
			return m.runCard(c, a.n == 1)
		case actCopy:
			m.copyCmd(c)
		case actAttach:
			m.toggleAttach(c)
		case actOpenPR:
			m.openPR(c)
		}
	}
	return nil
}

// selectCard puts the cursor on a card by id.
func (m *model) selectCard(id string) bool {
	if c, ok := m.card(id); ok && c.Kind == reply.FYI {
		for n, i := range m.onScreen(screenFYI) {
			if m.d.Cards[i].ID == id {
				m.fyiSel = n
			}
		}
		m.dscroll = 0
		return true
	}
	for ai, i := range m.act {
		if m.d.Cards[i].ID == id {
			if m.focus != ai || m.tab != screenOf(m.d.Cards[i].Kind) {
				m.dscroll = 0
			}
			m.focus = ai
			m.tab = screenOf(m.d.Cards[i].Kind)
			if m.last == nil {
				m.last = map[screen]int{}
			}
			m.last[m.tab] = ai
			return true
		}
	}
	return false
}

func (m *model) key(msg tea.KeyMsg) tea.Cmd {
	m.status = ""
	c, has := m.focused()
	k := msg.String()
	switch k {
	case "ctrl+c":
		return tea.Quit
	case "q", "esc":
		if m.tab == screenReply {
			m.switchTo(m.prev)
			return nil
		}
		return tea.Quit
	case "?":
		m.help = true
	case "tab", "j", "down":
		m.move(1)
	case "shift+tab", "k", "up":
		m.move(-1)
	case "home", "g":
		m.edge(false)
	case "end", "G":
		m.edge(true)
	case "pgdown", "ctrl+d":
		m.scrollBy(max(3, m.bodyH-2))
	case "pgup", "ctrl+u":
		m.scrollBy(-max(3, m.bodyH-2))
	case "1":
		m.switchTo(screenDecisions)
	case "2":
		m.switchTo(screenRun)
	case "3":
		m.switchTo(screenFYI)
	case "4":
		m.switchTo(screenReply)
	case "right", "]":
		m.switchTo(screen((int(m.tab) + 1) % 4))
	case "left", "[":
		m.switchTo(screen((int(m.tab) + 3) % 4))
	case "f":
		if m.tab == screenFYI {
			m.switchTo(m.prev)
		} else {
			m.switchTo(screenFYI)
		}
	case "r":
		if m.tab == screenReply {
			m.switchTo(m.prev)
		} else {
			m.switchTo(screenReply)
		}
	case "t":
		m.keysReq = true
		return tea.Quit
	case "w":
		if has {
			m.beginWrite(c)
		}
	case "x", "X":
		if has && c.Kind == reply.Run {
			return m.runCard(c, k == "X")
		}
	case "y":
		if has && c.Kind == reply.Run {
			m.copyCmd(c)
		}
	case "D":
		if has {
			m.dismiss(c)
		}
	case "S":
		m.dismissStale()
	case "o":
		if has && c.Kind == reply.Run {
			m.toggleAttach(c)
		}
	case "p":
		m.openPR(m.selected())
	case "enter":
		return m.send()
	default:
		if has && c.Kind == reply.Decide && len(k) == 1 && k[0] >= 'a' && k[0] <= 'h' {
			m.pick(c, int(k[0]-'a'))
		}
	}
	return nil
}

// pick selects option i of a decide card; picking the same one again undoes it.
func (m *model) pick(c reply.Card, i int) {
	if c.Kind != reply.Decide || i < 0 || i >= len(c.Options) {
		return
	}
	if cur, ok := m.a.Choice[c.ID]; ok && cur == i {
		delete(m.a.Choice, c.ID)
	} else {
		m.a.Choice[c.ID] = i
	}
	_ = state.Save(stateFile, m.file)
}

func (m *model) beginWrite(c reply.Card) {
	m.editing = true
	m.buf = []rune(m.a.Note[c.ID])
}

func (m *model) copyCmd(c reply.Card) {
	if err := copyText(c.Command); err != nil {
		m.status = "copy failed: " + err.Error()
	} else {
		m.status = "copied: " + c.Command
	}
}

func (m *model) toggleAttach(c reply.Card) {
	m.a.Attach[c.ID] = !m.attach(c.ID)
}

// runCard opens the command in a split (typed, never run). Running it again
// asks for shift+x (or the "run again" button) so one stray key cannot retype it.
func (m *model) runCard(c reply.Card, again bool) tea.Cmd {
	if at, ran := m.ranAt(c.ID); ran && !again {
		m.status = fmt.Sprintf("already run at %s: press X (shift+x) to run again", at)
		return nil
	}
	return m.openSplit(c)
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
				lines = append(lines, fmt.Sprintf("- %s (%s: %s) → %s", c.ID, c.Project, c.Text, strings.Join(parts, " · ")))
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
	for _, i := range m.act {
		if c := m.d.Cards[i]; waiting.Answered(c, m.a) {
			_ = open.Mark(open.Key(c), open.Answered)
		}
	}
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
