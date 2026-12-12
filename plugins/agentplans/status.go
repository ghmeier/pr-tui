package agentplans

import (
	"errors"
	"strings"
	"unicode"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/shell"
)

// statusKey changes the status of a document, on the board and on the document screen.
const statusKey = "s"

// chooseStatus asks which of the statuses its type allows the document should have.
func (settings settings) chooseStatus(row Row) plugin.Effect {
	if len(row.Statuses) == 0 {
		return plugin.Effect{Notice: row.Doc.Type + " docs have no statuses to choose from"}
	}
	return plugin.Effect{Choice: &plugin.Choice{
		Question: "Status of " + row.Doc.File,
		Options:  statusOptions(row.Statuses),
		Current:  row.Doc.Status,
		Pick:     func(status string) plugin.Effect { return settings.setStatus(row, status) },
	}}
}

// statusOptions gives each status the first of its letters that no earlier status has taken, so
// a status keeps its key whichever statuses a document type has. A status with no letter left has
// no key and is numbered.
func statusOptions(statuses []string) []plugin.ChoiceOption {
	taken := map[rune]bool{}
	options := make([]plugin.ChoiceOption, len(statuses))
	for index, status := range statuses {
		options[index].Label = status
		for _, letter := range strings.ToLower(status) {
			if unicode.IsLetter(letter) && !taken[letter] {
				taken[letter] = true
				options[index].Key = string(letter)
				break
			}
		}
	}
	return options
}

// setStatus runs apl set in the checkout that holds the document, and reloads the board.
func (settings settings) setStatus(row Row, status string) plugin.Effect {
	if status == row.Doc.Status {
		return plugin.Effect{Notice: row.Doc.File + " already has the status " + status}
	}
	documentCheckout, found := settings.checkoutNamed(row.Repository)
	if !found {
		return plugin.Effect{Notice: "Cannot change the status: " + row.Repository + " is not a configured repository"}
	}
	return plugin.Effect{
		Notice: "Setting " + row.Doc.File + " to " + status + "…",
		Command: func() error {
			_, err := shell.RunIn(documentCheckout.path, "apl", "set", row.Doc.File, "--status", status)
			documentCheckout.forgetDocs()
			if err != nil && strings.Contains(err.Error(), "unknown command") {
				return errors.New("changing a status needs apl " + minimumStatusVersion.String() + " or later")
			}
			return err
		},
		Refresh: true,
	}
}
