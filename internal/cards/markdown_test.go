package cards

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestRenderMarkdown(t *testing.T) {
	got := ansi.Strip(strings.Join(renderMarkdown("# Title\n\n**bold** and `code`\n\n- one\n- two", 40), "\n"))
	if strings.Contains(got, "**") || strings.Contains(got, "`") || strings.Contains(got, "- one") {
		t.Fatalf("raw markup left:\n%s", got)
	}
	for _, want := range []string{"Title", "bold", "code", "one", "two"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q:\n%s", want, got)
		}
	}
}
