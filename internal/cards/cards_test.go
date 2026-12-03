package cards

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/simlf/captain-cards/internal/open"
	"github.com/simlf/captain-cards/internal/reply"
	"github.com/simlf/captain-cards/internal/state"
)

func TestExtract(t *testing.T) {
	raw := "~ % systemctl status | grep db1\n192.0.2.10  db1  linux  active\n~ % \n\n"
	out, ran := Extract("systemctl status | grep db1", raw)
	if !ran || out != "192.0.2.10  db1  linux  active" {
		t.Fatalf("got %q %v", out, ran)
	}
	if _, ran := Extract("systemctl status", "~ % systemctl status\n"); ran {
		t.Fatal("typed but not run must not count as output")
	}
}

func TestViewAndMessage(t *testing.T) {
	text := "Body.\n\n```captain-cards\ntldr: ACL ready, needs one check\n" +
		"decide: api-worker | Apply now or Sunday? | now ; Sunday | prod window\n" +
		"run: api-worker | read | service up? | systemctl status | grep db1\n" +
		"fyi: web-cache | PR #41 merged\n```"
	for _, w := range []int{140, 80} {
		m := &model{d: reply.Parse(text), file: &state.File{}, outputs: map[string]string{"C1": "192.0.2.10 db1"}, w: w, h: 40}
		m.a = m.file.For("x")
		for i, c := range m.d.Cards {
			if c.Kind != reply.FYI {
				m.act = append(m.act, i)
			}
		}
		m.a.Choice["D1"] = 1
		m.a.Split["C1"] = "w1:p9"
		if v := plain(m.View()); !strings.Contains(v, "Apply now or Sunday?") {
			t.Fatalf("width %d decisions view misses the card:\n%s", w, v)
		}
		m.switchTo(screenRun)
		if v := plain(m.View()); !strings.Contains(v, "systemctl status | grep db1") {
			t.Fatalf("width %d run view misses the command:\n%s", w, v)
		}
		msg := m.Message()
		if !strings.Contains(msg, "D1 (api-worker: Apply now or Sunday?) → Sunday") || !strings.Contains(msg, "192.0.2.10 db1") {
			t.Fatalf("message:\n%s", msg)
		}
	}
}

func TestRunAgainNeedsShiftX(t *testing.T) {
	d := reply.Parse("```captain-cards\ntldr: t\nrun: svc | read | up? | uptime\n```")
	tests := []struct {
		name, key string
		ran       bool
		want      string
	}{
		{"not run: x opens split", "x", false, "no captain pane found"},
		{"run: x asks to confirm", "x", true, "already run at "},
		{"run: X opens split", "X", true, "no captain pane found"},
		{"not run: X opens split", "X", false, "no captain pane found"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := &model{d: d, file: &state.File{}, outputs: map[string]string{}, w: 140, h: 40}
			m.a = m.file.For("x")
			m.act = []int{0}
			if tc.ran {
				m.a.Ran["C1"] = 1700000000
			}
			m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(tc.key)})
			if !strings.Contains(m.status, tc.want) {
				t.Fatalf("status %q, want %q", m.status, tc.want)
			}
			if tc.ran && tc.key == "x" && !strings.Contains(m.status, "press X (shift+x) to run again") {
				t.Fatalf("status %q", m.status)
			}
		})
	}
}

func TestDismissDropsCardAndShowsCarriedAge(t *testing.T) {
	t.Setenv("CAPTAIN_CARDS_STATE", t.TempDir())
	first := reply.Parse("```captain-cards\ndecide: envoy | Replica count? | 2 ; 3\n```")
	if err := open.Apply(&first, "r1", time.Now().Add(-3*time.Hour)); err != nil {
		t.Fatal(err)
	}
	d := reply.Parse("```captain-cards\ndecide: web | Deploy now? | yes ; no\n```")
	if err := open.Apply(&d, "r2", time.Now()); err != nil {
		t.Fatal(err)
	}
	m := &model{d: d, file: &state.File{}, outputs: map[string]string{}, w: 140, h: 40}
	m.a = m.file.For("r2")
	m.indexActionable()
	m.start()
	v := plain(m.View())
	if !strings.Contains(v, "Still open") || !strings.Contains(v, "open 3h") || !strings.Contains(v, "Decisions 0/2") {
		t.Fatalf("view:\n%s", v)
	}
	m.focus = 1
	m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("D")})
	if len(m.d.Cards) != 1 || m.d.Cards[0].Text != "Deploy now?" {
		t.Fatalf("%+v", m.d.Cards)
	}
	again := reply.Parse("```captain-cards\ndecide: web | Deploy now? | yes ; no\n```")
	if err := open.Apply(&again, "r2", time.Now()); err != nil || len(again.Cards) != 1 {
		t.Fatalf("%v %+v", err, again.Cards)
	}
}
