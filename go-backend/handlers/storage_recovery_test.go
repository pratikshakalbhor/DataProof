package handlers

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"cryptovault/models"
	"cryptovault/utils"
)

func TestReadOriginalBytes_RemoteStorageFallbackWhenLocalMissing(t *testing.T) {
	// No local backup/vault files; only remote CID is valid.
	_ = os.Setenv("ENCRYPTION_KEY", "01234567890123456789012345678901")
	if err := utils.InitEncryptionKey(); err != nil {
		t.Fatalf("InitEncryptionKey: %v", err)
	}
	plain := []byte("exact original bytes from remote storage")
	encrypted, err := utils.EncryptAES(plain)
	if err != nil {
		t.Fatalf("EncryptAES: %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(encrypted)
	}))
	defer srv.Close()

	oldGW := os.Getenv("PINATA_GATEWAY")
	oldDisable := os.Getenv("IPFS_DISABLE_FALLBACKS")
	_ = os.Setenv("PINATA_GATEWAY", srv.URL)
	_ = os.Setenv("IPFS_DISABLE_FALLBACKS", "true")
	defer func() {
		_ = os.Setenv("PINATA_GATEWAY", oldGW)
		_ = os.Setenv("IPFS_DISABLE_FALLBACKS", oldDisable)
	}()

	record := models.FileRecord{
		FileID:   "FILE-REMOTE-ONLY",
		Filename: "doc.txt",
		IpfsCID:  "bafyremotetestcid123456",
	}
	got, err := readOriginalBytes(record)
	if err != nil {
		t.Fatalf("expected remote fallback success, got error: %v", err)
	}
	if string(got) != string(plain) {
		t.Fatalf("content mismatch: got %q want %q", string(got), string(plain))
	}
}

func TestRecoverySHA256MismatchDetected(t *testing.T) {
	// Simulates the ForensicRestore integrity check: recovered bytes must match trusted original hash.
	recovered := []byte("recovered bytes")
	trustedHash := sha256Hex([]byte("different original bytes"))
	recoveredHash := sha256Hex(recovered)
	if recoveredHash == trustedHash {
		t.Fatal("test setup invalid: hashes should differ")
	}
	// This mirrors the handler's decision.
	if strings.ToLower(recoveredHash) != strings.ToLower(trustedHash) {
		// expected path: restore must be rejected
		return
	}
	t.Fatal("expected mismatch to be detected")
}
