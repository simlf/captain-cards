package cards

import (
	"strings"

	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/glamour/styles"
	"github.com/simlf/captain-cards/internal/theme"
)

// renderMarkdown renders s for a terminal w columns wide on the paper
// background. It never queries the terminal. On any failure it returns the
// raw text wrapped to w.
func renderMarkdown(s string, w int) []string {
	st := styles.LightStyleConfig
	paper, ink := string(theme.Paper), string(theme.Ink)
	st.Document.BackgroundColor, st.Document.Color = &paper, &ink
	zero := uint(0)
	st.Document.Margin = &zero
	r, err := glamour.NewTermRenderer(glamour.WithStyles(st), glamour.WithWordWrap(w))
	if err == nil {
		var out string
		if out, err = r.Render(s); err == nil {
			return strings.Split(strings.Trim(out, "\n"), "\n")
		}
	}
	return wrapLines(s, w)
}
