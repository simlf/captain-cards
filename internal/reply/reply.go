// Package reply reads firstmate's latest reply from the captain's Claude Code
// session log and splits it into cards.
//
// firstmate is asked (see docs/firstmate-rule.md) to end a
// reply with a fenced block:
//
//	```captain-cards
//	tldr: one or two sentences
//	decide: project | question | option a ; option b | why it matters
//	run: project | read or change | why | command
//	fyi: project | text
//	```
//
// A reply without the block still gets cards: its first paragraph becomes the
// TL;DR and every other paragraph an FYI card.
package reply

import (
	"bufio"
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"strings"
	"time"
)

// Calm's preservation rule: a mid-turn note is kept only when it carries a
// newline or is at least this long. The final text block is always kept.
const preserveMinChars = 240

// tailBytes bounds how much of a long session log is read.
const tailBytes = 4 << 20

// Reply is the text of firstmate's latest answer to the captain.
type Reply struct {
	Text string
	At   time.Time
}

// ID is a short stable identity for the reply, used to key saved answers.
func (r Reply) ID() string {
	sum := sha1.Sum([]byte(r.Text))
	return hex.EncodeToString(sum[:])[:10]
}

type entry struct {
	Type        string    `json:"type"`
	IsMeta      bool      `json:"isMeta"`
	IsSidechain bool      `json:"isSidechain"`
	Timestamp   time.Time `json:"timestamp"`
	Message     struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type block struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// FromFile reads the latest reply from a Claude Code session log (.jsonl).
func FromFile(path string) (Reply, error) {
	f, err := os.Open(path)
	if err != nil {
		return Reply{}, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return Reply{}, err
	}
	var r io.Reader = f
	skipFirst := false
	if st.Size() > tailBytes {
		if _, err := f.Seek(st.Size()-tailBytes, io.SeekStart); err != nil {
			return Reply{}, err
		}
		skipFirst = true // starts mid-line
	}
	return Latest(r, skipFirst)
}

// Latest scans a session log and returns the assistant text written after the
// last genuine user message.
func Latest(r io.Reader, skipFirst bool) (Reply, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	var texts, withBlock []string
	var at, withBlockAt time.Time
	first := true
	for sc.Scan() {
		line := sc.Bytes()
		if first && skipFirst {
			first = false
			continue
		}
		first = false
		var e entry
		if json.Unmarshal(line, &e) != nil || e.IsSidechain {
			continue
		}
		switch e.Type {
		case "user":
			if !e.IsMeta && isPrompt(e.Message.Content) {
				if hasFence(texts) {
					withBlock, withBlockAt = texts, at
				}
				texts, at = nil, time.Time{}
			}
		case "assistant":
			for _, b := range blocks(e.Message.Content) {
				if b.Type == "text" && strings.TrimSpace(b.Text) != "" {
					texts = append(texts, b.Text)
					at = e.Timestamp
				}
			}
		}
	}
	if err := sc.Err(); err != nil {
		return Reply{}, err
	}
	if !hasFence(texts) && withBlock != nil {
		texts, at = withBlock, withBlockAt
	}
	var kept []string
	for i, t := range texts {
		last := i == len(texts)-1
		if last || strings.Contains(t, "\n") || len(strings.TrimSpace(t)) >= preserveMinChars {
			kept = append(kept, strings.TrimSpace(t))
		}
	}
	return Reply{Text: strings.Join(kept, "\n\n"), At: at}, nil
}

// isPrompt is true for a message the captain (or a wake) typed, false for a
// tool result echoed back as a user entry.
func isPrompt(raw json.RawMessage) bool {
	for _, b := range blocks(bytes.TrimSpace(raw)) {
		if b.Type == "text" && !isWake(b.Text) {
			return true
		}
	}
	return false
}

// isWake is true for a notice the harness injects as a user entry.
func isWake(text string) bool {
	t := strings.TrimSpace(text)
	for _, p := range []string{"<task-notification>", "FIRSTMATE SUPERVISION WAKE", "<system-reminder>", "[SYSTEM NOTIFICATION"} {
		if strings.HasPrefix(t, p) {
			return true
		}
	}
	return strings.Contains(t, "Stop hook")
}

func hasFence(texts []string) bool {
	return strings.Contains(strings.Join(texts, "\n"), "```captain-cards")
}

func blocks(raw json.RawMessage) []block {
	var bs []block
	if json.Unmarshal(raw, &bs) == nil {
		return bs
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return []block{{Type: "text", Text: s}}
	}
	return nil
}
