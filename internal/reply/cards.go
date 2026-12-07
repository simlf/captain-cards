package reply

import (
	"fmt"
	"regexp"
	"strings"
)

// Kind of card.
type Kind int

const (
	Decide Kind = iota // firstmate needs a choice
	Run                // a command the captain runs by hand
	FYI                // news, nothing to do
)

// Card is one piece of a reply.
type Card struct {
	ID      string // D1, C1, I1
	Kind    Kind
	Project string
	Text    string   // the question, the FYI text, or why a command is needed
	Options []string // Decide only
	Why     string   // Decide only
	Command string   // Run only
	Changes bool     // Run only: the command changes something (not read-only)
	Carried bool     // an earlier reply's card, still open
	Since   int64    // Carried only: unix time it first appeared
}

// Digest is a reply split into cards.
type Digest struct {
	TLDR       string
	Cards      []Card
	Done       []Card // done: lines, each retiring the card with the same project and question
	Structured bool   // the reply carried a captain-cards block
	Body       string
}

// Count returns how many cards of a kind the digest holds.
func (d Digest) Count(k Kind) int {
	n := 0
	for _, c := range d.Cards {
		if c.Kind == k {
			n++
		}
	}
	return n
}

var fence = regexp.MustCompile("(?s)```captain-cards[ \t]*\n(.*?)```")

// Parse splits a reply into cards.
func Parse(text string) Digest {
	locs := fence.FindAllStringSubmatchIndex(text, -1)
	if len(locs) == 0 {
		return fallback(text)
	}
	loc := locs[len(locs)-1]
	d := Digest{Structured: true}
	d.Body = strings.TrimSpace(text[:loc[0]] + text[loc[1]:])
	n := map[Kind]int{}
	for _, line := range strings.Split(text[loc[2]:loc[3]], "\n") {
		key, val, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		parts := fields(val, 4)
		switch key {
		case "tldr":
			d.TLDR = strings.TrimSpace(val)
		case "decide":
			if len(parts) < 2 {
				continue
			}
			n[Decide]++
			c := Card{ID: fmt.Sprintf("D%d", n[Decide]), Kind: Decide, Project: parts[0], Text: parts[1]}
			if len(parts) > 2 {
				for _, o := range strings.Split(parts[2], ";") {
					if o = strings.TrimSpace(o); o != "" {
						c.Options = append(c.Options, o)
					}
				}
			}
			if len(parts) > 3 {
				c.Why = parts[3]
			}
			d.Cards = append(d.Cards, c)
		case "run":
			// run: project | read|change | why | command  (command last: it may hold pipes)
			if len(parts) < 4 {
				continue
			}
			n[Run]++
			d.Cards = append(d.Cards, Card{ID: fmt.Sprintf("C%d", n[Run]), Kind: Run, Project: parts[0],
				Changes: !strings.EqualFold(parts[1], "read"), Text: parts[2], Command: parts[3]})
		case "done":
			if parts = fields(val, 2); len(parts) == 2 {
				d.Done = append(d.Done, Card{Project: parts[0], Text: parts[1]})
			}
		case "fyi":
			parts = fields(val, 2)
			n[FYI]++
			c := Card{ID: fmt.Sprintf("I%d", n[FYI]), Kind: FYI, Text: parts[len(parts)-1]}
			if len(parts) > 1 {
				c.Project = parts[0]
			}
			d.Cards = append(d.Cards, c)
		}
	}
	if d.TLDR == "" {
		d.TLDR = firstParagraph(d.Body)
	}
	return d
}

// fields splits on "|" into at most n fields, so the last field keeps any
// pipes of its own (a shell command).
func fields(s string, n int) []string {
	raw := strings.SplitN(s, "|", n)
	var out []string
	for _, p := range raw {
		out = append(out, strings.TrimSpace(p))
	}
	return out
}

func fallback(text string) Digest {
	d := Digest{Body: strings.TrimSpace(text)}
	paras := paragraphs(d.Body)
	if len(paras) == 0 {
		return d
	}
	d.TLDR = paras[0]
	for i, p := range paras[1:] {
		d.Cards = append(d.Cards, Card{ID: fmt.Sprintf("I%d", i+1), Kind: FYI, Text: p})
	}
	return d
}

func paragraphs(s string) []string {
	var out []string
	for _, p := range strings.Split(s, "\n\n") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func firstParagraph(s string) string {
	if ps := paragraphs(s); len(ps) > 0 {
		return ps[0]
	}
	return ""
}

var prURL = regexp.MustCompile(`https://github\.com/[\w.-]+/[\w.-]+/pull/\d+`)

// PRURLs lists the distinct pull request URLs in a card's text, in order.
func (c Card) PRURLs() []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range append([]string{c.Text, c.Why, c.Command}, c.Options...) {
		for _, u := range prURL.FindAllString(s, -1) {
			if !seen[u] {
				seen[u] = true
				out = append(out, u)
			}
		}
	}
	return out
}
