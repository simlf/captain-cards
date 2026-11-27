package cards

import (
	"strings"
	"testing"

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
		if v := m.View(); !strings.Contains(v, "Apply now or Sunday?") || !strings.Contains(v, "systemctl status | grep db1") {
			t.Fatalf("width %d view misses cards:\n%s", w, v)
		}
		msg := m.Message()
		if !strings.Contains(msg, "D1 (api-worker: Apply now or Sunday?) → Sunday") || !strings.Contains(msg, "192.0.2.10 db1") {
			t.Fatalf("message:\n%s", msg)
		}
	}
}
