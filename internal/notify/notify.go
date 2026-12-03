// Package notify decides which open cards are new since the last toast and
// delivers one toast for them.
package notify

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"os/exec"
	"strings"

	"github.com/simlf/captain-cards/internal/herdr"
	"github.com/simlf/captain-cards/internal/reply"
	"github.com/simlf/captain-cards/internal/state"
	"github.com/simlf/captain-cards/internal/waiting"
)

const (
	// File is the marker of cards already notified, in the state dir.
	File = "notified.json"
	keep = 300
)

// Marker lists the keys of cards already notified, oldest first.
type Marker struct {
	Keys []string `json:"keys"`
}

// Key identifies a card across replies, so a carried card never notifies twice.
func Key(c reply.Card) string {
	sum := sha1.Sum([]byte(fmt.Sprint(c.Kind, "|", c.Project, "|", c.Text)))
	return hex.EncodeToString(sum[:])[:12]
}

// New counts the open decide and run cards not in the marker and returns their keys.
func New(d reply.Digest, a *state.Answers, m Marker) (decisions, commands int, keys []string) {
	if a != nil && a.Sent {
		return
	}
	seen := map[string]bool{}
	for _, k := range m.Keys {
		seen[k] = true
	}
	for _, c := range d.Cards {
		if c.Kind == reply.FYI || waiting.Answered(c, a) || seen[Key(c)] {
			continue
		}
		seen[Key(c)] = true
		keys = append(keys, Key(c))
		if c.Kind == reply.Decide {
			decisions++
		} else {
			commands++
		}
	}
	return
}

// Body is "2 decisions, 1 command waiting", empty when nothing is new.
func Body(decisions, commands int) string {
	var parts []string
	if decisions > 0 {
		parts = append(parts, waiting.Plural(decisions, "decision"))
	}
	if commands > 0 {
		parts = append(parts, waiting.Plural(commands, "command"))
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, ", ") + " waiting"
}

// WithStale adds ", K stale cards" to a non-empty toast body.
func WithStale(body string, stale int) string {
	if body == "" || stale == 0 {
		return body
	}
	return body + ", " + waiting.Plural(stale, "stale card")
}

// Remember appends keys to the marker, keeping the newest.
func (m *Marker) Remember(keys []string) {
	m.Keys = append(m.Keys, keys...)
	if len(m.Keys) > keep {
		m.Keys = m.Keys[len(m.Keys)-keep:]
	}
}

// Deliver shows the toast through herdr, else through cmd ({title} and {body}
// are substituted in each word). It returns the last error when nothing worked.
func Deliver(title, body, cmd string) error {
	err := herdr.Notify(title, body)
	if err == nil {
		return nil
	}
	words := strings.Fields(cmd)
	if len(words) == 0 {
		return err
	}
	r := strings.NewReplacer("{title}", title, "{body}", body)
	for i, w := range words {
		words[i] = r.Replace(w)
	}
	return exec.Command(words[0], words[1:]...).Run()
}
