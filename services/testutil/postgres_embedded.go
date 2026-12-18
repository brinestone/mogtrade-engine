package testutil

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/jackc/pgconn"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/fergusstrange/embedded-postgres/v2/eptest"
	postgres "github.com/fergusstrange/embedded-postgres/v2"
	"log/slog"
)

// TestPostgres wraps embedded-postgres with MogTrade helpers
type TestPostgres struct {
	Instance       *postgres.EmbeddedPostgres
	Pool           *pgxpool.Pool
	URL            string
	migrationsPath string
}

// TestPostgresConfig mirrors the old config for compatibility
type TestPostgresConfig struct {
	Database       string
	Username       string
	Password       string
	MigrationsPath string
	Extensions     []string
	StartupTimeout time.Duration
	PostgresVersion postgres.PostgresVersion // e.g., postgres.V16
}

func DefaultTestPostgresConfig() TestPostgresConfig {
	return TestPostgresConfig{
		Database:        "mogtrade_test",
		Username:        "testuser",
		Password:        "testpass",
		MigrationsPath:  "infra/scripts/migrations",
		Extensions:      []string{"uuid-ossp"},
		StartupTimeout:  5 * time.Minute, // First run needs download time (~100MB)
		PostgresVersion: postgres.V16,     // Pins 16.15.1
	}
}

// NewTestPostgres creates a test-scoped PostgreSQL instance using embedded-postgres
func NewTestPostgres(ctx context.Context, t *testing.T) *TestPostgres {
	t.Helper()
	return NewTestPostgresWithConfig(ctx, t, DefaultTestPostgresConfig())
}

// NewTestPostgresWithConfig creates a test-scoped PostgreSQL with custom config
func NewTestPostgresWithConfig(ctx context.Context, t *testing.T, cfg TestPostgresConfig) *TestPostgres {
	t.Helper()

	// Resolve migrations path
	projectRoot := findProjectRoot(t)
	migrationsAbsPath := filepath.Join(projectRoot, cfg.MigrationsPath)
	if _, err := os.Stat(migrationsAbsPath); os.IsNotExist(err) {
		t.Fatalf("migrations path not found: %s (project root: %s)", migrationsAbsPath, projectRoot)
	}

	// Build embedded-postgres config
	epCfg := postgres.DefaultConfig().
		Version(cfg.PostgresVersion).
		Port(0). // Auto-assign free port for parallel tests
		Database(cfg.Database).
		Username(cfg.Username).
		Password(cfg.Password).
		StartTimeout(cfg.StartupTimeout)

	// Start instance with test-scoped lifecycle (auto-cleanup via t.Cleanup)
	instance := eptest.Start(t, epCfg)
	connURL := instance.ConnectionURL() // postgres://user:pass@localhost:port/db

	// Create pgx pool
	poolConfig, err := pgxpool.ParseConfig(connURL)
	if err != nil {
		t.Fatalf("failed to parse connection string: %v", err)
	}
	poolConfig.MaxConns = 10
	poolConfig.MinConns = 0
	poolConfig.MaxConnLifetime = time.Hour
	poolConfig.MaxConnIdleTime = 30 * time.Minute
	poolConfig.HealthCheckPeriod = 1 * time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		t.Fatalf("failed to create pgx pool: %v", err)
	}
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("failed to ping database: %v", err)
	}

	tp := &TestPostgres{
		Instance:        instance,
		Pool:            pool,
		URL:             connURL,
		migrationsPath:  migrationsAbsPath,
	}

	// Run migrations
	if err := tp.RunMigrations(ctx, t); err != nil {
		tp.Close(ctx)
		t.Fatalf("failed to run migrations: %v", err)
	}

	return tp
}

// RunMigrations runs all database migrations using golang-migrate
func (tp *TestPostgres) RunMigrations(ctx context.Context, t *testing.T) error {
	// golang-migrate pgx/v5 driver expects "postgres" scheme, not "postgresql"
	// Convert the URL scheme
	migrateURL := strings.Replace(tp.URL, "postgresql://", "postgres://", 1)

	// Use a test-specific migrations path that excludes timescaledb extension
	// The embedded-postgres distribution doesn't include timescaledb
	testMigrationsPath := filepath.Join(filepath.Dir(tp.migrationsPath), "test_migrations")
	if _, err := os.Stat(testMigrationsPath); os.IsNotExist(err) {
		// Fallback: create test migrations on the fly by filtering out timescaledb
		testMigrationsPath = tp.createTestMigrations(t)
	}

	m, err := migrate.New(
		fmt.Sprintf("file://%s", filepath.ToSlash(testMigrationsPath)),
		migrateURL,
	)
	if err != nil {
		return fmt.Errorf("failed to create migrate instance: %w", err)
	}
	if err := m.Up(); err != nil && err != migrate.ErrNoChange {
		return fmt.Errorf("failed to run migrations: %w", err)
	}
	return nil
}

// createTestMigrations creates a test-specific migrations directory
// by copying all migrations except timescaledb-dependent ones
func (tp *TestPostgres) createTestMigrations(t *testing.T) string {
	t.Helper()
	testDir := t.TempDir()
	entries, err := os.ReadDir(tp.migrationsPath)
	if err != nil {
		t.Fatalf("failed to read migrations dir: %v", err)
	}
	for _, entry := range entries {
		name := entry.Name()
		// Skip migrations that depend on TimescaleDB
		if strings.HasPrefix(name, "000000_") || // timescaledb extension
			strings.HasPrefix(name, "000008_") { // ohlcv view (may depend on hypertable)
			continue
		}
		src := filepath.Join(tp.migrationsPath, name)
		dst := filepath.Join(testDir, name)
		content, err := os.ReadFile(src)
		if err != nil {
			t.Fatalf("failed to read migration %s: %v", name, err)
		}
		// For ohlcv table migration, remove the create_hypertable call
		if strings.HasPrefix(name, "000007_") && strings.HasSuffix(name, ".up.sql") {
			hypertableRegex := regexp.MustCompile(`(?s)SELECT\s+create_hypertable\s*\([^)]*\)\s*;\s*\n*`)
			content = []byte(hypertableRegex.ReplaceAllString(string(content), ""))
		}
		if err := os.WriteFile(dst, content, 0644); err != nil {
			t.Fatalf("failed to write test migration %s: %v", name, err)
		}
	}
	return testDir
}

// Close terminates the pool and PostgreSQL instance
func (tp *TestPostgres) Close(ctx context.Context) {
	if tp.Pool != nil {
		tp.Pool.Close()
	}
	if tp.Instance != nil {
		tp.Instance.Close() // Idempotent; stops PostgreSQL
	}
}

// DSN returns the PostgreSQL connection string
func (tp *TestPostgres) DSN() string { return tp.URL }

// ExecContext executes a query directly on the pool
func (tp *TestPostgres) ExecContext(ctx context.Context, query string, args ...any) (int64, error) {
	ct, err := tp.Pool.Exec(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	return ct.RowsAffected(), nil
}

// QueryContext executes a query returning pgx.Rows
func (tp *TestPostgres) QueryContext(ctx context.Context, query string, args ...any) (pgx.Rows, error) {
	return tp.Pool.Query(ctx, query, args...)
}

// QueryRowContext executes a query returning a single row
func (tp *TestPostgres) QueryRowContext(ctx context.Context, query string, args ...any) pgx.Row {
	return tp.Pool.QueryRow(ctx, query, args...)
}

// WithTransaction runs a function within a transaction and rolls back afterward
func (tp *TestPostgres) WithTransaction(ctx context.Context, t *testing.T, fn func(pgx.Tx) error) {
	t.Helper()
	tx, err := tp.Pool.Begin(ctx)
	if err != nil {
		t.Fatalf("failed to begin transaction: %v", err)
	}
	defer func() {
		if err := tx.Rollback(ctx); err != nil && err != sql.ErrTxDone {
			t.Logf("transaction rollback error (expected if committed): %v", err)
		}
	}()
	if err := fn(tx); err != nil {
		t.Fatalf("transaction function failed: %v", err)
	}
}

// findProjectRoot locates the project root by looking for go.work
func findProjectRoot(t *testing.T) string {
	t.Helper()
	_, filename, _, _ := runtime.Caller(0)
	dir := filepath.Dir(filename)
	for i := 0; i < 5; i++ {
		if _, err := os.Stat(filepath.Join(dir, "go.work")); err == nil {
			return dir
		}
		dir = filepath.Dir(dir)
	}
	if cwd, err := os.Getwd(); err == nil {
		if _, err := os.Stat(filepath.Join(cwd, "go.work")); err == nil {
			return cwd
		}
	}
	t.Fatalf("could not find project root (go.work)")
	return ""
}

// NewTestPool creates a pgxpool directly from DSN (for use with existing databases)
func NewTestPool(ctx context.Context, t *testing.T, dsn string) *pgxpool.Pool {
	t.Helper()

	poolConfig, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("failed to parse DSN: %v", err)
	}

	poolConfig.MaxConns = 10
	poolConfig.MinConns = 0

	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		t.Fatalf("failed to create pool: %v", err)
	}

	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("failed to ping database: %v", err)
	}

	t.Cleanup(func() {
		pool.Close()
	})

	return pool
}

// TestLogger returns a slog.Logger configured for tests
func TestLogger(t *testing.T) *slog.Logger {
	t.Helper()
	return slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelDebug,
	})).With("test", t.Name())
}

// Helper types for database operations

// PgxCommandTag wraps pgconn.CommandTag to implement RowsAffected
type PgxCommandTag pgconn.CommandTag

func (c PgxCommandTag) RowsAffected() int64 {
	return pgconn.CommandTag(c).RowsAffected()
}