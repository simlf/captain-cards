package waiting

import (
	"testing"

	"github.com/simlf/captain-cards/internal/reply"
	"github.com/simlf/captain-cards/internal/state"
)

const text = "```captain-cards\ntldr: t\ndecide: a | First question? | x ; y\ndecide: b | Second question?\nrun: a | read | why | uptime\nfyi: a | news\n```"

func TestOfCountsOpenCards(t *testing.T) {
	d := reply.Parse(text)
	f := &state.File{}
	a := f.For("r")
	c := Of(d, a)
	if c.Decisions != 2 || c.Commands != 1 || c.First != "First question?" || c.Label() != "2 decisions · 1 command" {
		t.Fatalf("%+v %q", c, c.Label())
	}
	a.Choice["D1"] = 0
	a.Note["D2"] = "free answer"
	a.Ran["C1"] = 1
	if c := Of(d, a); c.Any() || c.Label() != "" {
		t.Fatalf("all answered but %+v", c)
	}
}

func TestSentClearsEverything(t *testing.T) {
	d := reply.Parse(text)
	a := (&state.File{}).For("r")
	a.Sent = true
	if Of(d, a).Any() {
		t.Fatal("a sent reply still waits")
	}
}

func TestFirstIsTheFirstOpenDecisionElseTheCommand(t *testing.T) {
	d := reply.Parse(text)
	a := (&state.File{}).For("r")
	a.Choice["D1"] = 1
	if c := Of(d, a); c.First != "Second question?" {
		t.Fatalf("first %q", c.First)
	}
	a.Note["D2"] = "x"
	if c := Of(d, a); c.First != "why" || c.Label() != "1 command" {
		t.Fatalf("%+v", c)
	}
}
