// captain-cards: a herdr plugin that turns firstmate's long replies into
// answerable cards, and teaches herdr's shortcuts.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/simlf/captain-cards/internal/cards"
	"github.com/simlf/captain-cards/internal/herdr"
	"github.com/simlf/captain-cards/internal/keys"
	"github.com/simlf/captain-cards/internal/notify"
	"github.com/simlf/captain-cards/internal/open"
	"github.com/simlf/captain-cards/internal/reply"
	"github.com/simlf/captain-cards/internal/state"
	"github.com/simlf/captain-cards/internal/term"
	"github.com/simlf/captain-cards/internal/waiting"
)

const pluginID = "captain-cards"

const usage = `captain-cards - firstmate reply cards and a herdr shortcut trainer

usage:
  captain-cards [cards]        reply-cards popup for firstmate's last reply
  captain-cards keys           herdr shortcut cheat sheet and quiz
  captain-cards keys --list    print the cheat sheet as plain text
  captain-cards open <pane>    open a manifest pane (cards|keys) as a herdr popup
  captain-cards event          herdr event hook: daily tip, waiting mark and toast when firstmate needs you
  captain-cards tip [--force]  show one herdr shortcut as a toast (once a day)
  captain-cards status         one line "firstmate waits: 2 decisions" (nothing when none), for herdr's tab_bar_right
  captain-cards notify [--dry-run]  toast the new decisions and commands of the last reply (Claude Code Stop hook)
  captain-cards prune --older-than 2d [--dry-run]  retire open cards first seen longer ago than that
  captain-cards show           print the parsed cards of the last reply (debug)

env:
  CAPTAIN_CARDS_HOME     firstmate home (default ~/code/firstmate)
  CAPTAIN_CARDS_SESSION  a Claude Code session .jsonl to read instead of the captain's
  CAPTAIN_CARDS_STATE    state dir (default ~/.local/state/captain-cards)
  CAPTAIN_CARDS_STALE_DAYS  days before an open card is stale (default 2)
  CAPTAIN_CARDS_NOTIFY_CMD  fallback toast command when herdr is unreachable, e.g. "terminal-notifier -title {title} -message {body}"
`

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "captain-cards:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	cmd := "cards"
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "-h", "--help", "help":
		fmt.Fprint(out, usage)
		return nil
	case "cards":
		in, err := load()
		if err != nil {
			return err
		}
		msg, err := cards.Run(in)
		if msg != "" {
			fmt.Fprintln(out, msg)
		}
		return err
	case "keys":
		if len(args) > 0 && args[0] == "--list" {
			return keys.Print(out)
		}
		return keys.Train()
	case "open":
		pane := "cards"
		if len(args) > 0 {
			pane = args[0]
		}
		id := os.Getenv("HERDR_PLUGIN_ID")
		if id == "" {
			id = pluginID
		}
		return herdr.OpenPopup(id, pane)
	case "tip":
		return keys.Tip(len(args) > 0 && args[0] == "--force")
	case "event":
		_ = keys.Tip(false)
		return nudge()
	case "status":
		return status(out)
	case "prune":
		return prune(args, out)
	case "notify":
		notifyNew(out, len(args) > 0 && args[0] == "--dry-run")
		return nil
	case "show":
		in, err := load()
		if err != nil {
			return err
		}
		return show(in, out)
	}
	return fmt.Errorf("unknown command %q\n\n%s", cmd, usage)
}

func defaultHome() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "code", "firstmate")
}

// findCaptain resolves the firstmate home and its terminal. Under herdr-app
// the home defaults to wherever the captain terminal sits, so a second home
// (a lab copy) works without configuration.
func findCaptain(host term.Host) (string, term.Captain, bool) {
	home := os.Getenv("CAPTAIN_CARDS_HOME")
	if home == "" && host.Name() == "herdr" {
		home = defaultHome()
	}
	c, ok := host.Captain(home)
	if home == "" {
		home = defaultHome()
		if ok && c.Cwd != "" {
			home = c.Cwd
		}
	}
	return home, c, ok
}

// load finds the captain pane and its latest reply.
func load() (cards.Input, error) {
	host := term.Detect()
	home, capt, found := findCaptain(host)
	in := cards.Input{Home: home, Host: host, Captain: capt, Found: found}
	path := os.Getenv("CAPTAIN_CARDS_SESSION")
	if path == "" {
		var err error
		if path, err = sessionFile(home, in.Captain.SessionID); err != nil {
			return in, err
		}
	}
	r, err := reply.FromFile(path)
	if err != nil {
		return in, err
	}
	if strings.TrimSpace(r.Text) == "" {
		return in, errors.New("firstmate has not replied yet in " + path)
	}
	in.Reply = r
	return in, nil
}

// sessionFile maps the firstmate home to Claude Code's session log: the
// session herdr reports for the captain pane, else the newest log there.
func sessionFile(home, sessionID string) (string, error) {
	userHome, _ := os.UserHomeDir()
	slug := strings.NewReplacer("/", "-", ".", "-").Replace(filepath.Clean(home))
	dir := filepath.Join(userHome, ".claude", "projects", slug)
	if sessionID != "" {
		p := filepath.Join(dir, sessionID+".jsonl")
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	matches, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if len(matches) == 0 {
		return "", fmt.Errorf("no Claude Code session log in %s (is firstmate running on Claude Code?)", dir)
	}
	sort.Slice(matches, func(i, j int) bool { return modTime(matches[i]) > modTime(matches[j]) })
	return matches[0], nil
}

func modTime(p string) int64 {
	st, err := os.Stat(p)
	if err != nil {
		return 0
	}
	return st.ModTime().UnixNano()
}

// latest reads the captain's newest reply, its cards and the saved answers.
func latest(host term.Host) (term.Captain, reply.Reply, reply.Digest, *state.File, *state.Answers, bool) {
	home, capt, ok := findCaptain(host)
	if !ok {
		return capt, reply.Reply{}, reply.Digest{}, nil, nil, false
	}
	path, err := sessionFile(home, capt.SessionID)
	if err != nil {
		return capt, reply.Reply{}, reply.Digest{}, nil, nil, false
	}
	r, err := reply.FromFile(path)
	if err != nil || r.Text == "" {
		return capt, r, reply.Digest{}, nil, nil, false
	}
	f := &state.File{}
	if err := state.Load("answers.json", f); err != nil {
		return capt, r, reply.Digest{}, nil, nil, false
	}
	d := reply.Parse(r.Text)
	if err := open.Apply(&d, r.ID(), time.Now()); err != nil {
		return capt, r, reply.Digest{}, nil, nil, false
	}
	return capt, r, d, f, f.For(r.ID()), true
}

// nudge runs when an agent's status changes. Once firstmate has settled it
// refreshes the durable "waiting on you" mark on the captain's pane (set while
// something is open, cleared once answered or when the new reply asks nothing)
// and toasts once per reply.
func nudge() error {
	host := term.Detect()
	capt, _, d, f, a, ok := latest(host)
	if !ok || (capt.Status != "idle" && capt.Status != "done") {
		return nil
	}
	w := waiting.Of(d, a)
	_ = host.Waiting(capt, w.Label())
	if !w.Any() || a.Notified || a.Sent {
		return nil
	}
	a.Notified = true
	if err := state.Save("answers.json", f); err != nil {
		return err
	}
	key := "prefix+m"
	if host.Name() != "herdr" {
		key = "cmd+shift+m"
	}
	return host.Toast("firstmate needs you: "+w.Label(), toastBody(w, key))
}

func prune(args []string, out io.Writer) error {
	older, dry := open.StaleAfter(), false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--dry-run":
			dry = true
		case "--older-than":
			i++
			if i == len(args) {
				return errors.New("--older-than needs a value like 2d or 36h")
			}
			d, err := parseAge(args[i])
			if err != nil {
				return err
			}
			older = d
		default:
			return fmt.Errorf("unknown prune flag %q", args[i])
		}
	}
	n, err := open.Prune(older, time.Now(), dry)
	verb := "retired"
	if dry {
		verb = "would retire"
	}
	fmt.Fprintf(out, "%s %s\n", verb, waiting.Plural(n, "card"))
	return err
}

// parseAge reads "2d" or any Go duration such as "36h".
func parseAge(s string) (time.Duration, error) {
	if days, ok := strings.CutSuffix(s, "d"); ok {
		n, err := strconv.Atoi(days)
		if err != nil || n < 0 {
			return 0, fmt.Errorf("bad age %q", s)
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("bad age %q", s)
	}
	return d, nil
}

// notifyNew runs as a Claude Code Stop hook: it never fails and prints
// nothing except in dry-run. The marker is saved before delivery so a slow or
// failing toast is never repeated.
func notifyNew(out io.Writer, dry bool) {
	in, err := load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "captain-cards notify:", err)
		return
	}
	var f state.File
	var m notify.Marker
	_ = state.Load("answers.json", &f)
	_ = state.Load(notify.File, &m)
	dec, cmd, keys := notify.New(reply.Parse(in.Reply.Text), f.Replies[in.Reply.ID()], m)
	body := notify.Body(dec, cmd)
	if body == "" {
		return
	}
	if n, err := open.Prune(open.StaleAfter(), time.Now(), true); err == nil {
		body = notify.WithStale(body, n)
	}
	if dry {
		fmt.Fprintln(out, pluginID+": "+body)
		return
	}
	m.Remember(keys)
	if err := state.Save(notify.File, m); err != nil {
		fmt.Fprintln(os.Stderr, "captain-cards notify:", err)
	}
	if err := notify.Deliver(pluginID, body, os.Getenv("CAPTAIN_CARDS_NOTIFY_CMD")); err != nil {
		fmt.Fprintln(os.Stderr, "captain-cards notify:", err)
	}
}

// toastBody leads with the first open question so the toast alone says what
// firstmate is waiting for.
func toastBody(w waiting.Count, key string) string {
	body := key + " opens the cards"
	if w.First != "" {
		body = w.First + "  (" + body + ")"
	}
	return body
}

// status prints the waiting count on one line, nothing when nothing waits. It
// is meant for herdr's tab_bar_right command entries, which show the last line
// of output and clear the entry when it is empty.
func status(out io.Writer) error {
	capt, _, d, _, a, ok := latest(term.Detect())
	if !ok || (capt.Status != "idle" && capt.Status != "done") {
		return nil
	}
	if w := waiting.Of(d, a); w.Any() {
		fmt.Fprintln(out, "firstmate waits: "+w.Label())
	}
	return nil
}

func show(in cards.Input, out io.Writer) error {
	d := reply.Parse(in.Reply.Text)
	fmt.Fprintf(out, "host: %s home: %s\n", in.Host.Name(), in.Home)
	fmt.Fprintf(out, "captain: %v %s (%s)\nreply %s at %s, structured=%v\n\nTL;DR: %s\n",
		in.Found, in.Captain.ID, in.Captain.Status, in.Reply.ID(), in.Reply.At.Local().Format("15:04"), d.Structured, d.TLDR)
	for _, c := range d.Cards {
		fmt.Fprintf(out, "\n[%s] %s %s", c.ID, c.Project, c.Text)
		if len(c.Options) > 0 {
			fmt.Fprintf(out, " options=%q", c.Options)
		}
		if c.Command != "" {
			fmt.Fprintf(out, " command=%q changes=%v", c.Command, c.Changes)
		}
		fmt.Fprintln(out)
	}
	return nil
}
