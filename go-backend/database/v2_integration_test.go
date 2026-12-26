package database

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func testUUIDv4() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("FILE-%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func TestPostgreSQLV2Integration(t *testing.T) {
	dsn := os.Getenv("TEST_PG_DSN")
	if dsn == "" {
		dsn = "postgres://dataproof:dataproof_dev_password@127.0.0.1:5433/dataproof_v2_test?sslmode=disable"
	}
	lowerDSN := strings.ToLower(dsn)
	if strings.Contains(lowerDSN, "neon.tech") || strings.Contains(lowerDSN, "sslmode=require") || (!strings.Contains(lowerDSN, "127.0.0.1") && !strings.Contains(lowerDSN, "localhost")) {
		t.Fatalf("refusing to run integration tests against non-local/production database")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Skipf("PostgreSQL test DB not reachable: %v", err)
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		t.Skipf("PostgreSQL ping failed: %v", err)
	}

	// 1. Verify existing V1 data preservation after migration
	var v1Count int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM documents WHERE registry_version = 'v1'`).Scan(&v1Count); err != nil {
		t.Fatalf("failed to query V1 documents: %v", err)
	}
	if v1Count < 22 {
		t.Fatalf("expected >= 22 preserved V1 documents, got %d", v1Count)
	}

	sharedHash := strings.Repeat("a", 64)
	wallet1 := "0x1111111111111111111111111111111111111111"
	wallet2 := "0x2222222222222222222222222222222222222222"

	// Ensure users exist and clean up test rows after
	for _, w := range []string{wallet1, wallet2} {
		_, err := pool.Exec(ctx, `INSERT INTO users (wallet_address) VALUES ($1) ON CONFLICT DO NOTHING`, w)
		if err != nil {
			t.Fatalf("insert user failed: %v", err)
		}
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM documents WHERE wallet_address IN ($1, $2)`, wallet1, wallet2)
	})

	// 2. Two wallets registering identical documents + pending empty tx_hash safety
	id1 := testUUIDv4()
	id2 := testUUIDv4()
	if id1 == id2 {
		t.Fatalf("UUID collision: %s", id1)
	}

	for _, tc := range []struct {
		fileID string
		wallet string
	}{
		{id1, wallet1},
		{id2, wallet2},
	} {
		_, err := pool.Exec(ctx,
			`INSERT INTO documents (
				file_id, filename, original_hash, wallet_address, tx_hash,
				status, chain_status, registry_version, chain_id, registration_mode
			) VALUES ($1, 'identical.pdf', $2, $3, '', 'pending', 'PENDING', 'v2', 11155111, 'personal')`,
			tc.fileID, sharedHash, tc.wallet)
		if err != nil {
			t.Fatalf("failed to insert personal V2 doc for %s: %v", tc.wallet, err)
		}
	}

	// 3. Concurrent duplicate registration race condition -> exactly 1 succeeds
	raceHash := strings.Repeat("b", 64)
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, gErr := pool.Exec(ctx,
				`INSERT INTO documents (
					file_id, filename, original_hash, wallet_address, tx_hash,
					status, chain_status, registry_version, chain_id, registration_mode
				) VALUES ($1, 'race.pdf', $2, $3, '', 'pending', 'PENDING', 'v2', 11155111, 'personal')`,
				testUUIDv4(), raceHash, wallet1)
			if gErr == nil {
				mu.Lock()
				successes++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if successes != 1 {
		t.Fatalf("expected exactly 1 winner in concurrent duplicate upload race, got %d", successes)
	}

	// 4. Institutional and personal registration isolation for same wallet & hash
	instID := testUUIDv4()
	_, err = pool.Exec(ctx,
		`INSERT INTO documents (
			file_id, filename, original_hash, wallet_address, tx_hash,
			status, chain_status, registry_version, chain_id, registration_mode, is_issuer_cert, self_registered
		) VALUES ($1, 'identical.pdf', $2, $3, '', 'pending', 'PENDING', 'v2', 11155111, 'institutional', TRUE, FALSE)`,
		instID, sharedHash, wallet1)
	if err != nil {
		t.Fatalf("institutional registration blocked by personal registration: %v", err)
	}

	// 5. Pending & failed transaction recovery
	_, err = pool.Exec(ctx,
		`UPDATE documents SET chain_status = 'REGISTRATION_FAILED', chain_error = 'user rejected' WHERE file_id = $1`, id1)
	if err != nil {
		t.Fatalf("failed to mark REGISTRATION_FAILED: %v", err)
	}
	txHash1 := "0x" + strings.Repeat("d", 64)
	_, err = pool.Exec(ctx,
		`UPDATE documents SET tx_hash = $1, status = 'valid', chain_status = 'VERIFIED', proof_id = $2, contract_address = $3 WHERE file_id = $4`,
		txHash1, "0x"+strings.Repeat("e", 64), "0x1234567890123456789012345678901234567890", id1)
	if err != nil {
		t.Fatalf("failed to recover/confirm pending doc: %v", err)
	}

	// 6. Transaction hash reuse prevention
	_, err = pool.Exec(ctx, `UPDATE documents SET tx_hash = $1 WHERE file_id = $2`, txHash1, id2)
	if err == nil {
		t.Fatalf("expected unique index violation on tx_hash reuse, got nil")
	}
}
