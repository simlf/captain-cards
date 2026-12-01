package main

import (
	"strings"
	"testing"

	"github.com/simlf/captain-cards/internal/waiting"
)

func TestToastLeadsWithTheFirstQuestion(t *testing.T) {
	w := waiting.Count{Decisions: 2, Commands: 1, First: "Caddy or Traefik for the edge?"}
	body := toastBody(w, "prefix+m")
	if !strings.HasPrefix(body, "Caddy or Traefik for the edge?") || !strings.Contains(body, "prefix+m opens the cards") {
		t.Fatalf("body %q", body)
	}
	if strings.Contains(body, "—") {
		t.Fatal("em dash in the toast")
	}
	if got := toastBody(waiting.Count{Commands: 1}, "cmd+shift+m"); got != "cmd+shift+m opens the cards" {
		t.Fatalf("no question: %q", got)
	}
}
