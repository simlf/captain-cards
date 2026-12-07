package cards

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/simlf/captain-cards/internal/theme"
)

// actKind is what a click on a screen region does.
type actKind int

const (
	actNone   actKind = iota
	actTab            // n is the tab
	actSelect         // id is the card
	actPick           // id is the card, n the option
	actWrite          // id is the card
	actRun            // id is the card, n=1 means run again
	actCopy           // id is the card
	actAttach         // id is the card
	actOpenPR         // id is the card, n the link
	actSend
	actClose
	actHelp
	actKeys
)

// action is what a hit region triggers. It maps onto the same methods the
// keys call, so mouse and keyboard cannot drift apart.
type action struct {
	kind actKind
	id   string
	n    int
}

// span is a clickable rectangle on one screen row: columns x0 to x1 (exclusive).
type span struct {
	y, x0, x1 int
	act       action
}

// block is a stack of already styled lines plus the clickable spans on them
// and the line range the cursor sits on (so a viewport can scroll to it).
type block struct {
	lines      []string
	spans      []span
	sel0, sel1 int
}

func (b *block) add(s string) int {
	b.lines = append(b.lines, s)
	return len(b.lines) - 1
}

// addAct adds a line that is clickable over its whole width.
func (b *block) addAct(s string, a action) int {
	y := b.add(s)
	b.spans = append(b.spans, span{y: y, x0: 0, x1: lipgloss.Width(s), act: a})
	return y
}

// addChips adds rows of clickable chips, wrapping when a row is full.
func (b *block) addChips(chips []chip, w int, gap string) {
	rowW, row, y := 0, "", -1
	flush := func() {
		if row != "" {
			b.add(row)
		}
		row, rowW, y = "", 0, -1
	}
	for _, c := range chips {
		text := c.render(w)
		cw := lipgloss.Width(text)
		if rowW > 0 && rowW+lipgloss.Width(gap)+cw > w {
			flush()
		}
		if y < 0 {
			y = len(b.lines)
		}
		if rowW > 0 {
			row += gap
			rowW += lipgloss.Width(gap)
		}
		if c.act.kind != actNone {
			b.spans = append(b.spans, span{y: y, x0: rowW, x1: rowW + cw, act: c.act})
		}
		row += text
		rowW += cw
	}
	flush()
}

// append adds o below b.
func (b *block) append(o block) {
	off := len(b.lines)
	b.lines = append(b.lines, o.lines...)
	for _, s := range o.spans {
		s.y += off
		b.spans = append(b.spans, s)
	}
}

// boxed draws a rounded border around the block. outer is the total width;
// content lines must already fit outer-4 columns.
func (b block) boxed(border lipgloss.Color, outer int) block {
	out := block{sel0: b.sel0 + 1, sel1: b.sel1 + 1}
	rendered := theme.Box(border, outer-2).Render(strings.Join(b.lines, "\n"))
	out.lines = strings.Split(rendered, "\n")
	for _, s := range b.spans {
		s.y++
		s.x0 += 2
		s.x1 += 2
		out.spans = append(out.spans, s)
	}
	return out
}

// chip is a small button. short is used when the long text does not fit.
type chip struct {
	text, short string
	st          lipgloss.Style
	act         action
}

func (c chip) render(w int) string {
	t := " " + c.text + " "
	if c.short != "" && lipgloss.Width(t) > w {
		t = " " + c.short + " "
	}
	return c.st.Render(t)
}

// wrapLines word-wraps s to w columns, hard-breaking words longer than w. No
// text is ever dropped.
func wrapLines(s string, w int) []string {
	if w < 4 {
		w = 4
	}
	s = strings.ReplaceAll(s, "\r", "")
	var out []string
	for _, l := range strings.Split(lipgloss.NewStyle().Width(w).Render(s), "\n") {
		out = append(out, strings.TrimRight(l, " "))
	}
	return out
}

// hang wraps s so the first line starts with first and the next ones are
// indented under it.
func hang(first, s string, w int) []string {
	fw := lipgloss.Width(first)
	lines := wrapLines(s, w-fw)
	pad := strings.Repeat(" ", fw)
	for i, l := range lines {
		if i == 0 {
			lines[i] = first + l
		} else {
			lines[i] = pad + l
		}
	}
	return lines
}

// fitTo pads a styled line to w columns with the paper background, or cuts it
// when it is too wide (the layout is meant never to hit that).
func fitTo(line string, w int) string {
	lw := lipgloss.Width(line)
	switch {
	case lw > w:
		return ansi.Truncate(line, w, "")
	case lw < w:
		return line + theme.On(theme.Ink, theme.Paper).Render(strings.Repeat(" ", w-lw))
	}
	return line
}

// viewport cuts the part of b that is visible in a w-by-h area whose top-left
// corner is at (x, y), registers the visible clickable spans in absolute
// coordinates, and draws a scrollbar in the last column. The block must be
// built for width w-1. follow scrolls so the cursor lines stay visible.
func (m *model) viewport(b block, x, y, w, h int, off *int, follow bool) []string {
	total := len(b.lines)
	if follow {
		switch {
		case b.sel1-b.sel0+1 >= h || b.sel0 < *off:
			*off = b.sel0
		case b.sel1 >= *off+h:
			*off = b.sel1 - h + 1
		}
	}
	*off = max(0, min(*off, total-h))
	lines := make([]string, h)
	for i := range lines {
		line := ""
		if *off+i < total {
			line = b.lines[*off+i]
		}
		lines[i] = fitTo(line, w-1) + m.scrollCell(i, h, total, *off)
	}
	for _, s := range b.spans {
		if s.y < *off || s.y >= *off+h {
			continue
		}
		m.hits = append(m.hits, span{y: y + s.y - *off, x0: x + s.x0, x1: x + min(s.x1, w-1), act: s.act})
	}
	return lines
}

// scrollCell is the scrollbar character on row i.
func (m *model) scrollCell(i, h, total, off int) string {
	paper := theme.On(theme.Line, theme.Paper)
	if total <= h {
		return paper.Render(" ")
	}
	thumb := max(1, h*h/total)
	top := 0
	if total > h {
		top = off * (h - thumb) / (total - h)
	}
	if i >= top && i < top+thumb {
		return theme.On(theme.Muted, theme.Paper).Render("█")
	}
	return paper.Render("░")
}
