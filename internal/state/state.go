// Package state keeps the captain's in-progress answers on disk, so closing
// the popup never loses a draft, a choice or an open split.
package state

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Dir is where captain-cards keeps its files.
func Dir() string {
	if d := os.Getenv("CAPTAIN_CARDS_STATE"); d != "" {
		return d
	}
	if d := os.Getenv("XDG_STATE_HOME"); d != "" {
		return filepath.Join(d, "captain-cards")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "captain-cards")
}

// Answers holds what the captain did with one reply's cards.
type Answers struct {
	Choice   map[string]int    `json:"choice,omitempty"` // card id -> option index
	Note     map[string]string `json:"note,omitempty"`   // card id -> free text
	Split    map[string]string `json:"split,omitempty"`  // run card id -> pane id
	Attach   map[string]bool   `json:"attach,omitempty"` // run card id -> send output back
	Sent     bool              `json:"sent,omitempty"`
	Notified bool              `json:"notified,omitempty"` // toast shown for this reply
}

// File is the whole state file.
type File struct {
	Replies map[string]*Answers `json:"replies"`
	Order   []string            `json:"order"` // oldest first, trimmed to keep
}

const keep = 30

func path(name string) string { return filepath.Join(Dir(), name) }

// Load reads a JSON state file, returning zero value when it does not exist.
func Load(name string, v any) error {
	b, err := os.ReadFile(path(name))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// Save writes a JSON state file atomically.
func Save(name string, v any) error {
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path(name) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path(name))
}

// For returns (creating) the answers for a reply id.
func (f *File) For(id string) *Answers {
	if f.Replies == nil {
		f.Replies = map[string]*Answers{}
	}
	a, ok := f.Replies[id]
	if !ok {
		a = &Answers{}
		f.Replies[id] = a
		f.Order = append(f.Order, id)
		for len(f.Order) > keep {
			delete(f.Replies, f.Order[0])
			f.Order = f.Order[1:]
		}
	}
	if a.Choice == nil {
		a.Choice = map[string]int{}
	}
	if a.Note == nil {
		a.Note = map[string]string{}
	}
	if a.Split == nil {
		a.Split = map[string]string{}
	}
	if a.Attach == nil {
		a.Attach = map[string]bool{}
	}
	return a
}
