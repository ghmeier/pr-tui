package agentsessions

import (
	"slices"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/plugins/agentplans"
)

// worksOnDocument is true when the session has mentioned the document while working in a
// checkout of the same repository. The repository is compared by name, because that is all a
// session knows of its checkout, and a file name like plan/2026-11-25-x.md recurs across
// repositories.
func worksOnDocument(session Session, row agentplans.Row) bool {
	return session.Repository == row.Repository && slices.Contains(session.Documents, row.Doc.File)
}

func planColumn(provider Provider) plugin.Column {
	return sessionColumn(provider, agentplans.StatusColumn, func(rows []plugin.Row) map[string]matcher {
		matchers := map[string]matcher{}
		for _, row := range rows {
			if documentRow, isDocument := row.(agentplans.Row); isDocument {
				matchers[row.Key()] = func(session Session) bool { return worksOnDocument(session, documentRow) }
			}
		}
		return matchers
	})
}

func planMessageAction(provider Provider) plugin.Action {
	return messageAction(provider, func(row plugin.Row) string {
		return row.(agentplans.Row).MessagePrefill()
	})
}
