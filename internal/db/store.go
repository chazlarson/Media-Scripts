package db

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// Store wraps a pure-Go SQLite database for Media Scripts state.
type Store struct {
	sql *sql.DB
}

// IDRecord represents a row in the `keys` table (compatible with legacy ids.sqlite).
type IDRecord struct {
	GUID     string
	IMDB     string
	TMDB     string
	TVDB     string
	Title    string
	Year     int
	Type     string
	Complete bool
}

// Open opens (or creates) a SQLite database at dbPath and ensures schema tables exist.
func Open(dbPath string) (*Store, error) {
	if dir := filepath.Dir(dbPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create db dir: %w", err)
		}
	}
	conn, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %s: %w", dbPath, err)
	}
	s := &Store{sql: conn}
	if err := s.migrate(); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	if s == nil || s.sql == nil {
		return nil
	}
	return s.sql.Close()
}

func (s *Store) migrate() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS keys (
			guid TEXT PRIMARY KEY,
			imdb TEXT,
			tmdb TEXT,
			tvdb TEXT,
			title TEXT NOT NULL,
			year INTEGER,
			source INTEGER,
			type TEXT NOT NULL,
			complete INTEGER DEFAULT 0
		)`,
		`CREATE TABLE IF NOT EXISTS tracked_urls (
			url TEXT PRIMARY KEY,
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS completed_keys (
			key TEXT PRIMARY KEY,
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS last_runs (
			lib_key TEXT PRIMARY KEY,
			run_at TEXT NOT NULL
		)`,
	}
	for _, stmt := range stmts {
		if _, err := s.sql.Exec(stmt); err != nil {
			return fmt.Errorf("init schema: %w", err)
		}
	}
	return nil
}

func (s *Store) CountIDs() (int, error) {
	var n int
	err := s.sql.QueryRow(`SELECT COUNT(*) FROM keys`).Scan(&n)
	return n, err
}

func (s *Store) CompletedGUIDs() (map[string]bool, error) {
	rows, err := s.sql.Query(`SELECT guid FROM keys WHERE complete = 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]bool)
	for rows.Next() {
		var g string
		if err := rows.Scan(&g); err != nil {
			return nil, err
		}
		out[g] = true
	}
	return out, rows.Err()
}

func (s *Store) GetID(guid string) (*IDRecord, error) {
	var rec IDRecord
	var imdb, tmdb, tvdb sql.NullString
	var year sql.NullInt64
	var complete int
	err := s.sql.QueryRow(
		`SELECT guid, imdb, tmdb, tvdb, title, year, type, complete FROM keys WHERE guid = ?`,
		guid,
	).Scan(&rec.GUID, &imdb, &tmdb, &tvdb, &rec.Title, &year, &rec.Type, &complete)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rec.IMDB = imdb.String
	rec.TMDB = tmdb.String
	rec.TVDB = tvdb.String
	rec.Year = int(year.Int64)
	rec.Complete = complete != 0
	return &rec, nil
}

// UpsertID inserts or updates a record and returns "new", "updated", or "unchanged".
func (s *Store) UpsertID(rec IDRecord) (string, error) {
	existing, err := s.GetID(rec.GUID)
	if err != nil {
		return "", err
	}
	status := "unchanged"
	if existing == nil {
		status = "new"
	} else if existing.IMDB != rec.IMDB || existing.TMDB != rec.TMDB || existing.TVDB != rec.TVDB || existing.Year != rec.Year || existing.Title != rec.Title {
		status = "updated"
	}
	if status == "unchanged" {
		return status, nil
	}

	comp := 0
	if rec.Complete {
		comp = 1
	}
	_, err = s.sql.Exec(`
		INSERT INTO keys (guid, imdb, tmdb, tvdb, title, year, type, complete)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(guid) DO UPDATE SET
			imdb = excluded.imdb,
			tmdb = excluded.tmdb,
			tvdb = excluded.tvdb,
			title = excluded.title,
			year = excluded.year,
			type = excluded.type,
			complete = excluded.complete
	`, rec.GUID, nullStr(rec.IMDB), nullStr(rec.TMDB), nullStr(rec.TVDB), rec.Title, rec.Year, rec.Type, comp)
	if err != nil {
		return "", err
	}
	return status, nil
}

func (s *Store) HasURL(url string) (bool, error) {
	var dummy int
	err := s.sql.QueryRow(`SELECT 1 FROM tracked_urls WHERE url = ?`, url).Scan(&dummy)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return err == nil, err
}

func (s *Store) AddURL(url string) error {
	_, err := s.sql.Exec(
		`INSERT OR IGNORE INTO tracked_urls (url, created_at) VALUES (?, ?)`,
		url, time.Now().UTC().Format(time.RFC3339),
	)
	return err
}

func (s *Store) HasCompletedKey(key string) (bool, error) {
	var dummy int
	err := s.sql.QueryRow(`SELECT 1 FROM completed_keys WHERE key = ?`, key).Scan(&dummy)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return err == nil, err
}

func (s *Store) AddCompletedKey(key string) error {
	_, err := s.sql.Exec(
		`INSERT OR IGNORE INTO completed_keys (key, created_at) VALUES (?, ?)`,
		key, time.Now().UTC().Format(time.RFC3339),
	)
	return err
}

func (s *Store) GetLastRun(libKey string) (time.Time, bool, error) {
	var raw string
	err := s.sql.QueryRow(`SELECT run_at FROM last_runs WHERE lib_key = ?`, libKey).Scan(&raw)
	if err == sql.ErrNoRows {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, false, nil
	}
	return t, true, nil
}

func (s *Store) SetLastRun(libKey string, t time.Time) error {
	_, err := s.sql.Exec(`
		INSERT INTO last_runs (lib_key, run_at) VALUES (?, ?)
		ON CONFLICT(lib_key) DO UPDATE SET run_at = excluded.run_at
	`, libKey, t.UTC().Format(time.RFC3339))
	return err
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}
