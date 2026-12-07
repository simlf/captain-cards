package cards

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/simlf/captain-cards/internal/reply"
	"github.com/simlf/captain-cards/internal/state"
)

// longReply is a realistic firstmate reply: long questions, long reasons, long
// options, run cards with long commands (one with a 130 character word) and
// several fyi lines.
const longReply = "Crew status after the night.\n\n```captain-cards\n" +
	"tldr: eslint 9 is merged on three repos; the ingress plan needs your pick, two prod checks need your hands, and one PR is waiting for a merge order.\n" +
	"decide: ingress-plan | Which reverse proxy should front every public service on the infra VM: Caddy with a docker-proxy plugin, or Traefik with docker labels and a locked-down dashboard? | Caddy with the docker-proxy plugin and one Caddyfile per service ; Traefik with docker labels and the dashboard behind tailscale only ; Keep nginx and just script the cert renewals | Traefik reads docker labels natively so new services need no edit on the proxy, but the dashboard exposes the whole routing table if misconfigured, while Caddy keeps the config in one reviewable file.\n" +
	"decide: api-worker | The ACL change for the api worker is ready. Apply it during the Sunday maintenance window, or right now while traffic is low? | Apply now ; Sunday 03:00 window | Applying now risks a 30 second reload during the evening peak of the web service, the Sunday window delays the fix for the team that is blocked on the new scope by five days.\n" +
	"decide: pr-deck | Run the Verify-after-merge check automatically after each merge, or only as a button? | Automatically after every merge ; Only as a button\n" +
	"decide: money-mate | Open question: which of the three bank exports should the importer treat as the source of truth when the amounts disagree by more than one cent across two statements of the same month?\n" +
	"run: api-worker | read | Confirm the service is up and the new ACL is loaded before I touch the window, I cannot reach the prod host from the crew sandbox. | ssh api.example.com 'systemctl status api-worker --no-pager | grep -E \"Active|Loaded\" && journalctl -u api-worker -n 20 --no-pager'\n" +
	"run: infra | change | Rotate the deploy key on the Oracle VM; it needs your passphrase. | curl -s https://example.internal/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n" +
	"fyi: web-cache | PR #41 merged: the purge endpoint now requires the new service token and returns 204 instead of 200 when nothing was cached.\n" +
	"fyi: dotfiles | Neovim config moved to lazy.nvim lockfile pinning; the pinned plugin list is documented in the README.\n" +
	"fyi: homelab | The nightly backup finished in 41 minutes, 6 minutes faster than last week.\n" +
	"```"

func plain(s string) string { return ansi.Strip(s) }

// newModel builds a popup model the way Run does, without a terminal.
func newModel(t *testing.T, text string, w, h int) *model {
	t.Helper()
	t.Setenv("CAPTAIN_CARDS_STATE", t.TempDir())
	m := &model{d: reply.Parse(text), file: &state.File{}, outputs: map[string]string{}}
	m.a = m.file.For("x")
	for i, c := range m.d.Cards {
		if c.Kind != reply.FYI {
			m.act = append(m.act, i)
		}
	}
	m.start()
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return m
}

// squash removes whitespace and border characters, so wrapped text can be
// compared with its source.
func squash(s string) string {
	r := strings.NewReplacer(" ", "", "\n", "", "\t", "", "│", "", "╭", "", "╮", "", "╰", "", "╯", "", "─", "")
	return r.Replace(plain(s))
}

func cardWords(c reply.Card) []string {
	out := []string{c.Text, c.Why, c.Command}
	return append(out, c.Options...)
}

var sizes = [][2]int{{44, 16}, {60, 22}, {80, 24}, {95, 30}, {96, 30}, {120, 36}, {150, 40}, {220, 60}}

func TestNoCardTextIsCut(t *testing.T) {
	m := newModel(t, longReply, 100, 30)
	m.outputs["C1"] = "Active: active (running) since Mon 2026-12-01 09:00:00 UTC; 4h ago and a very long journal line that has to wrap because it is longer than the card is wide"
	for _, w := range []int{40, 44, 60, 80, 100, 150, 220} {
		for _, c := range m.d.Cards {
			card := m.cardBlock(c, true, w)
			joined := strings.Join(card.lines, "\n")
			got := squash(joined)
			for _, want := range cardWords(c) {
				if !strings.Contains(got, squash(want)) {
					t.Errorf("width %d card %s lost text %q:\n%s", w, c.ID, want, plain(joined))
				}
			}
			for _, l := range card.lines {
				if lipgloss.Width(l) > w {
					t.Errorf("width %d card %s line is %d wide: %q", w, c.ID, lipgloss.Width(l), plain(l))
				}
			}
			if strings.Contains(plain(joined), "…") {
				t.Errorf("width %d card %s holds an ellipsis:\n%s", w, c.ID, plain(joined))
			}
			row := strings.Join(m.listRow(c, false, w).lines, "\n")
			if !strings.Contains(squash(row), squash(c.Text)) || (c.Command != "" && !strings.Contains(squash(row), squash(c.Command))) {
				t.Errorf("width %d list row %s lost text:\n%s", w, c.ID, plain(row))
			}
			if strings.Contains(plain(row), "…") {
				t.Errorf("width %d list row %s holds an ellipsis:\n%s", w, c.ID, plain(row))
			}
		}
	}
	// the run output wraps in full
	card := strings.Join(m.cardBlock(m.d.Cards[4], true, 60).lines, "\n")
	if !strings.Contains(squash(card), squash(m.outputs["C1"])) {
		t.Errorf("run output lost text:\n%s", plain(card))
	}
}

func TestViewFitsEverySize(t *testing.T) {
	for _, sz := range sizes {
		for _, tab := range []screen{screenDecisions, screenRun, screenFYI, screenReply} {
			m := newModel(t, longReply, sz[0], sz[1])
			m.switchTo(tab)
			lines := strings.Split(m.View(), "\n")
			if len(lines) != sz[1] {
				t.Errorf("%dx%d tab %d: %d lines", sz[0], sz[1], tab, len(lines))
			}
			for i, l := range lines {
				if lipgloss.Width(l) != sz[0] {
					t.Errorf("%dx%d tab %d line %d is %d wide: %q", sz[0], sz[1], tab, i, lipgloss.Width(l), plain(l))
				}
			}
			if v := plain(m.View()); strings.Contains(v, "…") {
				t.Errorf("%dx%d tab %d holds an ellipsis:\n%s", sz[0], sz[1], tab, v)
			}
		}
	}
}

func TestLayoutAdapts(t *testing.T) {
	small := newModel(t, longReply, 90, 30)
	small.View()
	if small.wide {
		t.Fatal("90 columns must use the single column")
	}
	big := newModel(t, longReply, 150, 40)
	v := plain(big.View())
	if !big.wide {
		t.Fatal("150 columns must split list and detail")
	}
	// the list holds every decision in full next to the selected card
	for _, c := range big.d.Cards[:4] {
		if !strings.Contains(squash(v), squash(strings.Fields(c.Text)[0]+c.Project)) && !strings.Contains(v, c.ID) {
			t.Errorf("list misses %s:\n%s", c.ID, v)
		}
	}
	if !strings.Contains(v, "TL;DR") || !strings.Contains(v, "1 Decisions") || !strings.Contains(v, "esc close") {
		t.Errorf("screen does not say where you are and which keys work:\n%s", v)
	}
}

func TestEveryScreenListsItsKeys(t *testing.T) {
	for _, tab := range []screen{screenDecisions, screenRun, screenFYI, screenReply} {
		m := newModel(t, longReply, 120, 36)
		m.switchTo(tab)
		v := plain(m.View())
		if !strings.Contains(v, "1-4") && tab != screenReply {
			t.Errorf("tab %d footer misses the screen keys:\n%s", tab, v)
		}
		if !strings.Contains(v, "? help") {
			t.Errorf("tab %d misses the help button", tab)
		}
	}
}

// find returns the screen cell of the first occurrence of text.
func find(view, text string) (x, y int, ok bool) {
	for row, l := range strings.Split(plain(view), "\n") {
		if i := strings.Index(l, text); i >= 0 {
			return lipgloss.Width(l[:i]), row, true
		}
	}
	return 0, 0, false
}

func click(m *model, x, y int) {
	m.Update(tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
}

func TestClickOptionAnswers(t *testing.T) {
	for _, sz := range [][2]int{{150, 40}, {90, 30}} {
		m := newModel(t, longReply, sz[0], sz[1])
		x, y, ok := find(m.View(), "Traefik with docker labels and the dashboard")
		if !ok {
			t.Fatalf("%v: option b not on screen", sz)
		}
		click(m, x+2, y)
		if got, ok := m.a.Choice["D1"]; !ok || got != 1 {
			t.Fatalf("%v: click on option b gave choice %v %v", sz, got, ok)
		}
		if v := plain(m.View()); !strings.Contains(v, "✓ answered") || !strings.Contains(v, "1 of 6 answered") {
			t.Fatalf("%v: answered state not shown:\n%s", sz, v)
		}
		// clicking the chosen option again undoes it, like pressing its key
		x, y, _ = find(m.View(), "Traefik with docker labels and the dashboard")
		click(m, x+2, y)
		if _, ok := m.a.Choice["D1"]; ok {
			t.Fatalf("%v: second click did not undo", sz)
		}
	}
}

func TestClickSelectsCardAndTab(t *testing.T) {
	m := newModel(t, longReply, 150, 40)
	// a click on the second list row selects D2 and shows it in full
	x, y, ok := find(m.View(), "D2  api-worker")
	if !ok {
		t.Fatal("D2 row not in the list")
	}
	click(m, x, y)
	if c, _ := m.focused(); c.ID != "D2" {
		t.Fatalf("focused %s after clicking the D2 row", c.ID)
	}
	if v := plain(m.View()); !strings.Contains(v, "Sunday 03:00 window") {
		t.Fatalf("detail does not show D2:\n%s", v)
	}
	// the tab bar switches screens
	x, y, _ = find(m.View(), "2 Run")
	click(m, x+1, y)
	if m.tab != screenRun {
		t.Fatalf("tab %d after clicking Run", m.tab)
	}
	if c, _ := m.focused(); c.Kind != reply.Run {
		t.Fatalf("focused %v on the run screen", c)
	}
	x, y, _ = find(m.View(), "3 FYI")
	click(m, x+1, y)
	if m.tab != screenFYI {
		t.Fatal("click on FYI did not switch")
	}
	x, y, _ = find(m.View(), "4 Full reply")
	click(m, x+1, y)
	if m.tab != screenReply {
		t.Fatal("click on Full reply did not switch")
	}
}

func TestClickButtons(t *testing.T) {
	m := newModel(t, longReply, 150, 40)
	// help opens and any click closes it
	x, y, _ := find(m.View(), "? help")
	click(m, x+1, y)
	if !m.help || !strings.Contains(plain(m.View()), "Keys and mouse") {
		t.Fatal("help did not open")
	}
	click(m, 5, 5)
	if m.help {
		t.Fatal("click did not close help")
	}
	// send with nothing answered explains instead of sending
	x, y, _ = find(m.View(), "⏎ send")
	click(m, x+1, y)
	if !strings.Contains(m.status, "nothing answered yet") {
		t.Fatalf("status %q", m.status)
	}
	// close quits
	x, y, _ = find(m.View(), "esc close")
	if cmd := m.mouse(tea.MouseMsg{X: x + 1, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress}); cmd == nil {
		t.Fatal("close button did not quit")
	} else if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("close button did not return the quit message")
	}
	// the run buttons act on the clicked card even when it is not the selected one
	m.switchTo(screenRun)
	x, y, _ = find(m.View(), "x · open in split")
	click(m, x+1, y)
	if !strings.Contains(m.status, "no captain pane found") {
		t.Fatalf("run button status %q", m.status)
	}
	x, y, _ = find(m.View(), "w · note")
	click(m, x+1, y)
	if !m.editing {
		t.Fatal("note button did not start writing")
	}
}

func TestWheelScrollsThePaneUnderThePointer(t *testing.T) {
	m := newModel(t, longReply, 150, 14)
	m.switchTo(screenDecisions)
	m.View()
	first := plain(m.View())
	// wheel over the detail pane scrolls the detail, not the list
	m.Update(tea.MouseMsg{X: 100, Y: 6, Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
	scrolled := plain(m.View())
	if m.dscroll == 0 || m.lscroll != 0 || scrolled == first {
		t.Fatalf("detail scroll %d, list scroll %d", m.dscroll, m.lscroll)
	}
	// wheel over the list scrolls the list
	m.Update(tea.MouseMsg{X: 5, Y: 6, Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
	m.View()
	if m.lscroll == 0 {
		t.Fatal("list did not scroll")
	}
	// moving the cursor scrolls back to the selected card
	m.key(tea.KeyMsg{Type: tea.KeyTab})
	m.View()
	if m.dscroll != 0 {
		t.Fatalf("detail scroll %d after moving to another card", m.dscroll)
	}
}

func TestEverythingReachableByScrolling(t *testing.T) {
	// even the smallest popup shows every word once scrolled through
	m := newModel(t, longReply, 60, 14)
	seen := map[string]bool{}
	for i := 0; i < 80; i++ {
		for _, w := range strings.Fields(plain(m.View())) {
			seen[w] = true
		}
		m.scrollBy(3)
	}
	for _, c := range m.d.Cards[:4] {
		for _, w := range strings.Fields(c.Text) {
			if !seen[w] {
				t.Fatalf("word %q of %s never shown", w, c.ID)
			}
		}
	}
}

func TestKeyboardNavigationAcrossScreens(t *testing.T) {
	m := newModel(t, longReply, 120, 36)
	press := func(k string) { m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}) }
	if c, _ := m.focused(); c.ID != "D1" {
		t.Fatalf("starts on %s", c.ID)
	}
	for _, want := range []string{"D2", "D3", "D4", "C1", "C2", "D1"} {
		m.key(tea.KeyMsg{Type: tea.KeyTab})
		if c, _ := m.focused(); c.ID != want {
			t.Fatalf("tab went to %s, want %s", c.ID, want)
		}
	}
	m.key(tea.KeyMsg{Type: tea.KeyShiftTab})
	if c, _ := m.focused(); c.ID != "C2" || m.tab != screenRun {
		t.Fatalf("shift+tab: %s on tab %d", c.ID, m.tab)
	}
	press("3")
	if m.tab != screenFYI {
		t.Fatal("3 did not open FYI")
	}
	press("j")
	if m.fyiSel != 1 {
		t.Fatalf("j on FYI moved to %d", m.fyiSel)
	}
	press("4")
	press("q")
	if m.tab != screenFYI {
		t.Fatalf("q in the full reply went to %d, want back to FYI", m.tab)
	}
	press("1")
	press("b")
	if got := m.a.Choice["D1"]; got != 1 {
		t.Fatalf("b picked %d", got)
	}
	press("t")
	if !m.keysReq {
		t.Fatal("t did not request the shortcut trainer")
	}
}

func TestAnsweredCardsAreMarked(t *testing.T) {
	m := newModel(t, longReply, 150, 40)
	m.a.Choice["D2"] = 0
	m.a.Note["D4"] = "the most recent export"
	v := plain(m.View())
	if !strings.Contains(v, "✓ D2") || !strings.Contains(v, "→ a · Apply now") || !strings.Contains(v, "✓ D4") || !strings.Contains(v, "○ D1") {
		t.Fatalf("answered state missing from the list:\n%s", v)
	}
	if !strings.Contains(v, "2 of 6 answered") || !strings.Contains(v, "1 Decisions 2/4") {
		t.Fatalf("counters missing:\n%s", v)
	}
}

func TestPRKey(t *testing.T) {
	m := newModel(t, "x\n\n```captain-cards\nfyi: web | merged https://github.com/a/b/pull/1 and https://github.com/a/b/pull/2\ndecide: d | pick? | a ; b\n```", 100, 30)
	m.switchTo(screenFYI)
	m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("p")})
	if len(m.picking) != 2 || !strings.Contains(m.status, "2 a/b#2") {
		t.Fatalf("picking=%v status=%q", m.picking, m.status)
	}
	m.pickURL("x")
	if m.picking != nil {
		t.Fatal("pick list not cleared")
	}
	m.switchTo(screenDecisions)
	m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("p")})
	if m.status != "no pull request link on this card" {
		t.Fatalf("status=%q", m.status)
	}
}
