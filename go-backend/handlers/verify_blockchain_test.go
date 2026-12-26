package handlers

import (
	"bytes"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"

	"cryptovault/models"
	"cryptovault/utils"
)

func loadCryptoVaultABIForTest(t *testing.T) abi.ABI {
	t.Helper()
	if _, err := os.Stat("abi/CryptoVault.json"); os.IsNotExist(err) {
		_ = os.Chdir("..")
	}
	data, err := os.ReadFile("abi/CryptoVault.json")
	if err != nil {
		t.Fatalf("failed to read CryptoVault ABI: %v", err)
	}
	var parsed abi.ABI
	if err := json.Unmarshal(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), &parsed); err != nil {
		t.Fatalf("failed to parse CryptoVault ABI: %v", err)
	}
	return parsed
}

func newMockCryptoVaultRPC(t *testing.T, onChainHash string, exists bool, revoked bool, failRPC bool) *httptest.Server {
	t.Helper()
	parsedABI := loadCryptoVaultABIForTest(t)

	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failRPC {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		var req struct {
			ID     interface{} `json:"id"`
			Method string      `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/json")

		if !exists {
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"error": map[string]interface{}{
					"code":    -32000,
					"message": "execution reverted: File not found",
				},
			})
			return
		}

		packed, err := parsedABI.Methods["getFile"].Outputs.Pack(
			"FILE-TEST-1",
			"doc.txt",
			onChainHash,
			"QmTest",
			big.NewInt(128),
			big.NewInt(1700000000),
			common.HexToAddress("0xd05De6dd20B362571BbaF63ad50bee542125Ac09"),
			revoked,
			false,
			common.Address{},
		)
		if err != nil {
			t.Fatalf("failed to pack mock getFile output: %v", err)
		}

		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"result":  "0x" + common.Bytes2Hex(packed),
		})
	}))
}

func TestVerifyOnBlockchain_AuthoritativeProofAndDBTampering(t *testing.T) {
	origHash := strings.Repeat("a", 64)
	modHash := strings.Repeat("b", 64)
	vaultAddr := "0xB2882DB1A3eDe3342D277A6E3399afDE83150075"

	t.Run("Original document verification returns VERIFIED", func(t *testing.T) {
		srv := newMockCryptoVaultRPC(t, origHash, true, false, false)
		defer srv.Close()

		res, chainHash, used := verifyOnBlockchain(srv.URL, vaultAddr, "", "FILE-TEST-1", origHash, &models.FileRecord{}, true)
		if res.State != utils.VERIFIED {
			t.Fatalf("expected VERIFIED, got %s (err=%s)", res.State, res.Error)
		}
		if chainHash != origHash || used != vaultAddr {
			t.Fatalf("unexpected chainHash=%s used=%s", chainHash, used)
		}
	})

	t.Run("Modified document verification returns HASH_MISMATCH", func(t *testing.T) {
		srv := newMockCryptoVaultRPC(t, origHash, true, false, false)
		defer srv.Close()

		res, chainHash, _ := verifyOnBlockchain(srv.URL, vaultAddr, "", "FILE-TEST-1", modHash, &models.FileRecord{}, true)
		if res.State != utils.HASH_MISMATCH {
			t.Fatalf("expected HASH_MISMATCH, got %s", res.State)
		}
		if chainHash != origHash {
			t.Fatalf("expected authoritative on-chain hash %s, got %s", origHash, chainHash)
		}
	})

	t.Run("Database tampering cannot override on-chain proof", func(t *testing.T) {
		srv := newMockCryptoVaultRPC(t, origHash, true, false, false)
		defer srv.Close()

		// Attacker tampered DB original_hash to match modHash
		tamperedDBRecord := models.FileRecord{
			FileID:       "FILE-TEST-1",
			OriginalHash: modHash,
			Status:       "valid",
			ChainStatus:  "VERIFIED",
		}
		res, chainHash, _ := verifyOnBlockchain(srv.URL, vaultAddr, "", "FILE-TEST-1", modHash, &tamperedDBRecord, true)
		if res.State != utils.HASH_MISMATCH {
			t.Fatalf("expected HASH_MISMATCH despite tampered DB, got %s", res.State)
		}
		if chainHash != origHash {
			t.Fatalf("expected on-chain hash %s, got %s", origHash, chainHash)
		}
	})

	t.Run("Unregistered document returns NOT_REGISTERED", func(t *testing.T) {
		srv := newMockCryptoVaultRPC(t, "", false, false, false)
		defer srv.Close()

		res, _, _ := verifyOnBlockchain(srv.URL, vaultAddr, "", "FILE-UNREG", origHash, &models.FileRecord{}, false)
		if res.State != utils.NOT_REGISTERED {
			t.Fatalf("expected NOT_REGISTERED, got %s", res.State)
		}
	})

	t.Run("Pending confirmation returns PENDING", func(t *testing.T) {
		srv := newMockCryptoVaultRPC(t, "", false, false, false)
		defer srv.Close()

		rec := models.FileRecord{
			FileID:      "FILE-PEND",
			TxHash:      "0x" + strings.Repeat("f", 64),
			ChainStatus: "PENDING",
			Status:      "pending",
		}
		res, _, _ := verifyOnBlockchain(srv.URL, vaultAddr, "", "FILE-PEND", origHash, &rec, true)
		if res.State != utils.PENDING {
			t.Fatalf("expected PENDING, got %s", res.State)
		}
	})

	t.Run("Registration failed returns REGISTRATION_FAILED", func(t *testing.T) {
		srv := newMockCryptoVaultRPC(t, "", false, false, false)
		defer srv.Close()

		rec := models.FileRecord{
			FileID:      "FILE-FAIL",
			ChainStatus: "REGISTRATION_FAILED",
			Status:      "pending",
		}
		res, _, _ := verifyOnBlockchain(srv.URL, vaultAddr, "", "FILE-FAIL", origHash, &rec, true)
		if res.State != utils.REGISTRATION_FAILED {
			t.Fatalf("expected REGISTRATION_FAILED, got %s", res.State)
		}
	})

	t.Run("RPC unavailable returns NETWORK_UNAVAILABLE and never substitutes DB", func(t *testing.T) {
		srv := newMockCryptoVaultRPC(t, "", false, false, true)
		defer srv.Close()

		rec := models.FileRecord{
			FileID:       "FILE-TEST-1",
			OriginalHash: origHash,
			Status:       "valid",
		}
		res, _, _ := verifyOnBlockchain(srv.URL, vaultAddr, "", "FILE-TEST-1", origHash, &rec, true)
		if res.State != utils.NETWORK_UNAVAILABLE {
			t.Fatalf("expected NETWORK_UNAVAILABLE, got %s", res.State)
		}
	})
}
