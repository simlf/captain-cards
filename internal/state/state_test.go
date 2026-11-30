package state

import (
	"os"
	"testing"
)

func TestLoadCorruptStartsEmpty(t *testing.T) {
	t.Setenv("CAPTAIN_CARDS_STATE", t.TempDir())
	if err := os.WriteFile(path("answers.json"), []byte(`{"replies":`), 0o644); err != nil {
		t.Fatal(err)
	}
	f := &File{}
	if err := Load("answers.json", f); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path("answers.json.bad")); err != nil {
		t.Fatal("corrupt file not kept as .bad")
	}
	if err := Save("answers.json", f); err != nil {
		t.Fatal(err)
	}
}

func TestRanSurvivesRoundTripAndOldFiles(t *testing.T) {
	t.Setenv("CAPTAIN_CARDS_STATE", t.TempDir())
	if err := os.WriteFile(path("answers.json"), []byte(`{"replies":{"r":{"split":{"C1":"p1"}}},"order":["r"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	f := &File{}
	if err := Load("answers.json", f); err != nil {
		t.Fatal(err)
	}
	a := f.For("r")
	if len(a.Ran) != 0 || a.Split["C1"] != "p1" {
		t.Fatalf("old file: %+v", a)
	}
	a.Ran["C1"] = 1700000000
	if err := Save("answers.json", f); err != nil {
		t.Fatal(err)
	}
	g := &File{}
	if err := Load("answers.json", g); err != nil {
		t.Fatal(err)
	}
	if g.For("r").Ran["C1"] != 1700000000 {
		t.Fatal("ran lost on round trip")
	}
}
