package events

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ghmeier/pr-tui/internal/plugin"

	// The driver is pure Go, because releases are built without cgo.
	_ "modernc.org/sqlite"
)

// eventRow is a stored event as a row of the board. The database id makes its key unique, because
// two events can be about the same row at the same moment.
type eventRow struct {
	plugin.Event
	id int64
}

func (row eventRow) Key() string { return strconv.FormatInt(row.id, 10) }

// store keeps events in a SQLite file that several prs processes may share. Its methods block on
// the file, so they are only for background goroutines.
type store struct {
	database *sql.DB
}

const schema = `
CREATE TABLE IF NOT EXISTS events (
	id INTEGER PRIMARY KEY,
	time INTEGER NOT NULL,
	board TEXT NOT NULL,
	row_key TEXT NOT NULL,
	kind TEXT NOT NULL,
	summary TEXT NOT NULL,
	detail TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS events_time ON events (time);
`

// addedColumns are the columns added to the table after it was first made. They are added to every
// database, new or old, that lacks them.
var addedColumns = []string{
	"actor TEXT NOT NULL DEFAULT ''",
	"source_id TEXT NOT NULL DEFAULT ''",
}

// sourceIDIndex keeps an event that a source reports again, such as by two prs processes that
// poll the same feed, from being stored twice. An ID only has to be unique within its board.
// Events without a source ID are never repeats. It is created after the columns are added, because
// an older database lacks the column until then.
const sourceIDIndex = `CREATE UNIQUE INDEX IF NOT EXISTS events_board_source_id ON events (board, source_id) WHERE source_id != ''`

// addMissingColumns adds each column an older database lacks. Another process may add one between
// the check and the ALTER TABLE, so a duplicate column error after a negative check is ignored.
func addMissingColumns(database *sql.DB) error {
	for _, column := range addedColumns {
		name, _, _ := strings.Cut(column, " ")
		var present bool
		if err := database.QueryRow("SELECT EXISTS (SELECT 1 FROM pragma_table_info('events') WHERE name = ?)", name).Scan(&present); err != nil {
			return err
		}
		if present {
			continue
		}
		if _, err := database.Exec("ALTER TABLE events ADD COLUMN " + column); err != nil && !strings.Contains(err.Error(), "duplicate column name") {
			return err
		}
	}
	return nil
}

// prepareSchema creates the table and brings a database made by an older version up to date.
func prepareSchema(database *sql.DB) error {
	if _, err := database.Exec(schema); err != nil {
		return err
	}
	if err := addMissingColumns(database); err != nil {
		return err
	}
	if _, err := database.Exec("DROP INDEX IF EXISTS events_source_id"); err != nil {
		return err
	}
	_, err := database.Exec(sourceIDIndex)
	return err
}

// openStore opens the file, creating it and its directory when they are missing. Write-ahead
// logging and a busy timeout let two processes use the file at once without failing each other.
func openStore(path string) (*store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("cannot create the directory of the events database %s: %w", path, err)
	}
	address := url.URL{Scheme: "file", Path: path, RawQuery: url.Values{"_pragma": {"journal_mode(WAL)", "busy_timeout(5000)"}}.Encode()}
	database, err := sql.Open("sqlite", address.String())
	if err != nil {
		return nil, fmt.Errorf("cannot open the events database %s: %w", path, err)
	}
	if err := prepareSchema(database); err != nil {
		database.Close()
		return nil, fmt.Errorf("cannot open the events database %s: %w", path, err)
	}
	return &store{database: database}, nil
}

// record adds the events in one transaction, in the order given.
func (history *store) record(batch []plugin.Event) error {
	transaction, err := history.database.Begin()
	if err != nil {
		return err
	}
	defer transaction.Rollback()
	insert, err := transaction.Prepare("INSERT OR IGNORE INTO events (time, board, row_key, kind, summary, detail, actor, source_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?)")
	if err != nil {
		return err
	}
	defer insert.Close()
	for _, event := range batch {
		happened := event.Time
		if happened.IsZero() {
			happened = time.Now()
		}
		if _, err := insert.Exec(happened.UnixNano(), event.Board, event.RowKey, event.Kind, event.Summary, event.Detail, event.Actor, event.ID); err != nil {
			return err
		}
	}
	return transaction.Commit()
}

// latest returns the newest events, newest first.
func (history *store) latest(limit int) ([]eventRow, error) {
	return history.search(searchFilter{limit: limit})
}

// searchFilter narrows a search. Every field is optional except the limit.
type searchFilter struct {
	// words must each appear in the summary or the detail; the match ignores case for the letters A to Z only.
	words []string
	board string
	kind  string
	// since is the earliest time to return; zero means no limit.
	since time.Time
	limit int
}

// likeEscaper makes a word match itself literally inside a LIKE pattern.
var likeEscaper = strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)

// search returns the matching events, newest first.
func (history *store) search(filter searchFilter) ([]eventRow, error) {
	var conditions []string
	var arguments []any
	for _, word := range filter.words {
		pattern := "%" + likeEscaper.Replace(word) + "%"
		conditions = append(conditions, `(summary LIKE ? ESCAPE '\' OR detail LIKE ? ESCAPE '\')`)
		arguments = append(arguments, pattern, pattern)
	}
	if filter.board != "" {
		conditions = append(conditions, "board = ?")
		arguments = append(arguments, filter.board)
	}
	if filter.kind != "" {
		conditions = append(conditions, "kind = ?")
		arguments = append(arguments, filter.kind)
	}
	if !filter.since.IsZero() {
		conditions = append(conditions, "time >= ?")
		arguments = append(arguments, filter.since.UnixNano())
	}
	query := "SELECT id, time, board, row_key, kind, summary, detail, actor FROM events"
	if len(conditions) > 0 {
		query += " WHERE " + strings.Join(conditions, " AND ")
	}
	query += " ORDER BY time DESC, id DESC LIMIT ?"
	arguments = append(arguments, filter.limit)

	rows, err := history.database.Query(query, arguments...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	found := []eventRow{}
	for rows.Next() {
		var row eventRow
		var nanoseconds int64
		if err := rows.Scan(&row.id, &nanoseconds, &row.Board, &row.RowKey, &row.Kind, &row.Summary, &row.Detail, &row.Actor); err != nil {
			return nil, err
		}
		row.Time = time.Unix(0, nanoseconds)
		found = append(found, row)
	}
	return found, rows.Err()
}

// prune deletes the events older than the given time.
func (history *store) prune(before time.Time) error {
	_, err := history.database.Exec("DELETE FROM events WHERE time < ?", before.UnixNano())
	return err
}
