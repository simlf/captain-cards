// Package waiting counts what firstmate is still waiting on the captain for in
// its latest reply, so the same numbers feed the toast, the herdr status
// surfaces and the cards popup.
package waiting

import (
	"fmt"
	"strings"

	"github.com/simlf/captain-cards/internal/reply"
	"github.com/simlf/captain-cards/internal/state"
)

// Count is the open work in one reply.
type Count struct {
	Decisions int
	Commands  int
	First     string // the first open decision question, else the first command's reason
}

// Any is true when something is still open.
func (c Count) Any() bool { return c.Decisions+c.Commands > 0 }

// Label is a short human line: "2 decisions · 1 command".
func (c Count) Label() string {
	var parts []string
	if c.Decisions > 0 {
		parts = append(parts, Plural(c.Decisions, "decision"))
	}
	if c.Commands > 0 {
		parts = append(parts, Plural(c.Commands, "command"))
	}
	return strings.Join(parts, " · ")
}

// Plural writes "1 decision" or "2 decisions".
func Plural(n int, w string) string {
	if n == 1 {
		return "1 " + w
	}
	return fmt.Sprintf("%d %ss", n, w)
}

// Answered reports whether the captain dealt with a decide or run card.
func Answered(c reply.Card, a *state.Answers) bool {
	if a == nil {
		return false
	}
	switch c.Kind {
	case reply.Decide:
		_, picked := a.Choice[c.ID]
		return picked || a.Note[c.ID] != ""
	case reply.Run:
		_, ran := a.Ran[c.ID]
		return ran || a.Note[c.ID] != ""
	}
	return false
}

// Of counts the open decide and run cards. Once the answers were sent nothing
// is open any more.
func Of(d reply.Digest, a *state.Answers) Count {
	var out Count
	if a != nil && a.Sent {
		return out
	}
	firstDecision := false
	for _, c := range d.Cards {
		if c.Kind == reply.FYI || Answered(c, a) {
			continue
		}
		switch c.Kind {
		case reply.Decide:
			out.Decisions++
			if !firstDecision {
				out.First, firstDecision = c.Text, true
			}
		case reply.Run:
			out.Commands++
			if out.First == "" {
				out.First = c.Text
			}
		}
	}
	return out
}
