package handlers

import (
	"os"
	"path/filepath"
	"testing"

	"cryptovault/models"
	"cryptovault/utils"
)

// Regression: ForensicCompare readOriginalBytes must resolve local-only files
// (encrypted_url "local-vault://...") instead of returning 404.
func TestRegressionReadOriginalBytesLocalVault(t *testing.T) {
	vaultName := "regression-localvault.txt"
	vaultPath := filepath.Join("vault", vaultName)
	plaintext := []byte("regression test original plaintext")
	if err := os.MkdirAll("vault", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(vaultPath, plaintext, 0644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(vaultPath) })

	record := models.FileRecord{
		IpfsCID:      "local-only-abcdef123456",
		EncryptedURL: "local-vault://" + vaultName,
	}
	got, err := readOriginalBytes(record)
	if err != nil {
		t.Fatalf("readOriginalBytes returned error: %v", err)
	}
	if string(got) != string(plaintext) {
		t.Fatalf("bytes mismatch: got %q want %q", string(got), string(plaintext))
	}
}

// Regression: readOriginalBytes must resolve the derived backup path for legacy records
// whose backup_path/vault_path columns are empty.
func TestRegressionReadOriginalBytesDerivedBackup(t *testing.T) {
	fileID := "FILE-REGRESSION-DERIVED"
	ext := ".txt"
	plaintext := []byte("regression derived backup plaintext")
	// Initialize encryption key for EncryptAES/DecryptAES
	os.Setenv("ENCRYPTION_KEY", "01234567890123456789012345678901")
	_ = utils.InitEncryptionKey()
	enc, err := utils.EncryptAES(plaintext)
	if err != nil {
		t.Fatal(err)
	}
	backupDir := "backup"
	if err := os.MkdirAll(backupDir, 0755); err != nil {
		t.Fatal(err)
	}
	backupPath := filepath.Join(backupDir, fileID+"_original"+ext)
	if err := os.WriteFile(backupPath, enc, 0644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(backupPath) })

	record := models.FileRecord{
		FileID:   fileID,
		Filename: "original" + ext,
		IpfsCID:  "local-only-derived",
	}
	got, err := readOriginalBytes(record)
	if err != nil {
		t.Fatalf("readOriginalBytes returned error: %v", err)
	}
	if string(got) != string(plaintext) {
		t.Fatalf("bytes mismatch: got %q want %q", string(got), string(plaintext))
	}
}

// Regression: readOriginalBytes must return an error (not panic) when no source is available,
// so forensic-compare returns a clean 404 instead of a 500.
func TestRegressionReadOriginalBytesMissing(t *testing.T) {
	record := models.FileRecord{
		FileID:       "FILE-REGRESSION-NONEXISTENT",
		Filename:     "nope.txt",
		IpfsCID:      "local-only-missing",
		EncryptedURL: "",
	}
	got, err := readOriginalBytes(record)
	if err == nil {
		t.Fatalf("expected error for missing original, got %d bytes", len(got))
	}
}
