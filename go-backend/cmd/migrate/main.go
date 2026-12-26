package main

import (
	"context"
	"fmt"
	"github.com/jackc/pgx/v5"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/joho/godotenv"

	"cryptovault/config"
	"cryptovault/database"
)

// Safe, idempotent migration runner.
// Applies all *.sql files in go-backend/migrations in lexical order.
// Migrations themselves must be idempotent (IF NOT EXISTS / IF EXISTS).
// This tool does NOT drop data or tables.
func main() {
	_ = godotenv.Load()

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("Config error: %v", err)
	}
	if err := cfg.Validate(); err != nil {
		log.Fatalf("Config validation failed: %v", err)
	}

	_, err = database.ConnectDB()
	if err != nil {
		log.Fatalf("DB connect failed: %v", err)
	}
	defer database.ClosePool()

	dir := os.Getenv("MIGRATIONS_DIR")
	if dir == "" {
		dir = filepath.Join("migrations")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		log.Fatalf("Read migrations dir %s: %v", dir, err)
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			files = append(files, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(files)
	if len(files) == 0 {
		log.Fatalf("No .sql migrations found in %s", dir)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	log.Printf("Applying %d migration(s) to %s", len(files), cfg.Redacted()["database_url"])
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			log.Fatalf("Read %s: %v", f, err)
		}
		sql := strings.TrimSpace(string(b))
		if sql == "" {
			continue
		}
		log.Printf("Applying %s ...", filepath.Base(f))
		// Atomic per migration file (PostgreSQL DDL is transactional).
		// Avoid nested transactions: the runner owns the transaction.
		if err := database.WithTransaction(ctx, func(tx pgx.Tx) error {
			_, execErr := tx.Exec(ctx, sql)
			return execErr
		}); err != nil {
			log.Fatalf("Migration failed (%s): %v", filepath.Base(f), err)
		}
		log.Printf("OK %s", filepath.Base(f))
	}

	// Post-check
	_, missing := database.CheckSchemaReadiness(ctx)
	if len(missing) > 0 {
		log.Fatalf("Schema readiness still missing after migrations: %v", missing)
	}
	fmt.Println("All migrations applied. Schema readiness: OK")
}
