package agentplans

import (
	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/shell"
)

func (settings settings) openInEditor(row Row) plugin.Effect {
	documentCheckout, _ := settings.checkoutNamed(row.Repository)
	command := append(append([]string{}, settings.editor.Command...), row.Path)
	return plugin.Effect{
		Notice: "Opening " + row.Doc.File + " in " + settings.editor.Name + "…",
		Command: func() error {
			_, err := shell.RunUntilExit(command...)
			documentCheckout.forgetDocs()
			return err
		},
	}
}
