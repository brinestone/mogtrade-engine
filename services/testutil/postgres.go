package testutil

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
)

// TestPostgres wraps a PostgreSQL testcontainer with helper methods for MogTrade tests
type TestPostgres struct {
	Container *postgres.PostgresContainer
	Pool      *pgxpool.Pool
	URL       string
	migrationsPath string
}

// TestPostgresConfig holds configuration for the test database
type TestPostgresConfig struct {
	// Image is the PostgreSQL Docker image to use
	Image string
	// Database name
	Database string
	// Username for the database
	Username string
	// Password for the database
	Password string
	// MigrationsPath is the path to migration files (relative to project root)
	MigrationsPath string
	// Extensions to enable (e.g., "uuid-ossp", "pgvector")
	Extensions []string
	// StartupTimeout for container readiness
	StartupTimeout time.Duration
}

// DefaultTestPostgresConfig returns sensible defaults for MogTrade
func DefaultTestPostgresConfig() TestPostgresConfig {
	return TestPostgresConfig{
		Image:          "postgres:16-alpine",
		Database:       "mogtrade_test",
		Username:       "testuser",
		Password:       "testpass",
		MigrationsPath: "infra/scripts/migrations",
		Extensions:     []string{"uuid-ossp"},
		StartupTimeout: 30 * time.Second,
	}
}

// NewTestPostgres creates a new PostgreSQL testcontainer with default config
// Call this once per test package (in TestMain) or per test for full isolation
func NewTestPostgres(ctx context.Context, t *testing.T) *TestPostgres {
	t.Helper()
	return NewTestPostgresWithConfig(ctx, t, DefaultTestPostgresConfig())
}

// NewTestPostgresWithConfig creates a new PostgreSQL testcontainer with custom config
func NewTestPostgresWithConfig(ctx context.Context, t *testing.T, cfg TestPostgresConfig) *TestPostgres {
	t.Helper()

	// Find project root to resolve migrations path
	projectRoot := findProjectRoot(t)
	migrationsAbsPath := filepath.Join(projectRoot, cfg.MigrationsPath)

	if _, err := os.Stat(migrationsAbsPath); os.IsNotExist(err) {
		t.Fatalf("migrations path not found: %s (project root: %s)", migrationsAbsPath, projectRoot)
	}

	// Build postgres.Run options
	opts := []testcontainers.ContainerCustomizer{
		postgres.WithDatabase(cfg.Database),
		postgres.WithUsername(cfg.Username),
		postgres.WithPassword(cfg.Password),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).
				WithStartupTimeout(cfg.StartupTimeout),
		),
	}

	// Add init script for extensions if specified
	if len(cfg.Extensions) > 0 {
		initSQL := buildExtensionsInitSQL(cfg.Extensions)
		opts = append(opts, postgres.WithInitScripts(
			initSQL,
		))
	}

	pgContainer, err := postgres.Run(ctx, cfg.Image, opts...)
	if err != nil {
		t.Fatalf("failed to start postgres container: %v", err)
	}

	// Get connection string
	connStr, err := pgContainer.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("failed to get connection string: %v", err)
	}

	// Create pgx pool with test-appropriate settings
	poolConfig, err := pgxpool.ParseConfig(connStr)
	if err != nil {
		t.Fatalf("failed to parse connection string: %v", err)
	}

	// Optimize pool for tests
	poolConfig.MaxConns = 10
	poolConfig.MinConns = 0
	poolConfig.MaxConnLifetime = time.Hour
	poolConfig.MaxConnIdleTime = 30 * time.Minute
	poolConfig.HealthCheckPeriod = 1 * time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		t.Fatalf("failed to create pgx pool: %v", err)
	}

	// Verify connection
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("failed to ping database: %v", err)
	}

	tp := &TestPostgres{
		Container:        pgContainer,
		Pool:             pool,
		URL:              connStr,
		migrationsPath:   migrationsAbsPath,
	}

	// Run migrations
	if err := tp.RunMigrations(ctx); err != nil {
		tp.Close(ctx)
		t.Fatalf("failed to run migrations: %v", err)
	}

	// Register cleanup
	t.Cleanup(func() {
		tp.Close(ctx)
	})

	return tp
}

// buildExtensionsInitSQL creates SQL to enable required extensions
func buildExtensionsInitSQL(extensions []string) string {
	var stmts []string
	for _, ext := range extensions {
		stmts = append(stmts, fmt.Sprintf("CREATE EXTENSION IF NOT EXISTS \"%s\";", ext))
	}
	return join(stmts, "\n")
}

func join(strs []string, sep string) string {
	if len(strs) == 0 {
		return ""
	}
	result := strs[0]
	for _, s := range strs[1:] {
		result += sep + s
	}
	return result
}

// RunMigrations runs all database migrations using golang-migrate
func (tp *TestPostgres) RunMigrations(ctx context.Context) error {
	migrationsURL := fmt.Sprintf("file://%s", tp.migrationsPath)
	dbURL := tp.URL

	m, err := migrate.New(migrationsURL, dbURL)
	if err != nil {
		return fmt.Errorf("failed to create migrate instance: %w", err)
	}

	if err := m.Up(); err != nil && err != migrate.ErrNoChange {
		return fmt.Errorf("failed to run migrations: %w", err)
	}

	return nil
}

// Close terminates the container and pool
func (tp *TestPostgres) Close(ctx context.Context) {
	if tp.Pool != nil {
		tp.Pool.Close()
	}
	if tp.Container != nil {
		_ = tp.Container.Terminate(ctx)
	}
}

// DSN returns the PostgreSQL connection string
func (tp *TestPostgres) DSN() string {
	return tp.URL
}

// ExecContext executes a query directly on the pool (for test setup)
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
// Use this for test isolation - each test gets a clean slate
func (tp *TestPostgres) WithTransaction(ctx context.Context, t *testing.T, fn func(pgx.Tx) error) {
	t.Helper()

	tx, err := tp.Pool.Begin(ctx)
	if err != nil {
		t.Fatalf("failed to begin transaction: %v", err)
	}

	// Defer rollback - if test calls tx.Commit(), rollback is no-op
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

	// Fallback: try current working directory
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