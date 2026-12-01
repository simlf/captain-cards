// Package term hides which terminal host runs firstmate: classic herdr (the
// TUI multiplexer, prefix+m) or herdr-app on herdr-core (hc, cmd+shift+m).
package term

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/simlf/captain-cards/internal/herdr"
	"github.com/simlf/captain-cards/internal/state"
)

// Captain is the firstmate primary's terminal.
type Captain struct {
	ID        string // herdr pane id, or hc terminal address
	Cwd       string
	SessionID string // Claude Code session id when the host knows it
	Status    string // idle, working, ... when the host knows it
	Agent     string // detected agent name ("claude") when the host knows it
	Workspace string // herdr workspace id when the host knows it
}

// Host is the terminal host captain-cards talks through.
type Host interface {
	Name() string
	// Captain finds firstmate's terminal; home may be empty when unknown.
	Captain(home string) (Captain, bool)
	// Prompt submits text to the captain, followed by Enter.
	Prompt(c Captain, text string) error
	// SplitTyped opens a shell next to the captain with cmd typed, NOT run.
	SplitTyped(c Captain, cmd, cwd string) (string, error)
	// Read returns a terminal's recent output.
	Read(id string, lines int) (string, error)
	// Waiting shows what is waiting on the captain (label like "2 decisions")
	// in a durable spot of the host UI, or clears it when label is empty.
	// Hosts without such a surface do nothing.
	Waiting(c Captain, label string) error
	// Toast shows a transient notification that asks for attention.
	Toast(title, body string) error
}

// Detect picks the host this process runs under.
func Detect() Host {
	if os.Getenv("HC_TERMINAL_ID") != "" {
		return hcHost{}
	}
	return herdrHost{}
}

// ---- classic herdr ----

type herdrHost struct{}

func (herdrHost) Name() string { return "herdr" }

func (herdrHost) Captain(home string) (Captain, bool) {
	a, ok := herdr.Captain(home)
	if !ok {
		return Captain{}, false
	}
	return Captain{ID: a.PaneID, Cwd: a.Dir(), SessionID: a.SessionID(), Status: a.Status, Agent: a.Agent, Workspace: a.WorkspaceID}, true
}

func (herdrHost) Waiting(c Captain, label string) error {
	return herdr.SetWaiting(c.ID, c.Agent, c.Workspace, label)
}

func (herdrHost) Toast(title, body string) error { return herdr.NotifyAttention(title, body) }

func (herdrHost) Prompt(c Captain, text string) error { return herdr.Prompt(c.ID, text) }

func (herdrHost) SplitTyped(c Captain, cmd, cwd string) (string, error) {
	pane, err := herdr.SplitBelow(c.ID, cwd)
	if err != nil {
		return "", err
	}
	if err := waitPrompt(func() (string, error) { return herdr.Read(pane, 5) }); err != nil {
		return pane, err
	}
	return pane, herdr.Type(pane, cmd)
}

func (herdrHost) Read(id string, lines int) (string, error) { return herdr.Read(id, lines) }

// ---- herdr-app / herdr-core ----

type hcHost struct{}

func (hcHost) Name() string { return "herdr-app" }

// hcBin finds herdr-core's CLI: herdr-app terminals start with a bare PATH.
func hcBin() string {
	for _, name := range []string{"hc", "herdr-core"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	home, _ := os.UserHomeDir()
	for _, p := range []string{filepath.Join(home, ".local", "bin", "hc"), "/opt/homebrew/bin/hc"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "hc"
}

func hc(args ...string) ([]byte, error) {
	cmd := exec.Command(hcBin(), args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return out, fmt.Errorf("hc %s: %s", args[0], msg)
	}
	return out, nil
}

type hcTerminal struct {
	Address string            `json:"address"`
	Cwd     string            `json:"cwd"`
	State   string            `json:"state"`
	Status  *string           `json:"status"`
	Labels  map[string]string `json:"labels"`
	// Foreground is the program running in the shell right now; its cwd is
	// where the captain really is (Cwd is only where the terminal started).
	Foreground *struct {
		Name string `json:"name"`
		Cwd  string `json:"cwd"`
	} `json:"foreground"`
}

// liveCwd is the foreground program's folder, else the terminal's.
func (t hcTerminal) liveCwd() string {
	if t.Foreground != nil && t.Foreground.Cwd != "" {
		return t.Foreground.Cwd
	}
	return t.Cwd
}

// runsClaude is true when Claude Code is the foreground program.
func (t hcTerminal) runsClaude() bool {
	return t.Foreground != nil && strings.Contains(t.Foreground.Name, "claude")
}

func hcGet(t string) (hcTerminal, error) {
	var out hcTerminal
	b, err := hc("get", t, "--json")
	if err != nil {
		return out, err
	}
	return out, json.Unmarshal(b, &out)
}

func hcList(label string) ([]hcTerminal, error) {
	args := []string{"ls", "--json"}
	if label != "" {
		args = append(args, "--label", label)
	}
	b, err := hc(args...)
	if err != nil {
		return nil, err
	}
	var res struct {
		Terminals []hcTerminal `json:"terminals"`
	}
	return res.Terminals, json.Unmarshal(b, &res)
}

// Captain is the other terminal in the tab captain-cards was opened in (the
// key splits the captain's pane), preferring one sitting in the firstmate home.
func (hcHost) Captain(home string) (Captain, bool) {
	self := os.Getenv("HC_TERMINAL_ID")
	var cands []hcTerminal
	if me, err := hcGet(self); err == nil && me.Labels["herdr.tab"] != "" {
		ts, _ := hcList("herdr.tab=" + me.Labels["herdr.tab"])
		for _, t := range ts {
			if t.Address != self && t.State == "live" {
				cands = append(cands, t)
			}
		}
	}
	fromTab := len(cands) > 0
	if len(cands) == 0 && home != "" { // opened elsewhere: any terminal in the home
		ts, _ := hcList("")
		for _, t := range ts {
			if t.Address != self && t.State == "live" {
				cands = append(cands, t)
			}
		}
	}
	if len(cands) == 0 {
		return Captain{}, false
	}
	// hc ls has no foreground details: read each candidate once.
	for i, t := range cands {
		if full, err := hcGet(t.Address); err == nil {
			cands[i] = full
		}
	}
	pick, best := cands[0], -1
	for _, t := range cands {
		score := 0
		if t.runsClaude() {
			score += 2
		}
		if home != "" && samePath(t.liveCwd(), home) {
			score += 4
		}
		if score > best {
			pick, best = t, score
		}
	}
	if !fromTab && best < 4 {
		return Captain{}, false // nothing outside the tab sits in the home
	}
	c := Captain{ID: pick.Address, Cwd: pick.liveCwd()}
	if pick.Status != nil {
		c.Status = *pick.Status
	}
	return c, true
}

// Waiting is a no-op: herdr-app has no plugin-writable status surface.
func (hcHost) Waiting(Captain, string) error { return nil }

// Toast is a macOS banner: herdr-app has no toast command of its own.
func (hcHost) Toast(title, body string) error {
	script := fmt.Sprintf("display notification %q with title %q sound name \"Ping\"", body, title)
	return exec.Command("osascript", "-e", script).Run()
}

func (hcHost) Prompt(c Captain, text string) error {
	_, err := hc("send", c.ID, text)
	return err
}

// SplitTyped starts a shell in the captain's tab whose first prompt already
// holds cmd (zsh's print -z), so it is typed but not run.
func (hcHost) SplitTyped(c Captain, cmd, cwd string) (string, error) {
	cap, err := hcGet(c.ID)
	if err != nil {
		return "", err
	}
	dir, err := prefillDir(cmd)
	if err != nil {
		return "", err
	}
	args := []string{"run", "--bg", "--no-parent", "--keep", "--json", "--cwd", cwd}
	for _, k := range []string{"herdr.space", "herdr.tab"} {
		if v := cap.Labels[k]; v != "" {
			args = append(args, "--label", k+"="+v)
		}
	}
	args = append(args, "--", "env", "ZDOTDIR="+dir, "zsh", "-i")
	b, err := hc(args...)
	if err != nil {
		return "", err
	}
	var t hcTerminal
	if err := json.Unmarshal(b, &t); err != nil {
		return "", err
	}
	return t.Address, nil
}

func (hcHost) Read(id string, lines int) (string, error) {
	b, err := hc("read", id, "--lines", fmt.Sprint(lines))
	return string(b), err
}

// prefillDir writes a ZDOTDIR that loads the normal zsh config and then puts
// cmd on the command line with print -z.
func prefillDir(cmd string) (string, error) {
	dir, err := os.MkdirTemp(stateDir(), "prefill-")
	if err != nil {
		return "", err
	}
	files := map[string]string{
		"cmd":     cmd,
		".zshenv": "[[ -f $HOME/.zshenv ]] && source $HOME/.zshenv\n",
		".zshrc": "_cc_dir=$ZDOTDIR; ZDOTDIR=$HOME\n" +
			"[[ -f $HOME/.zshrc ]] && source $HOME/.zshrc\n" +
			"print -rz -- \"$(<$_cc_dir/cmd)\"; rm -rf -- \"$_cc_dir\"; unset _cc_dir\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			return "", err
		}
	}
	return dir, nil
}

func stateDir() string {
	d := state.Dir()
	_ = os.MkdirAll(d, 0o755)
	return d
}

func samePath(a, b string) bool {
	return a != "" && b != "" && filepath.Clean(a) == filepath.Clean(b)
}

// waitPrompt polls a new pane until its shell has drawn something, so typed
// text lands on a prompt rather than in a half-started shell.
func waitPrompt(read func() (string, error)) error {
	for i := 0; i < 20; i++ {
		if out, err := read(); err == nil && strings.TrimSpace(out) != "" {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return nil
}
