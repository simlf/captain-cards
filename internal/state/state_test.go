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
