package db

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/TheRudin/Kalenda/server/internal/db/sqlcgen"
	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Store wraps SQLite connections (separate writer & reader pool for contention-free WAL concurrency)
// and exposes sqlc-generated type-safe queries.
type Store struct {
	Writer  *sql.DB
	Reader  *sql.DB
	Queries *sqlcgen.Queries
	dbPath  string
	writeMu sync.Mutex
}

// Open initializes SQLite 3 in WAL mode with synchronous=NORMAL and runs embedded goose migrations.
func Open(ctx context.Context, dbPath string) (*Store, error) {
	if dbPath != ":memory:" && !strings.HasPrefix(dbPath, "file:") {
		if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
			return nil, fmt.Errorf("create db dir: %w", err)
		}
	}

	dsn := buildDSN(dbPath)

	writer, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open writer db: %w", err)
	}
	// Single writer connection guarantees zero SQLITE_BUSY write-lock conflicts in Go goroutines.
	writer.SetMaxOpenConns(1)
	writer.SetMaxIdleConns(1)

	if err := applyPragmas(ctx, writer); err != nil {
		_ = writer.Close()
		return nil, fmt.Errorf("configure writer pragmas: %w", err)
	}

	if err := runMigrations(writer); err != nil {
		_ = writer.Close()
		return nil, fmt.Errorf("run migrations: %w", err)
	}

	reader, err := sql.Open("sqlite", dsn)
	if err != nil {
		_ = writer.Close()
		return nil, fmt.Errorf("open reader db: %w", err)
	}
	reader.SetMaxOpenConns(8)
	reader.SetMaxIdleConns(4)
	if err := applyPragmas(ctx, reader); err != nil {
		_ = reader.Close()
		_ = writer.Close()
		return nil, fmt.Errorf("configure reader pragmas: %w", err)
	}

	return &Store{
		Writer:  writer,
		Reader:  reader,
		Queries: sqlcgen.New(writer),
		dbPath:  dbPath,
	}, nil
}

func buildDSN(dbPath string) string {
	sep := "?"
	if strings.Contains(dbPath, "?") {
		sep = "&"
	}
	return fmt.Sprintf("%s%s_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)&_pragma=cache_size(-16000)&_pragma=temp_store(MEMORY)", dbPath, sep)
}

func applyPragmas(ctx context.Context, conn *sql.DB) error {
	pragmas := []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA synchronous=NORMAL;",
		"PRAGMA busy_timeout=5000;",
		"PRAGMA foreign_keys=ON;",
	}
	for _, p := range pragmas {
		if _, err := conn.ExecContext(ctx, p); err != nil {
			return err
		}
	}
	return nil
}

func runMigrations(conn *sql.DB) error {
	goose.SetBaseFS(migrationsFS)
	goose.SetLogger(goose.NopLogger())
	if err := goose.SetDialect("sqlite3"); err != nil {
		return err
	}
	return goose.Up(conn, "migrations")
}

// ReadQueries returns a sqlc Queries instance backed by the concurrent reader pool.
func (s *Store) ReadQueries() *sqlcgen.Queries {
	return sqlcgen.New(s.Reader)
}

// WithWriteLock serializes multi-statement write transactions cleanly.
func (s *Store) WithWriteLock(fn func(q *sqlcgen.Queries) error) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return fn(s.Queries)
}

// Backup performs an online hot SQLite backup via VACUUM INTO (atomic, non-blocking WAL snapshot).
func (s *Store) Backup(ctx context.Context, backupDir string) (string, error) {
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		return "", fmt.Errorf("create backup dir: %w", err)
	}
	filename := fmt.Sprintf("kalenda-%s.db", time.Now().UTC().Format("20060102-150405"))
	dest := filepath.Join(backupDir, filename)
	escaped := strings.ReplaceAll(dest, "'", "''")
	if _, err := s.Writer.ExecContext(ctx, fmt.Sprintf("VACUUM INTO '%s'", escaped)); err != nil {
		return "", fmt.Errorf("vacuum into backup: %w", err)
	}
	return dest, nil
}

// Close closes both reader and writer SQLite pools.
func (s *Store) Close() error {
	rErr := s.Reader.Close()
	wErr := s.Writer.Close()
	if wErr != nil {
		return wErr
	}
	return rErr
}
