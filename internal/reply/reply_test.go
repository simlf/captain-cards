package reply

import (
	"strings"
	"testing"
)

const sample = "Two things moved.\n\nLong explanation here.\n\n```captain-cards\n" +
	"tldr: eslint done, ingress needs a pick\n" +
	"decide: ingress-plan | Caddy or Traefik? | Caddy ; Traefik | Traefik has docker labels\n" +
	"run: api-worker | read | check the service is up | systemctl status | grep db1\n" +
	"run: api-worker | change | restart the service | systemctl restart api\n" +
	"fyi: web-cache | PR #41 merged\n" +
	"```\n"

func TestParseStructured(t *testing.T) {
	d := Parse(sample)
	if !d.Structured || d.TLDR != "eslint done, ingress needs a pick" {
		t.Fatalf("tldr/structured: %+v", d)
	}
	if d.Count(Decide) != 1 || d.Count(Run) != 2 || d.Count(FYI) != 1 {
		t.Fatalf("counts: %+v", d.Cards)
	}
	dc := d.Cards[0]
	if dc.ID != "D1" || len(dc.Options) != 2 || dc.Options[1] != "Traefik" || dc.Why == "" {
		t.Fatalf("decide card: %+v", dc)
	}
	c1 := d.Cards[1]
	if c1.Command != "systemctl status | grep db1" || c1.Changes {
		t.Fatalf("run card keeps pipes and is read-only: %+v", c1)
	}
	if !d.Cards[2].Changes {
		t.Fatalf("change card: %+v", d.Cards[2])
	}
	if strings.Contains(d.Body, "captain-cards") {
		t.Fatalf("body still holds the block: %q", d.Body)
	}
}

func TestParseFallback(t *testing.T) {
	d := Parse("First para.\n\nSecond para.\n\nThird.")
	if d.Structured || d.TLDR != "First para." || d.Count(FYI) != 2 {
		t.Fatalf("fallback: %+v", d)
	}
}

func TestLatestKeepsOnlyLastTurn(t *testing.T) {
	log := strings.Join([]string{
		`{"type":"user","message":{"content":"old question"}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"old answer"}]}}`,
		`{"type":"user","message":{"content":"new question"}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"Checking."},{"type":"tool_use","id":"x"}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"x","content":"ok"}]}}`,
		`{"type":"assistant","timestamp":"2026-11-27T10:12:00Z","message":{"content":[{"type":"text","text":"Final\nanswer"}]}}`,
	}, "\n")
	r, err := Latest(strings.NewReader(log), false)
	if err != nil {
		t.Fatal(err)
	}
	if r.Text != "Final\nanswer" {
		t.Fatalf("want only the final answer (short mid-turn note hidden), got %q", r.Text)
	}
	if r.At.IsZero() {
		t.Fatal("timestamp missing")
	}
}

func wakeLog(tail ...string) string {
	return strings.Join(append([]string{
		`{"type":"user","message":{"content":"question"}}`,
		`{"type":"assistant","timestamp":"2026-11-27T10:12:00Z","message":{"content":[{"type":"text","text":"Done.\n` + "```captain-cards\\ntldr: ok\\n```" + `"}]}}`,
	}, tail...), "\n")
}

func TestLatestIgnoresWake(t *testing.T) {
	for _, w := range []string{
		"<task-notification> <summary>Stop hook feedback</summary>",
		"FIRSTMATE SUPERVISION WAKE: signal",
		"[SYSTEM NOTIFICATION - NOT USER INPUT] x",
	} {
		log := wakeLog(`{"type":"user","message":{"content":[{"type":"text","text":"` + w + `"}]}}`)
		r, err := Latest(strings.NewReader(log), false)
		if err != nil || !strings.Contains(r.Text, "captain-cards") {
			t.Fatalf("wake %q lost the reply: %q %v", w, r.Text, err)
		}
	}
}

func TestLatestKeepsLastBlockReply(t *testing.T) {
	log := wakeLog(
		`{"type":"user","message":{"content":"thanks"}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"Short status."}]}}`,
	)
	r, err := Latest(strings.NewReader(log), false)
	if err != nil || !strings.Contains(r.Text, "captain-cards") {
		t.Fatalf("block reply lost: %q %v", r.Text, err)
	}
}

func TestLatestOnlyWakesIsEmpty(t *testing.T) {
	log := `{"type":"user","message":{"content":"<task-notification> x"}}`
	r, err := Latest(strings.NewReader(log), false)
	if err != nil || r.Text != "" {
		t.Fatalf("want empty, got %q %v", r.Text, err)
	}
}

func TestParseDoneLine(t *testing.T) {
	d := Parse("```captain-cards\ndone: envoy | Replica count? | extra\ndecide: a | Q?\n```")
	if len(d.Done) != 1 || d.Done[0].Project != "envoy" || d.Done[0].Text != "Replica count? | extra" || len(d.Cards) != 1 {
		t.Fatalf("%+v", d)
	}
}

func TestPRURLs(t *testing.T) {
	c := Card{
		Text:    "see https://github.com/acme/api/pull/12, and https://github.com/acme/api/pull/12.",
		Why:     "also https://github.com/acme/web.app/pull/7/files",
		Options: []string{"https://github.com/acme/issues/3 is no PR", "merge https://github.com/a-b/c_d/pull/99"},
	}
	want := []string{"https://github.com/acme/api/pull/12", "https://github.com/acme/web.app/pull/7", "https://github.com/a-b/c_d/pull/99"}
	got := c.PRURLs()
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("got %v, want %v", got, want)
	}
	if len((Card{Text: "no link"}).PRURLs()) != 0 {
		t.Fatal("expected none")
	}
}
