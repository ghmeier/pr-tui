package agentsessions

import (
	"slices"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/ui"
)

const columnHeader = "Session"

type matcher func(session Session) bool

type matchedSessions []Session

const sessionMark = "🤖"

func sessionColumn(provider Provider, within string, matchersFor func(rows []plugin.Row) map[string]matcher) plugin.Column {
	return plugin.Column{
		Header:  columnHeader,
		Within:  within,
		Restore: plugin.RestoreValues[matchedSessions],
		Cell: func(_ plugin.Row, data any) []ui.Segment {
			sessions, loaded := data.(matchedSessions)
			if !loaded || len(sessions) == 0 {
				return nil
			}
			return ui.PlainSegments(sessionMark)
		},
		Load: func(rows []plugin.Row) []plugin.Fetch {
			matchers := matchersFor(rows)
			if len(matchers) == 0 {
				return nil
			}
			return []plugin.Fetch{func() (map[string]any, error) { return matchingSessions(provider, matchers) }}
		},
	}
}

func matchRows[Row plugin.Row](works func(Session, Row) bool) func([]plugin.Row) map[string]matcher {
	return func(rows []plugin.Row) map[string]matcher {
		matchers := map[string]matcher{}
		for _, row := range rows {
			if typed, isType := row.(Row); isType {
				matchers[row.Key()] = func(session Session) bool { return works(session, typed) }
			}
		}
		return matchers
	}
}

func matchingSessions(provider Provider, matchers map[string]matcher) (map[string]any, error) {
	sessions, err := provider.Sessions()
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(sessions, func(first, second Session) int { return second.LastActive.Compare(first.LastActive) })
	matched := map[string]any{}
	for key, matches := range matchers {
		var found matchedSessions
		for _, session := range sessions {
			if matches(session) {
				found = append(found, session)
			}
		}
		if len(found) > 0 {
			matched[key] = found
		}
	}
	return matched, nil
}

func statusLabel(session Session) string {
	if session.Status == StatusIdle || session.Status == StatusUnknown {
		return ""
	}
	return string(session.Status)
}
