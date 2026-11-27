package keys

import "testing"

const defaults = `[ui]
# theme = "x"
[keys]
# prefix = "ctrl+b"
# zoom = "prefix+z"       # legacy alias
# split_vertical = "prefix+v"
# open_worktree = ""    # optional
# edit_scrollback = "prefix+e"
# [[keys.command]]
# key = "prefix+alt+g"
# type = "popup"
[server]
# zoom_should_not = "count"
`

func TestParseDefaults(t *testing.T) {
	d, prefix := ParseDefaults(defaults)
	if prefix != "ctrl+b" {
		t.Fatalf("prefix %q", prefix)
	}
	if len(d) != 3 || d["zoom"][0] != "prefix+z" || d["key"] != nil {
		t.Fatalf("defaults %v", d)
	}
}

func TestMergeOverridesAndCommands(t *testing.T) {
	d, _ := ParseDefaults(defaults)
	user := map[string][]string{"zoom": {"prefix+f", "alt+f"}, "split_vertical": {}}
	bs := Merge(d, user, []command{{Key: "prefix+m", Description: "reply cards"}, {Key: "prefix+e", Description: "nvim"}})
	got := map[string][]string{}
	for _, b := range bs {
		got[b.Label] = b.Keys
	}
	if len(got["zoom pane (full screen toggle)"]) != 2 {
		t.Fatalf("zoom override: %v", got)
	}
	if _, ok := got["split pane side by side"]; ok {
		t.Fatalf("empty list should unbind: %v", got)
	}
	if _, ok := got["edit scrollback"]; ok {
		t.Fatalf("a custom command on prefix+e shadows edit scrollback: %v", got)
	}
	if got["reply cards"][0] != "prefix+m" {
		t.Fatalf("custom command: %v", got)
	}
	if Pretty("prefix+f", "ctrl+b") != "ctrl+b f" || Pretty("alt+f", "ctrl+b") != "alt+f" {
		t.Fatal("pretty")
	}
}
