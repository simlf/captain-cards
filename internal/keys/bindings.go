// Package keys teaches herdr's shortcuts: a cheat sheet built from the live
// defaults plus your config.toml, a flashcard quiz, and a daily tip toast.
package keys

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
)

// Binding is one action and the keys that trigger it.
type Binding struct {
	Action string
	Label  string
	Keys   []string
	Group  string
}

var defaultLine = regexp.MustCompile(`^#\s*([a-z_]+)\s*=\s*"([^"]*)"`)

// notActions are field names that appear in herdr's commented examples and
// prose, not bindable actions.
var notActions = map[string]bool{"type": true, "key": true, "command": true, "width": true,
	"height": true, "description": true, "tabs": true, "workspaces": true, "agents": true}

// Load builds the bindings from `herdr --default-config` and the user's
// config.toml. It returns the prefix key too.
func Load() ([]Binding, string, error) {
	bin := os.Getenv("HERDR_BIN_PATH")
	if bin == "" {
		bin = "herdr"
	}
	out, err := exec.Command(bin, "--default-config").Output()
	if err != nil {
		return nil, "", err
	}
	defaults, prefix := ParseDefaults(string(out))
	user, userPrefix, commands, err := parseUser(configPath())
	if err != nil {
		return nil, "", err
	}
	if userPrefix != "" {
		prefix = userPrefix
	}
	if prefix == "" {
		prefix = "ctrl+b"
	}
	return Merge(defaults, user, commands), prefix, nil
}

func configPath() string {
	if p := os.Getenv("HERDR_CONFIG_PATH"); p != "" {
		return p
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "herdr", "config.toml")
}

// ParseDefaults reads the commented defaults of the [keys] section.
func ParseDefaults(text string) (map[string][]string, string) {
	out := map[string][]string{}
	prefix := ""
	in := false
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[") {
			in = line == "[keys]"
			continue
		}
		// a commented example table ("# [[keys.command]]") ends the action list
		if strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(line, "#")), "[") {
			in = false
			continue
		}
		if !in {
			continue
		}
		m := defaultLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		if m[1] == "prefix" {
			prefix = m[2]
			continue
		}
		if m[2] != "" && !notActions[m[1]] {
			out[m[1]] = []string{m[2]}
		}
	}
	return out, prefix
}

type command struct {
	Key         any    `toml:"key"`
	Description string `toml:"description"`
	Command     string `toml:"command"`
}

func parseUser(path string) (map[string][]string, string, []command, error) {
	var cfg struct {
		Keys map[string]any `toml:"keys"`
	}
	if _, err := toml.DecodeFile(path, &cfg); err != nil {
		if os.IsNotExist(err) {
			return nil, "", nil, nil
		}
		return nil, "", nil, err
	}
	user := map[string][]string{}
	prefix := ""
	var cmds []command
	for k, v := range cfg.Keys {
		switch k {
		case "prefix":
			prefix, _ = v.(string)
		case "command":
			list, _ := v.([]map[string]any)
			for _, c := range list {
				cmd := command{Key: c["key"]}
				cmd.Description, _ = c["description"].(string)
				cmd.Command, _ = c["command"].(string)
				cmds = append(cmds, cmd)
			}
		case "indexed":
		default:
			if ks := strList(v); ks != nil {
				user[k] = ks
			}
		}
	}
	return user, prefix, cmds, nil
}

func strList(v any) []string {
	switch t := v.(type) {
	case string:
		if t == "" {
			return []string{}
		}
		return []string{t}
	case []any:
		var out []string
		for _, x := range t {
			if s, ok := x.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// Merge applies user overrides on the defaults and adds custom commands.
func Merge(defaults, user map[string][]string, cmds []command) []Binding {
	all := map[string][]string{}
	for k, v := range defaults {
		all[k] = v
	}
	for k, v := range user {
		all[k] = v // an empty list unbinds the action
	}
	// A custom command bound to a key wins over the built-in action on it.
	taken := map[string]bool{}
	for _, c := range cmds {
		for _, k := range strList(c.Key) {
			taken[k] = true
		}
	}
	for action, ks := range all {
		var kept []string
		for _, k := range ks {
			if !taken[k] {
				kept = append(kept, k)
			}
		}
		all[action] = kept
	}
	var out []Binding
	for action, ks := range all {
		if len(ks) == 0 {
			continue
		}
		out = append(out, Binding{Action: action, Label: humanize(action), Keys: ks, Group: group(action)})
	}
	for _, c := range cmds {
		ks := strList(c.Key)
		if len(ks) == 0 {
			continue
		}
		label := c.Description
		if label == "" {
			label = c.Command
		}
		out = append(out, Binding{Action: "command:" + ks[0], Label: label, Keys: ks, Group: "Your commands"})
	}
	sort.Slice(out, func(i, j int) bool {
		if gi, gj := groupRank(out[i].Group), groupRank(out[j].Group); gi != gj {
			return gi < gj
		}
		return out[i].Label < out[j].Label
	})
	return out
}

var groups = []string{"Panes", "Tabs", "Workspaces", "Agents", "Your commands", "Navigate mode", "General"}

func groupRank(g string) int {
	for i, x := range groups {
		if x == g {
			return i
		}
	}
	return len(groups)
}

func group(action string) string {
	switch {
	case strings.HasPrefix(action, "navigate_"):
		return "Navigate mode"
	case strings.Contains(action, "pane") || action == "zoom" || strings.HasPrefix(action, "split_") ||
		strings.HasPrefix(action, "resize") || action == "edit_scrollback":
		return "Panes"
	case strings.Contains(action, "tab"):
		return "Tabs"
	case strings.Contains(action, "workspace") || strings.Contains(action, "worktree"):
		return "Workspaces"
	case strings.Contains(action, "agent"):
		return "Agents"
	}
	return "General"
}

func humanize(action string) string {
	switch action {
	case "split_vertical":
		return "split pane side by side"
	case "split_horizontal":
		return "split pane top and bottom"
	case "zoom":
		return "zoom pane (full screen toggle)"
	case "goto":
		return "go to (jump anywhere)"
	}
	return strings.ReplaceAll(action, "_", " ")
}

// Pretty shows a key with the prefix spelled out: "prefix+h" -> "ctrl+b h".
func Pretty(key, prefix string) string {
	if rest, ok := strings.CutPrefix(key, "prefix+"); ok {
		return prefix + " " + rest
	}
	return key
}
