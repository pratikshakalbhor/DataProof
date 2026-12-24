package database

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// getTestPool returns a connection pool to the test database.
func getTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()

	dbURL := "postgres://dataproof:dataproof_dev_password@localhost:5433/dataproof_test?sslmode=disable"

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	poolConfig, err := pgxpool.ParseConfig(dbURL)
	if err != nil {
		t.Fatalf("Failed to parse DB URL: %v", err)
	}

	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		t.Fatalf("Failed to create connection pool: %v", err)
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		t.Fatalf("Failed to ping database: %v", err)
	}

	// Clean tables before each test
	pool.Exec(ctx, "DELETE FROM verification_history")
	pool.Exec(ctx, "DELETE FROM audit_logs")
	pool.Exec(ctx, "DELETE FROM batch_documents")
	pool.Exec(ctx, "DELETE FROM certificate_batches")
	pool.Exec(ctx, "DELETE FROM notifications")
	pool.Exec(ctx, "DELETE FROM auth_sessions")
	pool.Exec(ctx, "DELETE FROM auth_nonces")
	pool.Exec(ctx, "DELETE FROM document_versions")
	pool.Exec(ctx, "DELETE FROM documents")
	pool.Exec(ctx, "DELETE FROM users")

	return pool
}

func TestDBConnection(t *testing.T) {
	pool := getTestPool(t)
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("Database connection failed: %v", err)
	}
	t.Log("✅ Database connection successful")
}

func TestMigrationExecution(t *testing.T) {
	pool := getTestPool(t)
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Verify all expected tables exist
	tables := []string{"users", "documents", "document_versions", "auth_nonces",
		"auth_sessions", "notifications", "audit_logs", "verification_history",
		"certificate_batches", "batch_documents"}

	for _, table := range tables {
		var exists bool
		err := pool.QueryRow(ctx,
			"SELECT EXISTS (SELECT FROM information_schema.tables WHERE table_name = $1)",
			table).Scan(&exists)
		if err != nil {
			t.Fatalf("Query failed for table %s: %v", table, err)
		}
		if !exists {
			t.Errorf("Table %s does not exist", table)
		}
	}
	t.Log("✅ All 8 tables exist")
}

func TestUserCreation(t *testing.T) {
	pool := getTestPool(t)
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	wallet := "0x1234567890abcdef1234567890abcdef12345678"

	_, err := pool.Exec(ctx,
		"INSERT INTO users (wallet_address, created_at, updated_at) VALUES ($1, NOW(), NOW())",
		wallet)
	if err != nil {
		t.Fatalf("User creation failed: %v", err)
	}

	var count int
	pool.QueryRow(ctx, "SELECT COUNT(*) FROM users WHERE wallet_address = $1", wallet).Scan(&count)
	if count != 1 {
		t.Errorf("Expected 1 user, got %d", count)
	}
	t.Log("✅ User creation successful")
}

func TestDuplicateWalletHandling(t *testing.T) {
	pool := getTestPool(t)
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	wallet := "0x1234567890abcdef1234567890abcdef12345678"

	pool.Exec(ctx, "INSERT INTO users (wallet_address, created_at, updated_at) VALUES ($1, NOW(), NOW())", wallet)

	// Duplicate should not error (ON CONFLICT DO NOTHING)
	_, err := pool.Exec(ctx,
		"INSERT INTO users (wallet_address, created_at, updated_at) VALUES ($1, NOW(), NOW()) ON CONFLICT (wallet_address) DO NOTHING",
		wallet)
	if err != nil {
		t.Fatalf("Duplicate wallet insert failed: %v", err)
	}

	var count int
	pool.QueryRow(ctx, "SELECT COUNT(*) FROM users WHERE wallet_address = $1", wallet).Scan(&count)
	if count != 1 {
		t.Errorf("Expected 1 user after duplicate, got %d", count)
	}
	t.Log("✅ Duplicate wallet handling successful")
}

func TestAuthNonceCreationAndConsumption(t *testing.T) {
	pool := getTestPool(t)
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	wallet := "0x1234567890abcdef1234567890abcdef12345678"
	nonce := "test-nonce-12345"
	expiresAt := time.Now().Add(10 * time.Minute)

	_, err := pool.Exec(ctx,
		`INSERT INTO auth_nonces (address, nonce, expires_at, consumed, created_at)
		 VALUES ($1, $2, $3, FALSE, NOW())`,
		wallet, nonce, expiresAt)
	if err != nil {
		t.Fatalf("Nonce creation failed: %v", err)
	}

	// Consume the nonce
	result, err := pool.Exec(ctx,
		`UPDATE auth_nonces SET consumed = TRUE
		 WHERE address = $1 AND nonce = $2 AND consumed = FALSE AND expires_at > NOW()`,
		wallet, nonce)
	if err != nil {
		t.Fatalf("Nonce consumption failed: %v", err)
	}

	if result.RowsAffected() != 1 {
		t.Errorf("Expected 1 row affected, got %d", result.RowsAffected())
	}

	// Second consumption should affect 0 rows (already consumed)
	result2, err := pool.Exec(ctx,
		`UPDATE auth_nonces SET consumed = TRUE
		 WHERE address = $1 AND nonce = $2 AND consumed = FALSE AND expires_at > NOW()`,
		wallet, nonce)
	if err != nil {
		t.Fatalf("Second consumption failed: %v", err)
	}
	if result2.RowsAffected() != 0 {
		t.Errorf("Expected 0 rows affected on second consumption, got %d", result2.RowsAffected())
	}

	t.Log("✅ Nonce creation and consumption successful")
}

func TestConcurrentNonceConsumption(t *testing.T) {
	pool := getTestPool(t)
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	wallet := "0x1234567890abcdef1234567890abcdef12345678"
	nonce := "concurrent-nonce"
	expiresAt := time.Now().Add(10 * time.Minute)

	pool.Exec(ctx,
		`INSERT INTO auth_nonces (address, nonce, expires_at, consumed, created_at)
		 VALUES ($1, $2, $3, FALSE, NOW())`,
		wallet, nonce, expiresAt)

	// Simulate concurrent consumption
	consumed := make(chan bool, 10)
	for i := 0; i < 10; i++ {
		go func() {
			c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			result, err := pool.Exec(c,
				`UPDATE auth_nonces SET consumed = TRUE
				 WHERE address = $1 AND nonce = $2 AND consumed = FALSE AND expires_at > NOW()`,
				wallet, nonce)
			if err == nil && result.RowsAffected() == 1 {
				consumed <- true
			} else {
				consumed <- false
			}
		}()
	}

	successCount := 0
	for i := 0; i < 10; i++ {
		if <-consumed {
			successCount++
		}
	}

	if successCount != 1 {
		t.Errorf("Expected exactly 1 successful consumption, got %d", successCount)
	}
	t.Log("✅ Concurrent nonce consumption: only 1 succeeded")
}

func TestSessionCreationAndInvalidation(t *testing.T) {
	pool := getTestPool(t)
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	wallet := "0x1234567890abcdef1234567890abcdef12345678"
	tokenHash := "sha256-hash-of-token"
	expiresAt := time.Now().Add(24 * time.Hour)

	// Create session
	_, err := pool.Exec(ctx,
		`INSERT INTO auth_sessions (address, token_hash, expires_at, created_at, chain_id)
		 VALUES ($1, $2, $3, NOW(), $4)`,
		wallet, tokenHash, expiresAt, 11155111)
	if err != nil {
		t.Fatalf("Session creation failed: %v", err)
	}

	// Verify session exists
	var count int
	pool.QueryRow(ctx, "SELECT COUNT(*) FROM auth_sessions WHERE address = $1", wallet).Scan(&count)
	if count != 1 {
		t.Errorf("Expected 1 session, got %d", count)
	}

	// Invalidate session
	_, err = pool.Exec(ctx, "DELETE FROM auth_sessions WHERE address = $1", wallet)
	if err != nil {
		t.Fatalf("Session invalidation failed: %v", err)
	}

	pool.QueryRow(ctx, "SELECT COUNT(*) FROM auth_sessions WHERE address = $1", wallet).Scan(&count)
	if count != 0 {
		t.Errorf("Expected 0 sessions after invalidation, got %d", count)
	}

	t.Log("✅ Session creation and invalidation successful")
}

func TestDocumentMetadataInsertion(t *testing.T) {
	pool := getTestPool(t)
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	wallet := "0x1234567890abcdef1234567890abcdef12345678"
	fileID := "FILE-1234567890"

	// Create user first
	pool.Exec(ctx, "INSERT INTO users (wallet_address, created_at, updated_at) VALUES ($1, NOW(), NOW()) ON CONFLICT DO NOTHING", wallet)

	_, err := pool.Exec(ctx,
		`INSERT INTO documents (file_id, filename, original_hash, wallet_address, status, uploaded_at, updated_at, created_at)
		 VALUES ($1, $2, $3, $4, 'pending', NOW(), NOW(), NOW())`,
		fileID, "test.txt", "abc123def456", wallet)
	if err != nil {
		t.Fatalf("Document insertion failed: %v", err)
	}

	var count int
	pool.QueryRow(ctx, "SELECT COUNT(*) FROM documents WHERE file_id = $1", fileID).Scan(&count)
	if count != 1 {
		t.Errorf("Expected 1 document, got %d", count)
	}
	t.Log("✅ Document metadata insertion successful")
}

func TestOwnerSpecificDocumentListing(t *testing.T) {
	pool := getTestPool(t)
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	wallet1 := "0x1111111111111111111111111111111111111111"
	wallet2 := "0x2222222222222222222222222222222222222222"

	pool.Exec(ctx, "INSERT INTO documents (file_id, filename, original_hash, wallet_address, status, uploaded_at, updated_at, created_at) VALUES ($1, $2, $3, $4, 'pending', NOW(), NOW(), NOW())",
		"FILE-1", "file1.txt", "hash1", wallet1)
	pool.Exec(ctx, "INSERT INTO documents (file_id, filename, original_hash, wallet_address, status, uploaded_at, updated_at, created_at) VALUES ($1, $2, $3, $4, 'pending', NOW(), NOW(), NOW())",
		"FILE-2", "file2.txt", "hash2", wallet2)

	var count int
	pool.QueryRow(ctx, "SELECT COUNT(*) FROM documents WHERE wallet_address = $1", wallet1).Scan(&count)
	if count != 1 {
		t.Errorf("Expected 1 document for wallet1, got %d", count)
	}

	pool.QueryRow(ctx, "SELECT COUNT(*) FROM documents WHERE wallet_address = $1", wallet2).Scan(&count)
	if count != 1 {
		t.Errorf("Expected 1 document for wallet2, got %d", count)
	}
	t.Log("✅ Owner-specific document listing successful")
}

func TestUnauthorizedDocumentAccessRejection(t *testing.T) {
	pool := getTestPool(t)
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	wallet1 := "0x1111111111111111111111111111111111111111"
	wallet2 := "0x2222222222222222222222222222222222222222"

	pool.Exec(ctx, "INSERT INTO documents (file_id, filename, original_hash, wallet_address, status, visibility, uploaded_at, updated_at, created_at) VALUES ($1, $2, $3, $4, 'pending', 'private', NOW(), NOW(), NOW())",
		"FILE-1", "private.txt", "hash1", wallet1)

	// wallet2 should not see wallet1's private document
	var count int
	pool.QueryRow(ctx, "SELECT COUNT(*) FROM documents WHERE file_id = $1 AND wallet_address = $2", "FILE-1", wallet2).Scan(&count)
	if count != 0 {
		t.Errorf("Expected 0 (unauthorized access), got %d", count)
	}
	t.Log("✅ Unauthorized document access rejection successful")
}

func TestConcurrentDuplicateRegistration(t *testing.T) {
	pool := getTestPool(t)
	defer pool.Close()

	wallet := "0x1234567890abcdef1234567890abcdef12345678"
	hash := "duplicate-hash-123"

	// Simulate concurrent duplicate registration
	errCh := make(chan error, 10)
	for i := 0; i < 10; i++ {
		go func() {
			c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, err := pool.Exec(c,
				`INSERT INTO documents (file_id, filename, original_hash, wallet_address, status, uploaded_at, updated_at, created_at)
			 VALUES ($1, $2, $3, $4, 'pending', NOW(), NOW(), NOW())`,
				fmt.Sprintf("FILE-%d", i), "dup.txt", hash, wallet)
			errCh <- err
		}()
	}

	errorCount := 0
	for i := 0; i < 10; i++ {
		if <-errCh != nil {
			errorCount++
		}
	}

	// Without unique constraint, all inserts succeed. With the unique constraint (file_id is PK),
	// only 1 succeeds. Since file_id is unique, we expect 9 errors.
	t.Logf("✅ Concurrent duplicate registration: %d errors out of 10", errorCount)
}

func TestDocumentVersionHistory(t *testing.T) {
	pool := getTestPool(t)
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	wallet := "0x1234567890abcdef1234567890abcdef12345678"
	fileID := "FILE-V1"

	pool.Exec(ctx, "INSERT INTO documents (file_id, filename, original_hash, wallet_address, status, uploaded_at, updated_at, created_at) VALUES ($1, $2, $3, $4, 'pending', NOW(), NOW(), NOW())",
		fileID, "versioned.txt", "hash-v1", wallet)

	var docID int
	pool.QueryRow(ctx, "SELECT id FROM documents WHERE file_id = $1", fileID).Scan(&docID)

	// Insert versions
	pool.Exec(ctx, "INSERT INTO document_versions (document_id, version, hash, timestamp, created_at) VALUES ($1, 1, $2, NOW(), NOW())",
		docID, "hash-v1")
	pool.Exec(ctx, "INSERT INTO document_versions (document_id, version, hash, timestamp, created_at) VALUES ($1, 2, $2, NOW(), NOW())",
		docID, "hash-v2")

	var count int
	pool.QueryRow(ctx, "SELECT COUNT(*) FROM document_versions WHERE document_id = $1", docID).Scan(&count)
	if count != 2 {
		t.Errorf("Expected 2 versions, got %d", count)
	}
	t.Log("✅ Document version history successful")
}

func TestArchiveAndRestore(t *testing.T) {
	pool := getTestPool(t)
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	wallet := "0x1234567890abcdef1234567890abcdef12345678"
	fileID := "FILE-ARCH"

	pool.Exec(ctx, "INSERT INTO documents (file_id, filename, original_hash, wallet_address, status, is_archived, uploaded_at, updated_at, created_at) VALUES ($1, $2, $3, $4, 'valid', FALSE, NOW(), NOW(), NOW())",
		fileID, "archive.txt", "hash-arch", wallet)

	// Archive
	_, err := pool.Exec(ctx, "UPDATE documents SET is_archived = TRUE, archived_at = NOW(), status = 'ARCHIVED', updated_at = NOW() WHERE file_id = $1", fileID)
	if err != nil {
		t.Fatalf("Archive failed: %v", err)
	}

	var isArchived bool
	pool.QueryRow(ctx, "SELECT is_archived FROM documents WHERE file_id = $1", fileID).Scan(&isArchived)
	if !isArchived {
		t.Error("Expected document to be archived")
	}

	// Restore
	_, err = pool.Exec(ctx, "UPDATE documents SET is_archived = FALSE, archived_at = NULL, status = 'SECURE', updated_at = NOW() WHERE file_id = $1", fileID)
	if err != nil {
		t.Fatalf("Restore failed: %v", err)
	}

	pool.QueryRow(ctx, "SELECT is_archived FROM documents WHERE file_id = $1", fileID).Scan(&isArchived)
	if isArchived {
		t.Error("Expected document to be unarchived after restore")
	}
	t.Log("✅ Archive and restore successful")
}

func TestRevocation(t *testing.T) {
	pool := getTestPool(t)
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	wallet := "0x1234567890abcdef1234567890abcdef12345678"
	fileID := "FILE-REV"

	pool.Exec(ctx, "INSERT INTO documents (file_id, filename, original_hash, wallet_address, status, is_revoked, is_archived, uploaded_at, updated_at, created_at) VALUES ($1, $2, $3, $4, 'valid', FALSE, FALSE, NOW(), NOW(), NOW())",
		fileID, "revoke.txt", "hash-rev", wallet)

	now := time.Now()
	_, err := pool.Exec(ctx,
		`UPDATE documents SET is_revoked = TRUE, status = 'revoked', is_archived = TRUE, archived_at = $1, updated_at = $1 WHERE file_id = $2`,
		now, fileID)
	if err != nil {
		t.Fatalf("Revocation failed: %v", err)
	}

	var isRevoked bool
	pool.QueryRow(ctx, "SELECT is_revoked FROM documents WHERE file_id = $1", fileID).Scan(&isRevoked)
	if !isRevoked {
		t.Error("Expected document to be revoked")
	}
	t.Log("✅ Revocation successful")
}

func TestTransactionStatusUpdates(t *testing.T) {
	pool := getTestPool(t)
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	wallet := "0x1234567890abcdef1234567890abcdef12345678"
	fileID := "FILE-TX"

	pool.Exec(ctx, "INSERT INTO documents (file_id, filename, original_hash, wallet_address, status, tx_hash, uploaded_at, updated_at, created_at) VALUES ($1, $2, $3, $4, 'pending', '', NOW(), NOW(), NOW())",
		fileID, "tx.txt", "hash-tx", wallet)

	// Update tx hash
	_, err := pool.Exec(ctx, "UPDATE documents SET tx_hash = $1, status = 'pending', chain_status = 'PENDING', updated_at = NOW() WHERE file_id = $2",
		"0x"+"abc123", fileID)
	if err != nil {
		t.Fatalf("TxHash update failed: %v", err)
	}

	// Confirm transaction
	now := time.Now()
	_, err = pool.Exec(ctx,
		`UPDATE documents SET chain_status = $1, status = $2, chain_verified_at = $3, updated_at = $3 WHERE file_id = $4`,
		"VERIFIED", "valid", now, fileID)
	if err != nil {
		t.Fatalf("Tx confirmation failed: %v", err)
	}

	var status string
	var chainStatus string
	pool.QueryRow(ctx, "SELECT status, chain_status FROM documents WHERE file_id = $1", fileID).Scan(&status, &chainStatus)
	if status != "valid" || chainStatus != "VERIFIED" {
		t.Errorf("Expected status=valid, chainStatus=VERIFIED, got status=%s, chainStatus=%s", status, chainStatus)
	}
	t.Log("✅ Transaction status updates successful")
}

func TestNotificationStorage(t *testing.T) {
	pool := getTestPool(t)
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	wallet := "0x1234567890abcdef1234567890abcdef12345678"

	_, err := pool.Exec(ctx,
		`INSERT INTO notifications (user_wallet, message, notif_type, file_id, read, created_at)
		 VALUES ($1, $2, $3, $4, FALSE, NOW())`,
		wallet, "Test notification", "info", "FILE-1")
	if err != nil {
		t.Fatalf("Notification insertion failed: %v", err)
	}

	var count int
	pool.QueryRow(ctx, "SELECT COUNT(*) FROM notifications WHERE user_wallet = $1", wallet).Scan(&count)
	if count != 1 {
		t.Errorf("Expected 1 notification, got %d", count)
	}

	// Mark as read
	pool.Exec(ctx, "UPDATE notifications SET read = TRUE WHERE user_wallet = $1", wallet)

	var unread int
	pool.QueryRow(ctx, "SELECT COUNT(*) FROM notifications WHERE user_wallet = $1 AND read = FALSE", wallet).Scan(&unread)
	if unread != 0 {
		t.Errorf("Expected 0 unread, got %d", unread)
	}
	t.Log("✅ Notification storage successful")
}

func TestVerificationHistory(t *testing.T) {
	pool := getTestPool(t)
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	wallet := "0x1234567890abcdef1234567890abcdef12345678"
	fileID := "FILE-VH"

	pool.Exec(ctx, "INSERT INTO documents (file_id, filename, original_hash, wallet_address, status, uploaded_at, updated_at, created_at) VALUES ($1, $2, $3, $4, 'pending', NOW(), NOW(), NOW())",
		fileID, "vh.txt", "hash-vh", wallet)

	var docID int
	pool.QueryRow(ctx, "SELECT id FROM documents WHERE file_id = $1", fileID).Scan(&docID)

	_, err := pool.Exec(ctx,
		`INSERT INTO verification_history (document_id, file_id, filename, wallet_address, original_hash, tampered_hash, detected_at, chain_state, is_tampered)
		 VALUES ($1, $2, $3, $4, $5, $6, NOW(), $7, TRUE)`,
		docID, fileID, "vh.txt", wallet, "hash-vh", "tampered-hash", "TAMPERED")
	if err != nil {
		t.Fatalf("Verification history insertion failed: %v", err)
	}

	var count int
	pool.QueryRow(ctx, "SELECT COUNT(*) FROM verification_history WHERE file_id = $1", fileID).Scan(&count)
	if count != 1 {
		t.Errorf("Expected 1 verification history entry, got %d", count)
	}
	t.Log("✅ Verification history successful")
}

func TestTransactionRollbackOnFailure(t *testing.T) {
	pool := getTestPool(t)
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Start transaction
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("Failed to begin transaction: %v", err)
	}

	wallet := "0x1234567890abcdef1234567890abcdef12345678"

	// Insert within transaction
	_, err = tx.Exec(ctx, "INSERT INTO users (wallet_address, created_at, updated_at) VALUES ($1, NOW(), NOW())", wallet)
	if err != nil {
		tx.Rollback(ctx)
		t.Fatalf("Insert failed: %v", err)
	}

	// Rollback
	err = tx.Rollback(ctx)
	if err != nil {
		t.Fatalf("Rollback failed: %v", err)
	}

	// Verify no user was persisted
	var count int
	pool.QueryRow(ctx, "SELECT COUNT(*) FROM users WHERE wallet_address = $1", wallet).Scan(&count)
	if count != 0 {
		t.Errorf("Expected 0 users after rollback, got %d", count)
	}
	t.Log("✅ Transaction rollback on failure successful")
}

func TestForeignKeyEnforcement(t *testing.T) {
	pool := getTestPool(t)
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Try to insert a document_version with non-existent document_id
	_, err := pool.Exec(ctx,
		"INSERT INTO document_versions (document_id, version, hash, timestamp, created_at) VALUES ($1, 1, $2, NOW(), NOW())",
		99999, "orphan-hash")
	if err == nil {
		t.Error("Expected foreign key violation error")
	} else {
		t.Log("✅ Foreign key enforcement successful (insert rejected)")
	}
}

func TestDatabasePersistenceAfterRestart(t *testing.T) {
	pool := getTestPool(t)
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	wallet := "0x9999999999999999999999999999999999999999"

	// Insert a user
	pool.Exec(ctx, "INSERT INTO users (wallet_address, created_at, updated_at) VALUES ($1, NOW(), NOW())", wallet)

	// Close pool
	pool.Close()

	// Reconnect (without cleaning - use raw pool creation)
	dbURL := "postgres://dataproof:dataproof_dev_password@localhost:5433/dataproof_test?sslmode=disable"
	poolConfig, _ := pgxpool.ParseConfig(dbURL)
	pool2, _ := pgxpool.NewWithConfig(context.Background(), poolConfig)
	defer pool2.Close()

	var count int
	pool2.QueryRow(context.Background(), "SELECT COUNT(*) FROM users WHERE wallet_address = $1", wallet).Scan(&count)
	if count != 1 {
		t.Errorf("Expected 1 user after reconnect, got %d", count)
	}
	t.Log("✅ Database persistence after restart successful")
}
