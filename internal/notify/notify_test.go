package notify

import (
	"testing"

	"github.com/simlf/captain-cards/internal/reply"
	"github.com/simlf/captain-cards/internal/state"
)

const text = "```captain-cards\ndecide: web | Caddy or Traefik? | a ; b | why\ndecide: api | Retry? | yes ; no | why\nrun: web | read | check | ls\nfyi: web | merged\n```"

func TestNewCountsOnlyUnseenOpenCards(t *testing.T) {
	d := reply.Parse(text)
	dec, cmd, keys := New(d, nil, Marker{})
	if dec != 2 || cmd != 1 || len(keys) != 3 {
		t.Fatalf("got %d %d %v", dec, cmd, keys)
	}
	if got := Body(dec, cmd); got != "2 decisions, 1 command waiting" {
		t.Fatalf("body %q", got)
	}
	if Body(0, 1) != "1 command waiting" || Body(0, 0) != "" {
		t.Fatal("zero parts must be omitted")
	}

	a := &state.Answers{Choice: map[string]int{"D1": 0}}
	if dec, _, _ := New(d, a, Marker{}); dec != 1 {
		t.Fatalf("answered card counted: %d", dec)
	}
	if dec, cmd, _ := New(d, &state.Answers{Sent: true}, Marker{}); dec+cmd != 0 {
		t.Fatal("sent answers still notify")
	}
}

func TestMarkerMakesNotifyIdempotent(t *testing.T) {
	d := reply.Parse(text)
	var m Marker
	_, _, keys := New(d, nil, m)
	m.Remember(keys)
	if dec, cmd, _ := New(d, nil, m); dec+cmd != 0 {
		t.Fatal("same reply notified twice")
	}
	more := reply.Parse(text + "\n```captain-cards\ndecide: db | Migrate now? | yes ; no | why\n```")
	if dec, cmd, _ := New(more, nil, m); dec != 1 || cmd != 0 {
		t.Fatalf("new card only: %d %d", dec, cmd)
	}
}

func TestWithStale(t *testing.T) {
	if got := WithStale("1 decision waiting", 3); got != "1 decision waiting, 3 stale cards" {
		t.Fatal(got)
	}
	if WithStale("", 3) != "" || WithStale("x", 0) != "x" {
		t.Fatal("stale alone must not make a toast")
	}
}

func TestRememberKeepsNewest(t *testing.T) {
	var m Marker
	for i := 0; i < keep+5; i++ {
		m.Remember([]string{string(rune('a' + i%26))})
	}
	if len(m.Keys) != keep {
		t.Fatalf("len %d", len(m.Keys))
	}
}
