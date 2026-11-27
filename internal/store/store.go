// Package store remembers which titles pickarr has already dealt with, either
// because they were recommended or because they were in the library, so that
// they are not recommended again. It also keeps the recommendations
// themselves and what was decided about them, and the settings.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/rrvieira/pickarr/internal/media"
	"github.com/rrvieira/pickarr/internal/settings"

	_ "modernc.org/sqlite" // Registers the "sqlite" database/sql driver.
)

// migrations bring the schema up to date: migration i takes a database from
// version i, as recorded in its user_version, to version i+1. Once released,
// a migration must never change: add another one instead.
var migrations = [][]string{
	{`CREATE TABLE IF NOT EXISTS known_titles (
	imdb_id    TEXT PRIMARY KEY,
	kind       TEXT NOT NULL,
	created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
)`},
	{
		// Recommendations tables older than migrations were never released:
		// any is replaced.
		`DROP TABLE IF EXISTS recommendations`,
		// Recommendations as they stood when last recommended. genres and
		// cast_members hold JSON arrays, streaming a JSON media.Streaming;
		// made_by is the studio of a movie or the network of a TV show. The
		// previous_ columns tell how a title stood when recommended before
		// being delayed, if it was.
		`CREATE TABLE recommendations (
	imdb_id                   TEXT PRIMARY KEY,
	kind                      TEXT NOT NULL,
	status                    TEXT NOT NULL,
	name                      TEXT NOT NULL,
	year                      INTEGER NOT NULL,
	overview                  TEXT NOT NULL,
	poster_url                TEXT NOT NULL,
	genres                    TEXT NOT NULL,
	made_by                   TEXT NOT NULL,
	link                      TEXT NOT NULL,
	rating                    REAL NOT NULL,
	votes                     INTEGER NOT NULL,
	rank                      INTEGER NOT NULL,
	language                  TEXT NOT NULL,
	cast_members              TEXT NOT NULL,
	streaming                 TEXT,
	previous_rating           REAL,
	previous_votes            INTEGER,
	previously_recommended_at TIMESTAMP,
	library_url               TEXT NOT NULL DEFAULT '',
	recommended_at            TIMESTAMP NOT NULL,
	updated_at                TIMESTAMP NOT NULL
)`,
	},
	{
		// The settings, as a JSON settings.Settings, in a single row.
		`CREATE TABLE settings (
	id         INTEGER PRIMARY KEY CHECK (id = 1),
	value      TEXT NOT NULL,
	updated_at TIMESTAMP NOT NULL
)`,
	},
}

// Store is a SQLite backed set of IMDb IDs, along with the recommendations
// of some of them.
type Store struct {
	db  *sql.DB
	now func() time.Time
}

// Open opens, creating it if needed, the SQLite database at path.
func Open(ctx context.Context, path string) (*Store, error) {
	// The settings hold credentials: a new database is made readable by its
	// owner only, and SQLite gives its -wal and -shm files the same mode. If
	// this fails, opening the database below reports why.
	if f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600); err == nil {
		_ = f.Close() // Nothing was written.
	}

	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, fmt.Errorf("store: opening %s: %w", path, err)
	}
	// SQLite allows one writer at a time; a single connection avoids
	// SQLITE_BUSY errors altogether.
	db.SetMaxOpenConns(1)

	if err := migrate(ctx, db); err != nil {
		return nil, errors.Join(fmt.Errorf("store: initializing %s: %w", path, err), db.Close())
	}
	return &Store{db: db, now: time.Now}, nil
}

// migrate runs the migrations db has not run yet, each in a transaction.
func migrate(ctx context.Context, db *sql.DB) error {
	var version int
	if err := db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	for ; version < len(migrations); version++ {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		// PRAGMA statements take no parameters.
		for _, stmt := range append(migrations[version], fmt.Sprintf(`PRAGMA user_version = %d`, version+1)) {
			if _, err := tx.ExecContext(ctx, stmt); err != nil {
				return errors.Join(fmt.Errorf("migrating to version %d: %w", version+1, err), tx.Rollback())
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// Close closes the database.
func (s *Store) Close() error {
	return s.db.Close()
}

// Add records the given IMDb IDs. IDs that are already known are left as
// they are.
func (s *Store) Add(ctx context.Context, kind media.Kind, imdbIDs ...string) error {
	if len(imdbIDs) == 0 {
		return nil
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		return addKnown(ctx, tx, kind, imdbIDs)
	})
}

// Known returns which of the given IMDb IDs have been recorded.
func (s *Store) Known(ctx context.Context, imdbIDs []string) (map[string]bool, error) {
	known := make(map[string]bool)
	if len(imdbIDs) == 0 {
		return known, nil
	}

	in, args := inList(imdbIDs)
	rows, err := s.db.QueryContext(ctx, `SELECT imdb_id FROM known_titles WHERE imdb_id IN (`+in+`)`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("store: %w", err)
		}
		known[id] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	return known, nil
}

// SaveRecommendations records recs with the given status, as they stand now,
// in place of any earlier recommendation of the same titles. Their IMDb IDs
// are recorded too.
func (s *Store) SaveRecommendations(ctx context.Context, kind media.Kind, status media.Status, recs []media.Recommendation) error {
	if len(recs) == 0 {
		return nil
	}

	now := s.now().UTC()
	return s.inTx(ctx, func(tx *sql.Tx) error {
		ids := make([]string, len(recs))
		for i, r := range recs {
			ids[i] = r.IMDbID
		}
		if err := addKnown(ctx, tx, kind, ids); err != nil {
			return err
		}

		stmt, err := tx.PrepareContext(ctx, `INSERT OR REPLACE INTO recommendations (
	imdb_id, kind, status, name, year, overview, poster_url, genres, made_by,
	link, rating, votes, rank, language, cast_members, streaming,
	previous_rating, previous_votes, previously_recommended_at, recommended_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
		if err != nil {
			return fmt.Errorf("store: %w", err)
		}
		defer stmt.Close()

		for _, r := range recs {
			var (
				streaming  sql.NullString
				prevRating sql.NullFloat64
				prevVotes  sql.NullInt64
				prevAt     sql.NullTime
			)
			if r.Streaming != nil {
				b, err := json.Marshal(r.Streaming)
				if err != nil {
					return fmt.Errorf("store: saving %s: %w", r.IMDbID, err)
				}
				streaming = sql.NullString{String: string(b), Valid: true}
			}
			if d := r.Delayed; d != nil {
				prevRating = sql.NullFloat64{Float64: d.Rating, Valid: true}
				prevVotes = sql.NullInt64{Int64: int64(d.Votes), Valid: true}
				prevAt = sql.NullTime{Time: d.RecommendedAt.UTC(), Valid: true}
			}
			if _, err := stmt.ExecContext(ctx,
				r.IMDbID, kind.String(), string(status), r.Name, r.Year, r.Overview, r.PosterURL, jsonArray(r.Genres), r.From,
				r.Link, r.Rating, r.Votes, r.Rank, r.Language, jsonArray(r.Cast), streaming,
				prevRating, prevVotes, prevAt, now, now,
			); err != nil {
				return fmt.Errorf("store: saving %s: %w", r.IMDbID, err)
			}
		}
		return nil
	})
}

// Recommendations returns every recommendation, most recently recommended
// first.
func (s *Store) Recommendations(ctx context.Context) ([]media.SavedRecommendation, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+recommendationColumns+` FROM recommendations ORDER BY recommended_at DESC, imdb_id`)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	defer rows.Close()

	recs := []media.SavedRecommendation{}
	for rows.Next() {
		r, err := scanRecommendation(rows)
		if err != nil {
			return nil, err
		}
		recs = append(recs, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	return recs, nil
}

// Recommendation returns the recommendation of the title with the given IMDb
// ID. It reports false when the title was never recommended.
func (s *Store) Recommendation(ctx context.Context, imdbID string) (media.SavedRecommendation, bool, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+recommendationColumns+` FROM recommendations WHERE imdb_id = ?`, imdbID)
	r, err := scanRecommendation(row)
	if errors.Is(err, sql.ErrNoRows) {
		return media.SavedRecommendation{}, false, nil
	}
	if err != nil {
		return media.SavedRecommendation{}, false, err
	}
	return r, true, nil
}

// CountPending returns how many recommendations are awaiting a decision.
func (s *Store) CountPending(ctx context.Context) (int, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM recommendations WHERE status = ?`, string(media.StatusSent)).Scan(&n); err != nil {
		return 0, fmt.Errorf("store: %w", err)
	}
	return n, nil
}

// Delayed returns, for the delayed recommendations among the given IMDb IDs,
// how they stood when last recommended.
func (s *Store) Delayed(ctx context.Context, imdbIDs []string) (map[string]media.Delayed, error) {
	delayed := make(map[string]media.Delayed)
	if len(imdbIDs) == 0 {
		return delayed, nil
	}

	in, args := inList(imdbIDs)
	rows, err := s.db.QueryContext(ctx,
		`SELECT imdb_id, rating, votes, recommended_at FROM recommendations WHERE status = ? AND imdb_id IN (`+in+`)`,
		append([]any{string(media.StatusDelayed)}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			id string
			d  media.Delayed
		)
		if err := rows.Scan(&id, &d.Rating, &d.Votes, &d.RecommendedAt); err != nil {
			return nil, fmt.Errorf("store: %w", err)
		}
		delayed[id] = d
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	return delayed, nil
}

// Delay puts off the decision on the recommendation of the title with the
// given IMDb ID. It reports false, changing nothing, when no recommendation of
// that title is awaiting a decision.
func (s *Store) Delay(ctx context.Context, imdbID string) (bool, error) {
	return s.setStatus(ctx, imdbID, media.StatusDelayed, media.StatusSent, media.StatusDelayed)
}

// Dismiss turns down the recommendation of the title with the given IMDb ID,
// whether it is awaiting a decision or delayed. It reports false, changing
// nothing, when it is neither.
func (s *Store) Dismiss(ctx context.Context, imdbID string) (bool, error) {
	return s.setStatus(ctx, imdbID, media.StatusDismissed, media.StatusSent, media.StatusDelayed)
}

// MarkAdded records that the title with the given IMDb ID was added to its
// library, where its page is libraryURL. It does nothing when the title was
// never recommended.
func (s *Store) MarkAdded(ctx context.Context, imdbID, libraryURL string) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE recommendations SET status = ?, library_url = ?, updated_at = ? WHERE imdb_id = ?`,
		string(media.StatusAdded), libraryURL, s.now().UTC(), imdbID,
	); err != nil {
		return fmt.Errorf("store: marking %s as added: %w", imdbID, err)
	}
	return nil
}

// UpdateStreaming replaces where the recommended title with the given IMDb ID
// can be streamed. The recommendation is otherwise left as it is, its
// updated_at included, since what was decided about it did not change. It
// reports false when the title was never recommended.
func (s *Store) UpdateStreaming(ctx context.Context, imdbID string, streaming *media.Streaming) (bool, error) {
	b, err := json.Marshal(streaming)
	if err != nil {
		return false, fmt.Errorf("store: updating streaming services of %s: %w", imdbID, err)
	}
	res, err := s.db.ExecContext(ctx, `UPDATE recommendations SET streaming = ? WHERE imdb_id = ?`, string(b), imdbID)
	if err != nil {
		return false, fmt.Errorf("store: updating streaming services of %s: %w", imdbID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: updating streaming services of %s: %w", imdbID, err)
	}
	return n > 0, nil
}

// Settings returns the settings saved last. A field that the version of
// pickarr that saved them did not have yet takes its default. It reports false
// when no settings were ever saved.
func (s *Store) Settings(ctx context.Context) (settings.Settings, bool, error) {
	var value string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE id = 1`).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return settings.Settings{}, false, nil
	}
	if err != nil {
		return settings.Settings{}, false, fmt.Errorf("store: loading settings: %w", err)
	}
	st := settings.Defaults()
	if err := json.Unmarshal([]byte(value), &st); err != nil {
		return settings.Settings{}, false, fmt.Errorf("store: decoding settings: %w", err)
	}
	return st, true, nil
}

// SaveSettings saves st in place of the settings saved before.
func (s *Store) SaveSettings(ctx context.Context, st settings.Settings) error {
	b, err := json.Marshal(st)
	if err != nil {
		return fmt.Errorf("store: saving settings: %w", err)
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO settings (id, value, updated_at) VALUES (1, ?, ?)
ON CONFLICT (id) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		string(b), s.now().UTC(),
	); err != nil {
		return fmt.Errorf("store: saving settings: %w", err)
	}
	return nil
}

// setStatus changes the status of the recommendation of the given title to
// status, provided it is one of from. It reports whether it did.
func (s *Store) setStatus(ctx context.Context, imdbID string, status media.Status, from ...media.Status) (bool, error) {
	args := []any{string(status), s.now().UTC(), imdbID}
	for _, f := range from {
		args = append(args, string(f))
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE recommendations SET status = ?, updated_at = ? WHERE imdb_id = ? AND status IN (`+strings.Repeat("?,", len(from)-1)+`?)`,
		args...)
	if err != nil {
		return false, fmt.Errorf("store: marking %s as %s: %w", imdbID, status, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: marking %s as %s: %w", imdbID, status, err)
	}
	return n > 0, nil
}

const recommendationColumns = `imdb_id, kind, status, name, year, overview, poster_url, genres, made_by,
	link, rating, votes, rank, language, cast_members, streaming,
	previous_rating, previous_votes, previously_recommended_at, library_url, recommended_at, updated_at`

// scanRecommendation reads the recommendationColumns of a row.
func scanRecommendation(row interface{ Scan(...any) error }) (media.SavedRecommendation, error) {
	var (
		r                 media.SavedRecommendation
		kind, status      string
		genres, cast      string
		streaming         sql.NullString
		prevRating        sql.NullFloat64
		prevVotes         sql.NullInt64
		prevRecommendedAt sql.NullTime
	)
	if err := row.Scan(
		&r.IMDbID, &kind, &status, &r.Name, &r.Year, &r.Overview, &r.PosterURL, &genres, &r.From,
		&r.Link, &r.Rating, &r.Votes, &r.Rank, &r.Language, &cast, &streaming,
		&prevRating, &prevVotes, &prevRecommendedAt, &r.LibraryURL, &r.RecommendedAt, &r.UpdatedAt,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return r, err
		}
		return r, fmt.Errorf("store: %w", err)
	}

	var err error
	if r.Kind, err = media.ParseKind(kind); err != nil {
		return r, fmt.Errorf("store: %s: %w", r.IMDbID, err)
	}
	r.Status = media.Status(status)
	if err := json.Unmarshal([]byte(genres), &r.Genres); err != nil {
		return r, fmt.Errorf("store: %s: decoding genres: %w", r.IMDbID, err)
	}
	if err := json.Unmarshal([]byte(cast), &r.Cast); err != nil {
		return r, fmt.Errorf("store: %s: decoding cast: %w", r.IMDbID, err)
	}
	if streaming.Valid {
		if err := json.Unmarshal([]byte(streaming.String), &r.Streaming); err != nil {
			return r, fmt.Errorf("store: %s: decoding streaming services: %w", r.IMDbID, err)
		}
	}
	if prevVotes.Valid {
		r.Delayed = &media.Delayed{Rating: prevRating.Float64, Votes: int(prevVotes.Int64), RecommendedAt: prevRecommendedAt.Time}
	}
	return r, nil
}

// inTx runs f in a transaction, which is committed when f succeeds.
func (s *Store) inTx(ctx context.Context, f func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}
	defer tx.Rollback()

	if err := f(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	return nil
}

func addKnown(ctx context.Context, tx *sql.Tx, kind media.Kind, imdbIDs []string) error {
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO known_titles (imdb_id, kind) VALUES (?, ?) ON CONFLICT (imdb_id) DO NOTHING`)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}
	defer stmt.Close()

	for _, id := range imdbIDs {
		if _, err := stmt.ExecContext(ctx, id, kind.String()); err != nil {
			return fmt.Errorf("store: adding %s: %w", id, err)
		}
	}
	return nil
}

// inList returns the placeholders and arguments of an IN list of ids.
func inList(ids []string) (string, []any) {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	return strings.Repeat("?,", len(ids)-1) + "?", args
}

// jsonArray encodes items as a JSON array, which is empty rather than null
// when there are none.
func jsonArray(items []string) string {
	if items == nil {
		items = []string{}
	}
	b, _ := json.Marshal(items) // Encoding strings cannot fail.
	return string(b)
}
