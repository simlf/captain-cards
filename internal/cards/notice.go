package cards

import tea "github.com/charmbracelet/bubbletea"

type notice string

// Notice keeps the popup open on a message until the captain presses a key.
func Notice(msg string) error {
	_, err := tea.NewProgram(notice(msg), tea.WithAltScreen()).Run()
	return err
}

func (n notice) Init() tea.Cmd { return nil }

func (n notice) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(tea.KeyMsg); ok {
		return n, tea.Quit
	}
	return n, nil
}

func (n notice) View() string { return "\n  " + string(n) + "\n\n  any key closes\n" }
