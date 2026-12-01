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
		return out, fmt.Errorf("herdr %s: %s", strings.Join(args[:min(2, len(args))], " "), msg)
	}
	return out, nil
}

// Agent is the part of herdr's agent list the plugin needs.
type Agent struct {
	PaneID        string `json:"pane_id"`
	WorkspaceID   string `json:"workspace_id"`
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

// NotifyAttention shows a toast with herdr's needs-attention sound.
func NotifyAttention(title, body string) error {
	_, err := run("notification", "show", title, "--body", body, "--sound", "request")
	return err
}

// MetaSource tags everything captain-cards reports as pane or workspace
// metadata, so it never clashes with another reporter.
const MetaSource = "captain-cards"

// metaTTLms keeps a stale badge from living forever when the plugin stops
// running; every settle event refreshes it. 24h is the longest herdr allows.
const metaTTLms = "86400000"

// WaitingArgs builds the `pane report-metadata` argv that shows label on an
// agent pane, or clears it when label is empty. agent is the pane's detected
// agent name ("claude"): herdr only applies the display name and state labels
// while it matches, so a different agent in the pane is never relabelled.
func WaitingArgs(pane, agent, label string) []string {
	args := []string{"pane", "report-metadata", pane, "--source", MetaSource}
	if label == "" {
		return append(args, "--clear-display-agent", "--clear-state-labels", "--clear-token", "waiting")
	}
	if agent != "" {
		args = append(args, "--agent", agent)
	}
	name := "firstmate"
	if agent != "" {
		name = agent
	}
	return append(args,
		"--display-agent", name+" · "+label,
		"--state-label", "idle="+label+" waiting",
		"--state-label", "done="+label+" waiting",
		"--token", "waiting="+label,
		"--ttl-ms", metaTTLms)
}

// WorkspaceArgs builds the `workspace report-metadata` argv for the Space row
// token $waiting (rendered only when the captain's sidebar layout lists it).
func WorkspaceArgs(workspace, label string) []string {
	args := []string{"workspace", "report-metadata", workspace, "--source", MetaSource}
	if label == "" {
		return append(args, "--clear-token", "waiting")
	}
	return append(args, "--token", "waiting="+label, "--ttl-ms", metaTTLms)
}

// SetWaiting shows (or clears, when label is empty) the waiting count on the
// captain's pane and workspace: the durable surface herdr offers plugins.
func SetWaiting(pane, agent, workspace, label string) error {
	_, err := run(WaitingArgs(pane, agent, label)...)
	if workspace != "" {
		if _, werr := run(WorkspaceArgs(workspace, label)...); err == nil {
			err = werr
		}
	}
	return err
}
