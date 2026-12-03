// Package open keeps decide and run cards the captain has not dealt with, so a
// newer reply that forgets them does not make them vanish.
package open

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/simlf/captain-cards/internal/reply"
	"github.com/simlf/captain-cards/internal/state"
)

const (
	file       = "open.json"
	maxCarried = 30

	Answered  = "answered"
	Dismissed = "dismissed"
)

// Entry is one remembered card. State is empty while the card is open.
type Entry struct {
	Key   string     `json:"key"`
	Card  reply.Card `json:"card"`
	Since int64      `json:"since"`
	State string     `json:"state,omitempty"`
	ID    string     `json:"id,omitempty"` // card id in the last merged reply
}

// File is the store: the reply last merged and every remembered card.
type File struct {
	Reply   string  `json:"reply"`
	Entries []Entry `json:"entries"`
}

// Key is a stable identity: project plus the normalized question text.
func Key(c reply.Card) string {
	text := strings.ToLower(strings.Join(strings.Fields(c.Text), " "))
	sum := sha1.Sum([]byte(strings.ToLower(strings.TrimSpace(c.Project)) + "\x00" + text))
	return hex.EncodeToString(sum[:])[:12]
}

// Apply merges the digest of reply rid into the store and rewrites d.Cards:
// the reply's own cards first, then the still-open earlier ones, oldest first.
// Carried cards take the next free ids (D<n+1>…, C<n+1>…); the ids are stored,
// so reopening the same reply never moves an answer to another question.
func Apply(d *reply.Digest, rid string, now time.Time) error {
	f := &File{}
	if err := state.Load(file, f); err != nil {
		return err
	}
	var err error
	if f.Reply != rid {
		f.merge(*d, rid, now)
		err = state.Save(file, f)
	}
	d.Cards = f.view(d.Cards)
	return err
}

// Mark closes the card with this key: Answered or Dismissed.
func Mark(key, st string) error {
	f := &File{}
	if err := state.Load(file, f); err != nil {
		return err
	}
	for i := range f.Entries {
		if f.Entries[i].Key == key {
			f.Entries[i].State = st
		}
	}
	return state.Save(file, f)
}

func (f *File) merge(d reply.Digest, rid string, now time.Time) {
	cur := map[string]bool{}
	for _, c := range d.Cards {
		if c.Kind == reply.FYI {
			continue
		}
		k := Key(c)
		cur[k] = true
		if i := f.find(k); i >= 0 {
			f.Entries[i].Card, f.Entries[i].ID = c, c.ID
		} else {
			f.Entries = append(f.Entries, Entry{Key: k, Card: c, Since: now.Unix(), ID: c.ID})
		}
	}
	for _, done := range d.Done {
		if i := f.find(Key(done)); i >= 0 {
			f.Entries[i].State = Dismissed
		}
	}
	var keep []Entry
	for _, e := range f.Entries {
		if cur[e.Key] || e.State == "" {
			keep = append(keep, e)
		}
	}
	f.Entries = keep
	var carried []int
	for i, e := range f.Entries {
		if !cur[e.Key] {
			carried = append(carried, i)
		}
	}
	sort.SliceStable(carried, func(a, b int) bool { return f.Entries[carried[a]].Since < f.Entries[carried[b]].Since })
	drop := map[int]bool{}
	for len(carried)-len(drop) > maxCarried {
		drop[carried[len(drop)]] = true
	}
	n := map[reply.Kind]int{reply.Decide: d.Count(reply.Decide), reply.Run: d.Count(reply.Run)}
	for _, i := range carried {
		if drop[i] {
			continue
		}
		c := f.Entries[i].Card
		n[c.Kind]++
		prefix := "D"
		if c.Kind == reply.Run {
			prefix = "C"
		}
		f.Entries[i].ID = fmt.Sprintf("%s%d", prefix, n[c.Kind])
	}
	keep = keep[:0:0]
	for i, e := range f.Entries {
		if !drop[i] {
			keep = append(keep, e)
		}
	}
	f.Entries = keep
	f.Reply = rid
}

func (f *File) find(key string) int {
	for i, e := range f.Entries {
		if e.Key == key {
			return i
		}
	}
	return -1
}

func (f *File) view(cards []reply.Card) []reply.Card {
	var out []reply.Card
	cur := map[string]bool{}
	for _, c := range cards {
		if c.Kind != reply.FYI {
			k := Key(c)
			cur[k] = true
			if i := f.find(k); i >= 0 && f.Entries[i].State == Dismissed {
				continue
			}
		}
		out = append(out, c)
	}
	var carried []Entry
	for _, e := range f.Entries {
		if !cur[e.Key] && e.ID != "" && e.State != Dismissed {
			carried = append(carried, e)
		}
	}
	sort.SliceStable(carried, func(a, b int) bool { return carried[a].Since < carried[b].Since })
	for _, e := range carried {
		c := e.Card
		c.ID, c.Carried, c.Since = e.ID, true, e.Since
		out = append(out, c)
	}
	return out
}
