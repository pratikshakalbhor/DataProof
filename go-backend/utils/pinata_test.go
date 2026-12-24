package utils

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	// Ensure deterministic encryption key for tests.
	_ = os.Setenv("ENCRYPTION_KEY", "0123456789abcdef0123456789abcdef")
	if err := InitEncryptionKey(); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

func mustEncrypt(t *testing.T, b []byte) []byte {
	t.Helper()
	if err := InitEncryptionKey(); err != nil {
		t.Fatalf("InitEncryptionKey failed: %v", err)
	}
	out, err := EncryptAES(b)
	if err != nil {
		t.Fatalf("EncryptAES failed: %v", err)
	}
	return out
}

func sha256HexLocal(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func TestFetchFromIPFSWithGateways_Success(t *testing.T) {
	plain := []byte("original document bytes")
	encrypted := mustEncrypt(t, plain)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "/ipfs/bafytestcid1234567890") {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(encrypted)
	}))
	defer srv.Close()

	got, err := FetchFromIPFSWithGateways("bafytestcid1234567890", []string{srv.URL})
	if err != nil {
		t.Fatalf("expected success, got error: %v", err)
	}
	if string(got) != string(plain) {
		t.Fatalf("decrypted content mismatch: got %q want %q", string(got), string(plain))
	}
	if sha256HexLocal(got) != sha256HexLocal(plain) {
		t.Fatalf("sha256 mismatch")
	}
}

func TestFetchFromIPFSWithGateways_StatusErrors(t *testing.T) {
	codes := []int{401, 403, 404, 429, 500}
	for _, code := range codes {
		code := code
		t.Run(http.StatusText(code), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(code)
				_, _ = w.Write([]byte("gateway error"))
			}))
			defer srv.Close()

			_, err := FetchFromIPFSWithGateways("bafytestcid1234567890", []string{srv.URL})
			if err == nil {
				t.Fatalf("expected error for status %d", code)
			}
			if !strings.Contains(err.Error(), "status") {
				t.Fatalf("expected status in error, got: %v", err)
			}
		})
	}
}

func TestFetchFromIPFSWithGateways_Timeout(t *testing.T) {
	old := os.Getenv("IPFS_FETCH_TIMEOUT_SECONDS")
	_ = os.Setenv("IPFS_FETCH_TIMEOUT_SECONDS", "1")
	defer os.Setenv("IPFS_FETCH_TIMEOUT_SECONDS", old)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(2 * time.Second)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("late"))
	}))
	defer srv.Close()

	_, err := FetchFromIPFSWithGateways("bafytestcid1234567890", []string{srv.URL})
	if err == nil {
		t.Fatalf("expected timeout error")
	}
}

func TestFetchFromIPFSWithGateways_InvalidCID(t *testing.T) {
	_, err := FetchFromIPFSWithGateways("bad cid!", []string{"http://127.0.0.1:1"})
	if err == nil {
		t.Fatal("expected invalid CID error")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "invalid cid") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestFetchFromIPFSWithGateways_CorruptedEncryptedBytes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("not-a-valid-aes-gcm-payload"))
	}))
	defer srv.Close()

	_, err := FetchFromIPFSWithGateways("bafytestcid1234567890", []string{srv.URL})
	if err == nil {
		t.Fatal("expected decryption error for corrupted bytes")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "decrypt") {
		t.Fatalf("expected decrypt error, got: %v", err)
	}
}

func TestFetchFromIPFSWithGateways_DecryptionFailureWrongKey(t *testing.T) {
	// Encrypt with a different key.
	old := os.Getenv("ENCRYPTION_KEY")
	_ = os.Setenv("ENCRYPTION_KEY", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	if err := InitEncryptionKey(); err != nil {
		t.Fatalf("init key: %v", err)
	}
	encrypted, err := EncryptAES([]byte("secret"))
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}

	// Restore test key.
	_ = os.Setenv("ENCRYPTION_KEY", old)
	_ = InitEncryptionKey()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(encrypted)
	}))
	defer srv.Close()

	_, err = FetchFromIPFSWithGateways("bafytestcid1234567890", []string{srv.URL})
	if err == nil {
		t.Fatal("expected decryption failure")
	}
}

func TestFetchFromIPFSWithGateways_FallbackToSecondGateway(t *testing.T) {
	plain := []byte("fallback works")
	encrypted := mustEncrypt(t, plain)

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("boom"))
	}))
	defer bad.Close()
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(encrypted)
	}))
	defer good.Close()

	got, err := FetchFromIPFSWithGateways("bafytestcid1234567890", []string{bad.URL, good.URL})
	if err != nil {
		t.Fatalf("expected fallback success, got: %v", err)
	}
	if string(got) != string(plain) {
		t.Fatalf("mismatch: %q", string(got))
	}
}
