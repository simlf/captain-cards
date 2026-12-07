package open

import (
	"testing"
	"time"
)

func TestPruneRetiresOnlyOldOpenCards(t *testing.T) {
	t.Setenv("CAPTAIN_CARDS_STATE", t.TempDir())
	day := int64(24 * 3600)
	apply(t, "r1", 0, "decide: envoy | Old question? | a ; b")
	apply(t, "r2", 3*day, "decide: web | Fresh question? | a ; b")
	now := time.Unix(4*day, 0)

	if n, _ := Prune(2*24*time.Hour, now, true); n != 1 {
		t.Fatalf("dry run counted %d", n)
	}
	if n, _ := Prune(2*24*time.Hour, now, true); n != 1 {
		t.Fatal("dry run must not retire")
	}
	if n, _ := Prune(2*24*time.Hour, now, false); n != 1 {
		t.Fatalf("retired %d", n)
	}
	d := apply(t, "r3", 4*day, "fyi: web | news")
	if got := ids(d); got != "I1=news,D1=Fresh question?" {
		t.Fatal(got)
	}
}

func TestStaleThresholdFromEnv(t *testing.T) {
	if StaleAfter() != 48*time.Hour {
		t.Fatal("default is 2 days")
	}
	t.Setenv("CAPTAIN_CARDS_STALE_DAYS", "5")
	if StaleAfter() != 120*time.Hour {
		t.Fatal("env ignored")
	}
}
