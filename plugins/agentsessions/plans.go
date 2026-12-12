package agentsessions

import (
	"slices"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/plugins/agentplans"
)

func worksOnDocument(session Session, row agentplans.Row) bool {
	return session.Repository == row.Repository && slices.Contains(session.Documents, row.Doc.File)
}

func planColumn(provider Provider) plugin.Column {
	return sessionColumn(provider, agentplans.StatusColumn, matchRows(worksOnDocument))
}

func planMessageAction(provider Provider) plugin.Action {
	return messageAction(provider, func(row plugin.Row) string {
		return row.(agentplans.Row).MessagePrefill()
	})
}
