// Package herdr drives the herdr CLI. Every call goes through the binary herdr
// hands plugins in HERDR_BIN_PATH, so the plugin always talks to the session
// that launched it.
package herdr

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func bin() string {
	if b := os.Getenv("HERDR_BIN_PATH"); b != "" {
		return b
	}
	return "herdr"
}

func run(args ...string) ([]byte, error) {
	cmd := exec.Command(bin(), args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return out, fmt.Errorf("herdr %s: %s", args[0]+" "+args[1], msg)
	}
	return out, nil
}

// Agent is the part of herdr's agent list the plugin needs.
type Agent struct {
	PaneID        string `json:"pane_id"`
	Cwd           string `json:"cwd"`
	ForegroundCwd string `json:"foreground_cwd"`
	Agent         string `json:"agent"`
	Status        string `json:"agent_status"`
	Session       *struct {
		Kind  string `json:"kind"`
		Value string `json:"value"`
	} `json:"agent_session"`
}

// SessionID is the agent's session id when herdr reports one.
func (a Agent) SessionID() string {
	if a.Session != nil && a.Session.Kind == "id" {
		return a.Session.Value
	}
	return ""
}

// Dir is the agent's working directory.
func (a Agent) Dir() string {
	if a.ForegroundCwd != "" {
		return a.ForegroundCwd
	}
	return a.Cwd
}

// Agents lists the agent panes of the session.
func Agents() ([]Agent, error) {
	out, err := run("agent", "list")
	if err != nil {
		return nil, err
	}
	var res struct {
		Result struct {
			Agents []Agent `json:"agents"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out, &res); err != nil {
		return nil, err
	}
	return res.Result.Agents, nil
}

// Captain finds the firstmate primary: the agent whose working directory is
// the firstmate home itself (crewmates run in their own worktrees).
func Captain(home string) (Agent, bool) {
	agents, err := Agents()
	if err != nil {
		return Agent{}, false
	}
	home = filepath.Clean(home)
	for _, a := range agents {
		if filepath.Clean(a.Cwd) == home || filepath.Clean(a.ForegroundCwd) == home {
			return a, true
		}
	}
	return Agent{}, false
}

// Prompt submits text to an agent pane, followed by Enter.
func Prompt(pane, text string) error {
	_, err := run("agent", "prompt", pane, text)
	return err
}

// SplitBelow opens a shell pane under target and returns its pane id.
func SplitBelow(target, cwd string) (string, error) {
	out, err := run("pane", "split", target, "--direction", "down", "--ratio", "0.6", "--cwd", cwd, "--focus")
	if err != nil {
		return "", err
	}
	var res struct {
		Result struct {
			Pane struct {
				PaneID string `json:"pane_id"`
			} `json:"pane"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out, &res); err != nil {
		return "", err
	}
	if res.Result.Pane.PaneID == "" {
		return "", fmt.Errorf("herdr pane split: no pane id in response")
	}
	return res.Result.Pane.PaneID, nil
}

// Type writes text into a pane WITHOUT pressing Enter.
func Type(pane, text string) error {
	_, err := run("pane", "send-text", pane, text)
	return err
}

// Read returns the recent output of a pane.
func Read(pane string, lines int) (string, error) {
	out, err := run("pane", "read", pane, "--source", "recent-unwrapped", "--lines", fmt.Sprint(lines))
	if err != nil {
		return "", err
	}
	// The CLI answers either raw text or a JSON envelope depending on version.
	var res struct {
		Result struct {
			Text string `json:"text"`
		} `json:"result"`
	}
	if json.Unmarshal(out, &res) == nil && res.Result.Text != "" {
		return res.Result.Text, nil
	}
	return string(out), nil
}

// OpenPopup opens one of the plugin's manifest panes as a popup.
func OpenPopup(plugin, entrypoint string) error {
	_, err := run("plugin", "pane", "open", "--plugin", plugin, "--entrypoint", entrypoint, "--focus")
	return err
}

// Notify shows a toast.
func Notify(title, body string) error {
	_, err := run("notification", "show", title, "--body", body, "--sound", "none")
	return err
}
