package database

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var Pool *pgxpool.Pool

// ConnectDB establishes a connection pool to PostgreSQL using DATABASE_URL from env.
func ConnectDB() (*pgxpool.Pool, error) {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		// Build from individual components
		host := os.Getenv("DB_HOST")
		if host == "" {
			host = "localhost"
		}
		port := os.Getenv("DB_PORT")
		if port == "" {
			port = "5432"
		}
		user := os.Getenv("DB_USER")
		if user == "" {
			user = "postgres"
		}
		password := os.Getenv("DB_PASSWORD")
		if password == "" {
			password = "postgres"
		}
		dbname := os.Getenv("DB_NAME")
		if dbname == "" {
			dbname = "cryptovault"
		}
		sslmode := os.Getenv("DB_SSLMODE")
		if sslmode == "" {
			sslmode = "disable"
		}
		databaseURL = fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=%s",
			user, password, host, port, dbname, sslmode)
	}

	if databaseURL == "" {
		return nil, fmt.Errorf("DATABASE_URL environment variable is not set")
	}

	log.Printf("🔗 Connecting to PostgreSQL...")

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	poolConfig, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("failed to parse DATABASE_URL: %w", err)
	}

	// Connection pool tuning
	poolConfig.MaxConns = 25
	poolConfig.MinConns = 2
	poolConfig.MaxConnLifetime = time.Hour
	poolConfig.MaxConnIdleTime = 30 * time.Minute
	poolConfig.HealthCheckPeriod = time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return nil, fmt.Errorf("failed to create connection pool: %w", err)
	}

	pingCtx, pingCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer pingCancel()

	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("failed to ping database: %w", err)
	}

	Pool = pool

	log.Println("✅ PostgreSQL connected & pool ready!")
	return pool, nil
}

// ClosePool closes the connection pool.
func ClosePool() {
	if Pool != nil {
		Pool.Close()
		log.Println("✅ PostgreSQL pool closed")
	}
}

// EnsureConnected returns an error if the pool is not initialized.
func EnsureConnected() error {
	if Pool == nil {
		return fmt.Errorf("database not connected — call ConnectDB first")
	}
	return nil
}

// IsPostgresAvailable checks if PostgreSQL is reachable.
func IsPostgresAvailable() bool {
	if Pool == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return Pool.Ping(ctx) == nil
}

// Exec executes a SQL command without returning rows.
func Exec(ctx context.Context, sql string, arguments ...interface{}) error {
	if err := EnsureConnected(); err != nil {
		return err
	}
	_, err := Pool.Exec(ctx, sql, arguments...)
	return err
}

// QueryRow executes a query that returns at most one row.
func QueryRow(ctx context.Context, sql string, arguments ...interface{}) pgx.Row {
	if err := EnsureConnected(); err != nil {
		return nil
	}
	return Pool.QueryRow(ctx, sql, arguments...)
}

// Query executes a query returning rows.
func Query(ctx context.Context, sql string, arguments ...interface{}) (pgx.Rows, error) {
	if err := EnsureConnected(); err != nil {
		return nil, err
	}
	return Pool.Query(ctx, sql, arguments...)
}

// BeginTx starts a database transaction.
func BeginTx(ctx context.Context) (pgx.Tx, error) {
	if err := EnsureConnected(); err != nil {
		return nil, err
	}
	return Pool.Begin(ctx)
}

// WithTransaction executes a function within a database transaction.
// The function receives a pgx.Tx and should return nil on success.
// On error, the transaction is rolled back.
func WithTransaction(ctx context.Context, fn func(pgx.Tx) error) error {
	tx, err := BeginTx(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	if err := fn(tx); err != nil {
		if rbErr := tx.Rollback(ctx); rbErr != nil {
			return fmt.Errorf("transaction failed: %v; rollback failed: %w", err, rbErr)
		}
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}
	return nil
}

// CheckSchemaReadiness verifies required schema objects for the running app version.
// Read-only: it does not modify schema.
func CheckSchemaReadiness(ctx context.Context) (map[string]bool, []string) {
	checks := map[string]bool{}
	missing := []string{}
	if Pool == nil {
		return checks, []string{"database_not_connected"}
	}
	// Required V2 columns on documents (migration 003). Missing columns cause upload/verify 500s.
	requiredCols := []string{
		"registry_version", "chain_id", "contract_address", "proof_id",
		"registrant_address", "registration_mode", "certificate_id", "recipient_address", "issuer_active",
	}
	for _, col := range requiredCols {
		var exists bool
		err := Pool.QueryRow(ctx,
			`SELECT EXISTS (
				SELECT 1 FROM information_schema.columns
				WHERE table_schema = 'public' AND table_name = 'documents' AND column_name = $1
			)`, col).Scan(&exists)
		key := "documents." + col
		checks[key] = (err == nil && exists)
		if err != nil || !exists {
			missing = append(missing, key)
		}
	}
	// Required tables (001 core + 002 batch tables)
	for _, tbl := range []string{"documents", "document_versions", "auth_nonces", "auth_sessions", "audit_logs", "certificate_batches", "batch_documents"} {
		var exists bool
		err := Pool.QueryRow(ctx,
			`SELECT EXISTS (
				SELECT 1 FROM information_schema.tables
				WHERE table_schema = 'public' AND table_name = $1
			)`, tbl).Scan(&exists)
		key := "table." + tbl
		checks[key] = (err == nil && exists)
		if err != nil || !exists {
			missing = append(missing, key)
		}
	}
	return checks, missing
}
