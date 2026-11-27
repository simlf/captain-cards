// captain-cards: a herdr plugin that turns firstmate's long replies into
// answerable cards, and teaches herdr's shortcuts.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/simlf/captain-cards/internal/cards"
	"github.com/simlf/captain-cards/internal/herdr"
	"github.com/simlf/captain-cards/internal/keys"
	"github.com/simlf/captain-cards/internal/reply"
	"github.com/simlf/captain-cards/internal/state"
	"github.com/simlf/captain-cards/internal/term"
)

const pluginID = "captain-cards"

const usage = `captain-cards - firstmate reply cards and a herdr shortcut trainer

usage:
  captain-cards [cards]        reply-cards popup for firstmate's last reply
  captain-cards keys           herdr shortcut cheat sheet and quiz
  captain-cards keys --list    print the cheat sheet as plain text
  captain-cards open <pane>    open a manifest pane (cards|keys) as a herdr popup
  captain-cards event          herdr event hook: daily tip, toast when firstmate needs you
  captain-cards tip [--force]  show one herdr shortcut as a toast (once a day)
  captain-cards show           print the parsed cards of the last reply (debug)

env:
  CAPTAIN_CARDS_HOME     firstmate home (default ~/code/firstmate)
  CAPTAIN_CARDS_SESSION  a Claude Code session .jsonl to read instead of the captain's
  CAPTAIN_CARDS_STATE    state dir (default ~/.local/state/captain-cards)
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

// nudge toasts once per reply when firstmate has settled and needs the captain.
func nudge() error {
	host := term.Detect()
	home, capt, ok := findCaptain(host)
	if !ok || (capt.Status != "idle" && capt.Status != "done") {
		return nil
	}
	path, err := sessionFile(home, capt.SessionID)
	if err != nil {
		return nil
	}
	r, err := reply.FromFile(path)
	if err != nil || r.Text == "" {
		return nil
	}
	d := reply.Parse(r.Text)
	nd, nr := d.Count(reply.Decide), d.Count(reply.Run)
	if nd+nr == 0 {
		return nil
	}
	f := &state.File{}
	if err := state.Load("answers.json", f); err != nil {
		return err
	}
	a := f.For(r.ID())
	if a.Notified || a.Sent {
		return nil
	}
	a.Notified = true
	if err := state.Save("answers.json", f); err != nil {
		return err
	}
	var parts []string
	if nd > 0 {
		parts = append(parts, plural(nd, "decision"))
	}
	if nr > 0 {
		parts = append(parts, plural(nr, "command"))
	}
	key := "prefix+m"
	if host.Name() != "herdr" {
		key = "cmd+shift+m"
	}
	return notify(host, "firstmate needs you", strings.Join(parts, " · ")+" · "+key+" opens the cards")
}

func plural(n int, w string) string {
	if n == 1 {
		return "1 " + w
	}
	return fmt.Sprintf("%d %ss", n, w)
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

// notify shows a toast on the host: herdr's notification, or a macOS banner
// under herdr-app, which has no toast command of its own.
func notify(host term.Host, title, body string) error {
	if host.Name() == "herdr" {
		return herdr.Notify(title, body)
	}
	script := fmt.Sprintf("display notification %q with title %q", body, title)
	return exec.Command("osascript", "-e", script).Run()
}
