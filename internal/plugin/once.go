package plugin

import (
	"errors"
	"fmt"
	"io"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ghmeier/pr-tui/internal/ui"
)

// PrintOnce prints every board, with its summary line and its full table, after the column
// fetches have finished, instead of running the interactive program. A board whose load failed
// but still returned rows is printed with them, and its error is returned after every board.
func (host *Host) PrintOnce(out io.Writer, width int) error {
	model := host.Model()
	model.width = width
	printed := false
	var failures []error
	for index, board := range model.boards {
		if board.spec.Screen != nil {
			continue
		}
		rows, err := board.spec.Load()
		if err != nil {
			if len(model.boards) > 1 {
				err = fmt.Errorf("%s: %w", board.spec.displayTitle(), err)
			}
			if len(rows) == 0 {
				return err
			}
			failures = append(failures, err)
		}
		board.loadGeneration++
		commands := model.finishLoad(index, rows, board.loadGeneration)
		messages := make(chan tea.Msg, len(commands))
		for _, command := range commands {
			go func() { messages <- command() }()
		}
		for range commands {
			model.update(<-messages)
		}

		if len(model.boards) > 1 {
			if printed {
				fmt.Fprintln(out)
			}
			fmt.Fprintln(out, ui.BoldStyle.Render(board.spec.displayTitle()))
		}
		fmt.Fprintln(out, facetSummary(board.facets))
		fmt.Fprintln(out, board.table(width, -1, 0, len(board.visible)))
		printed = true
	}
	return errors.Join(failures...)
}
