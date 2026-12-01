package herdr

import (
	"slices"
	"strings"
	"testing"
)

func TestWaitingArgsSetsDisplayStateAndToken(t *testing.T) {
	args := WaitingArgs("w1:p2", "claude", "2 decisions · 1 command")
	want := []string{"pane", "report-metadata", "w1:p2", "--source", "captain-cards", "--agent", "claude",
		"--display-agent", "claude · 2 decisions · 1 command",
		"--state-label", "idle=2 decisions · 1 command waiting",
		"--state-label", "done=2 decisions · 1 command waiting",
		"--token", "waiting=2 decisions · 1 command", "--ttl-ms", "86400000"}
	if !slices.Equal(args, want) {
		t.Fatalf("got  %q\nwant %q", args, want)
	}
	for _, a := range args {
		if strings.Contains(a, "—") {
			t.Fatalf("em dash in %q", a)
		}
	}
}

func TestWaitingArgsClears(t *testing.T) {
	args := WaitingArgs("w1:p2", "claude", "")
	for _, f := range []string{"--clear-display-agent", "--clear-state-labels", "--clear-token"} {
		if !slices.Contains(args, f) {
			t.Fatalf("%s missing from %q", f, args)
		}
	}
	if slices.Contains(args, "--display-agent") {
		t.Fatalf("clear must not set: %q", args)
	}
}

func TestWorkspaceArgs(t *testing.T) {
	if got := WorkspaceArgs("w1", "1 decision"); !slices.Equal(got, []string{"workspace", "report-metadata", "w1", "--source", "captain-cards", "--token", "waiting=1 decision", "--ttl-ms", "86400000"}) {
		t.Fatalf("%q", got)
	}
	if got := WorkspaceArgs("w1", ""); !slices.Equal(got, []string{"workspace", "report-metadata", "w1", "--source", "captain-cards", "--clear-token", "waiting"}) {
		t.Fatalf("%q", got)
	}
}
