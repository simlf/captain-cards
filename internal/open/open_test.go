package open

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/simlf/captain-cards/internal/reply"
)

func digest(lines ...string) reply.Digest {
	return reply.Parse("```captain-cards\n" + strings.Join(lines, "\n") + "\n```")
}

func apply(t *testing.T, rid string, at int64, lines ...string) reply.Digest {
	t.Helper()
	d := digest(lines...)
	if err := Apply(&d, rid, time.Unix(at, 0)); err != nil {
		t.Fatal(err)
	}
	return d
}

func ids(d reply.Digest) string {
	var out []string
	for _, c := range d.Cards {
		out = append(out, c.ID+"="+c.Text)
	}
	return strings.Join(out, ",")
}

func TestCarriedCardStaysAfterNewReply(t *testing.T) {
	t.Setenv("CAPTAIN_CARDS_STATE", t.TempDir())
	apply(t, "r1", 100, "decide: envoy | Replica count? | 2 ; 3")
	d := apply(t, "r2", 200, "decide: web | Deploy now? | yes ; no", "run: db | read | check | uptime")
	if got := ids(d); got != "D1=Deploy now?,C1=check,D2=Replica count?" {
		t.Fatal(got)
	}
	c := d.Cards[2]
	if !c.Carried || c.Since != 100 || len(c.Options) != 2 {
		t.Fatalf("%+v", c)
	}
}

func TestReopenKeepsIdsEvenAfterDismiss(t *testing.T) {
	t.Setenv("CAPTAIN_CARDS_STATE", t.TempDir())
	apply(t, "r1", 100, "decide: a | First?", "decide: b | Second?")
	apply(t, "r2", 200, "decide: c | New?")
	if err := Mark(Key(reply.Card{Project: "a", Text: "First?"}), Dismissed); err != nil {
		t.Fatal(err)
	}
	d := apply(t, "r2", 300, "decide: c | New?")
	if got := ids(d); got != "D1=New?,D3=Second?" {
		t.Fatal(got)
	}
}

func TestAnsweredCardDoesNotCarryOn(t *testing.T) {
	t.Setenv("CAPTAIN_CARDS_STATE", t.TempDir())
	apply(t, "r1", 100, "decide: a | First?")
	apply(t, "r2", 200, "fyi: a | news")
	if err := Mark(Key(reply.Card{Project: "a", Text: "First?"}), Answered); err != nil {
		t.Fatal(err)
	}
	if d := apply(t, "r3", 300, "fyi: a | more"); ids(d) != "I1=more" {
		t.Fatal(ids(d))
	}
}

func TestDoneLineRetiresCarriedCardAcrossCaseAndSpacing(t *testing.T) {
	t.Setenv("CAPTAIN_CARDS_STATE", t.TempDir())
	apply(t, "r1", 100, "decide: Envoy | Replica  count? | 2 ; 3")
	d := apply(t, "r2", 200, "done: envoy | replica count?")
	if len(d.Cards) != 0 {
		t.Fatal(ids(d))
	}
}

func TestCarriedCapDropsOldest(t *testing.T) {
	t.Setenv("CAPTAIN_CARDS_STATE", t.TempDir())
	for i := 0; i < 40; i++ {
		apply(t, fmt.Sprintf("r%d", i), int64(100+i), fmt.Sprintf("decide: p | Q%d?", i))
	}
	d := apply(t, "last", 500, "fyi: p | x")
	if len(d.Cards) != 31 || d.Cards[1].Text != "Q10?" || d.Cards[30].Text != "Q39?" {
		t.Fatalf("%d first=%q", len(d.Cards), d.Cards[1].Text)
	}
}
