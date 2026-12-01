package keys

import (
	"fmt"
	"io"
	"math/rand"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/simlf/captain-cards/internal/herdr"
	"github.com/simlf/captain-cards/internal/state"
	"github.com/simlf/captain-cards/internal/theme"
)

const progressFile = "keys.json"

// maxBox is the Leitner box at which a shortcut counts as learned.
const maxBox = 4

// Progress is the flashcard memory: one Leitner box per action.
type Progress struct {
	Box     map[string]int `json:"box"`
	LastTip string         `json:"last_tip"` // YYYY-MM-DD
}

func loadProgress() *Progress {
	p := &Progress{}
	_ = state.Load(progressFile, p)
	if p.Box == nil {
		p.Box = map[string]int{}
	}
	return p
}

// pick returns a binding from the lowest box, random among ties.
func pick(bs []Binding, p *Progress, skip string) Binding {
	low := maxBox + 1
	var cands []Binding
	for _, b := range bs {
		if b.Action == skip && len(bs) > 1 {
			continue
		}
		switch box := p.Box[b.Action]; {
		case box < low:
			low, cands = box, []Binding{b}
		case box == low:
			cands = append(cands, b)
		}
	}
	return cands[rand.Intn(len(cands))]
}

// Tip shows one herdr shortcut as a toast, at most once a day unless forced.
func Tip(force bool) error {
	p := loadProgress()
	today := time.Now().Format("2006-01-02")
	if !force && p.LastTip == today {
		return nil
	}
	bs, prefix, err := Load()
	if err != nil || len(bs) == 0 {
		return err
	}
	b := pick(bs, p, "")
	var ks []string
	for _, k := range b.Keys {
		ks = append(ks, Pretty(k, prefix))
	}
	p.LastTip = today
	if err := state.Save(progressFile, p); err != nil {
		return err
	}
	return herdr.Notify("herdr tip", fmt.Sprintf("%s: %s  (prefix+t to practise)", b.Label, strings.Join(ks, " or ")))
}

// Print writes the cheat sheet as plain text.
func Print(w io.Writer) error {
	bs, prefix, err := Load()
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "prefix: %s\n", prefix)
	group := ""
	for _, b := range bs {
		if b.Group != group {
			group = b.Group
			fmt.Fprintf(w, "\n%s\n", strings.ToUpper(group))
		}
		var ks []string
		for _, k := range b.Keys {
			ks = append(ks, Pretty(k, prefix))
		}
		fmt.Fprintf(w, "  %-36s %s\n", b.Label, strings.Join(ks, "  ·  "))
	}
	return nil
}

type trainer struct {
	bs       []Binding
	prefix   string
	p        *Progress
	quiz     bool
	card     Binding
	revealed bool
	filter   []rune
	typing   bool
	scroll   int
	w, h     int
	embedded bool // opened from the cards popup: esc goes back there
}

// Train opens the cheat sheet and quiz.
func Train() error { return train(false) }

// TrainFromCards opens the trainer inside the cards popup; closing it goes
// back to the cards.
func TrainFromCards() error { return train(true) }

func train(embedded bool) error {
	bs, prefix, err := Load()
	if err != nil {
		return err
	}
	t := &trainer{bs: bs, prefix: prefix, p: loadProgress(), embedded: embedded}
	_, err = tea.NewProgram(t, tea.WithAltScreen()).Run()
	_ = state.Save(progressFile, t.p)
	return err
}

func (t *trainer) Init() tea.Cmd { return nil }

func (t *trainer) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		t.w, t.h = msg.Width, msg.Height
	case tea.KeyMsg:
		if t.typing {
			switch msg.Type {
			case tea.KeyEnter, tea.KeyEsc:
				t.typing = false
				if msg.Type == tea.KeyEsc {
					t.filter = nil
				}
			case tea.KeyBackspace:
				if len(t.filter) > 0 {
					t.filter = t.filter[:len(t.filter)-1]
				}
			case tea.KeySpace:
				t.filter = append(t.filter, ' ')
			case tea.KeyRunes:
				t.filter = append(t.filter, msg.Runes...)
			}
			t.scroll = 0
			return t, nil
		}
		k := msg.String()
		if t.quiz {
			switch k {
			case "q", "esc":
				t.quiz = false
			case " ", "enter":
				if !t.revealed {
					t.revealed = true
				}
			case "y":
				if t.revealed {
					if t.p.Box[t.card.Action] < maxBox {
						t.p.Box[t.card.Action]++
					}
					t.next()
				}
			case "n":
				if t.revealed {
					t.p.Box[t.card.Action] = 0
					t.next()
				}
			}
			return t, nil
		}
		switch k {
		case "q", "esc", "ctrl+c":
			return t, tea.Quit
		case "/":
			t.typing = true
		case "j", "down":
			t.scroll++
		case "k", "up":
			if t.scroll > 0 {
				t.scroll--
			}
		case " ":
			t.quiz = true
			t.next()
		}
	}
	return t, nil
}

func (t *trainer) closeHint() string {
	if t.embedded {
		return "esc back to the cards"
	}
	return "esc close"
}

func (t *trainer) next() {
	t.card = pick(t.bs, t.p, t.card.Action)
	t.revealed = false
	_ = state.Save(progressFile, t.p)
}

func (t *trainer) learned() int {
	n := 0
	for _, b := range t.bs {
		if t.p.Box[b.Action] >= maxBox {
			n++
		}
	}
	return n
}

func (t *trainer) View() string {
	if t.w == 0 {
		return ""
	}
	bar := theme.On(theme.Ink, theme.Bar)
	title := "herdr shortcuts"
	if t.quiz {
		title = "herdr shortcuts · quiz"
	}
	head := bar.Width(t.w).Padding(0, 1).Render(
		theme.On(theme.Blue, theme.Bar).Bold(true).Render(title) +
			bar.Foreground(theme.Muted).Render(fmt.Sprintf("   prefix is %s · learned %d/%d", t.prefix, t.learned(), len(t.bs))))
	var body, keys string
	if t.quiz {
		body, keys = t.quizView(), "space reveal · y knew it · n did not · esc back to list"
	} else {
		body, keys = t.listView(t.h-2), "space quiz me · / filter · j/k scroll · "+t.closeHint()
		if t.typing {
			keys = "filter: " + string(t.filter) + "▏  enter keep · esc clear"
		}
	}
	foot := bar.Width(t.w).Padding(0, 1).Foreground(theme.Muted).Render(keys)
	return theme.Fill(lipgloss.JoinVertical(lipgloss.Left, head, body, foot), t.w, t.h)
}

func (t *trainer) listView(h int) string {
	paper := theme.On(theme.Ink, theme.Paper)
	f := strings.ToLower(string(t.filter))
	var lines []string
	group := ""
	labelW := 34
	for _, b := range t.bs {
		var ks []string
		for _, k := range b.Keys {
			ks = append(ks, Pretty(k, t.prefix))
		}
		keyText := strings.Join(ks, "  ·  ")
		if f != "" && !strings.Contains(strings.ToLower(b.Label+" "+keyText), f) {
			continue
		}
		if b.Group != group {
			group = b.Group
			if len(lines) > 0 {
				lines = append(lines, "")
			}
			lines = append(lines, paper.Foreground(theme.Purple).Bold(true).Render(strings.ToUpper(group)))
		}
		mark := paper.Foreground(theme.Line).Render("○ ")
		switch box := t.p.Box[b.Action]; {
		case box >= maxBox:
			mark = paper.Foreground(theme.Green).Render("● ")
		case box > 0:
			mark = paper.Foreground(theme.Orange).Render("◐ ")
		}
		label := b.Label
		if len([]rune(label)) > labelW {
			label = string([]rune(label)[:labelW-1]) + "…"
		}
		lines = append(lines, mark+paper.Width(labelW+2).Render(label)+paper.Foreground(theme.Blue).Bold(true).Render(keyText))
	}
	if t.scroll > len(lines)-h {
		t.scroll = max(0, len(lines)-h)
	}
	end := min(len(lines), t.scroll+h)
	return theme.On(theme.Ink, theme.Paper).Padding(0, 2).Render(strings.Join(lines[t.scroll:end], "\n"))
}

func (t *trainer) quizView() string {
	w := min(t.w-4, 70)
	var b strings.Builder
	b.WriteString(theme.On(theme.Muted, theme.Card).Render(t.card.Group) + "\n\n")
	b.WriteString(theme.On(theme.Ink, theme.Card).Bold(true).Render(t.card.Label) + "\n\n")
	if t.revealed {
		var ks []string
		for _, k := range t.card.Keys {
			ks = append(ks, Pretty(k, t.prefix))
		}
		b.WriteString(theme.On(theme.Blue, theme.Card).Bold(true).Render(strings.Join(ks, "   or   ")))
		b.WriteString("\n\n" + theme.On(theme.Muted, theme.Card).Render("Try it after closing this popup. Did you know it?"))
	} else {
		b.WriteString(theme.On(theme.Muted, theme.Card).Render("Which keys? Say it in your head, then press space."))
	}
	card := theme.Box(theme.Blue, w).Padding(1, 2).Render(b.String())
	return lipgloss.Place(t.w, t.h-2, lipgloss.Center, lipgloss.Center, card,
		lipgloss.WithWhitespaceBackground(theme.Paper))
}
