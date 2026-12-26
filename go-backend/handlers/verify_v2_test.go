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

func loadV2ABIForTest(t *testing.T) abi.ABI {
	t.Helper()
	if _, err := os.Stat("abi/DataProofRegistryV2.json"); os.IsNotExist(err) {
		_ = os.Chdir("..")
	}
	data, err := os.ReadFile("abi/DataProofRegistryV2.json")
	if err != nil {
		t.Fatalf("failed to read DataProofRegistryV2 ABI: %v", err)
	}
	var parsed abi.ABI
	if err := json.Unmarshal(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), &parsed); err != nil {
		t.Fatalf("failed to parse DataProofRegistryV2 ABI: %v", err)
	}
	return parsed
}

func newMockV2RPC(
	t *testing.T,
	exists bool,
	docHashHex string,
	registrant string,
	issuer string,
	mode uint8,
	revoked bool,
	issuerActive bool,
) *httptest.Server {
	t.Helper()
	parsedABI := loadV2ABIForTest(t)

	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID interface{} `json:"id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/json")

		var hashBytes [32]byte
		copy(hashBytes[:], common.FromHex(docHashHex))

		packed, err := parsedABI.Methods["verifyProof"].Outputs.Pack(
			exists,
			hashBytes,
			common.HexToAddress(registrant),
			common.HexToAddress(issuer),
			mode,
			revoked,
			issuerActive,
			big.NewInt(1700000000),
			"FILE-V2-1",
			"QmV2Cid",
		)
		if err != nil {
			t.Fatalf("failed to pack verifyProof: %v", err)
		}

		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"result":  "0x" + common.Bytes2Hex(packed),
		})
	}))
}

func TestVerifyOnBlockchain_V2HybridModes(t *testing.T) {
	origHash := strings.Repeat("a", 64)
	modHash := strings.Repeat("b", 64)
	v2Addr := "0x1234567890123456789012345678901234567890"
	walletA := "0x1111111111111111111111111111111111111111"
	issuerAddr := "0x2222222222222222222222222222222222222222"
	proofID := "0x" + strings.Repeat("c", 64)

	t.Setenv("REGISTRY_V2_ADDRESS", v2Addr)

	t.Run("Personal self-registration returns VERIFIED with registrationMode=personal", func(t *testing.T) {
		srv := newMockV2RPC(t, true, origHash, walletA, common.Address{}.Hex(), 0, false, true)
		defer srv.Close()

		rec := models.FileRecord{FileID: "FILE-V2-1", RegistryVersion: "v2", ProofID: proofID}
		res, chainHash, used := verifyOnBlockchain(srv.URL, "", "", "FILE-V2-1", origHash, &rec, true)
		if res.State != utils.VERIFIED || rec.RegistrationMode != "personal" || rec.IsIssuerCert {
			t.Fatalf("unexpected personal V2 result: state=%s mode=%s isIssuer=%v", res.State, rec.RegistrationMode, rec.IsIssuerCert)
		}
		if chainHash != origHash || used != v2Addr {
			t.Fatalf("unexpected hash/contract: %s / %s", chainHash, used)
		}
	})

	t.Run("Authorized institutional certificate returns VERIFIED with registrationMode=institutional", func(t *testing.T) {
		srv := newMockV2RPC(t, true, origHash, issuerAddr, issuerAddr, 1, false, true)
		defer srv.Close()

		rec := models.FileRecord{FileID: "FILE-V2-2", RegistryVersion: "v2", ProofID: proofID}
		res, _, _ := verifyOnBlockchain(srv.URL, "", "", "FILE-V2-2", origHash, &rec, true)
		if res.State != utils.VERIFIED || rec.RegistrationMode != "institutional" || !rec.IsIssuerCert || !rec.IssuerActive {
			t.Fatalf("unexpected institutional V2 result: state=%s mode=%s isIssuer=%v active=%v",
				res.State, rec.RegistrationMode, rec.IsIssuerCert, rec.IssuerActive)
		}
	})

	t.Run("Inactive institutional issuer returns ISSUER_INACTIVE", func(t *testing.T) {
		srv := newMockV2RPC(t, true, origHash, issuerAddr, issuerAddr, 1, false, false)
		defer srv.Close()

		rec := models.FileRecord{FileID: "FILE-V2-3", RegistryVersion: "v2", ProofID: proofID}
		res, _, _ := verifyOnBlockchain(srv.URL, "", "", "FILE-V2-3", origHash, &rec, true)
		if res.State != utils.ISSUER_INACTIVE {
			t.Fatalf("expected ISSUER_INACTIVE, got %s", res.State)
		}
	})

	t.Run("Revoked V2 registration returns REVOKED", func(t *testing.T) {
		srv := newMockV2RPC(t, true, origHash, walletA, common.Address{}.Hex(), 0, true, true)
		defer srv.Close()

		rec := models.FileRecord{FileID: "FILE-V2-4", RegistryVersion: "v2", ProofID: proofID}
		res, _, _ := verifyOnBlockchain(srv.URL, "", "", "FILE-V2-4", origHash, &rec, true)
		if res.State != utils.REVOKED {
			t.Fatalf("expected REVOKED, got %s", res.State)
		}
	})

	t.Run("Modified document & DB tampering cannot override V2 on-chain proof", func(t *testing.T) {
		srv := newMockV2RPC(t, true, origHash, walletA, common.Address{}.Hex(), 0, false, true)
		defer srv.Close()

		rec := models.FileRecord{
			FileID:          "FILE-V2-5",
			RegistryVersion: "v2",
			ProofID:         proofID,
			OriginalHash:    modHash, // tampered DB hash
		}
		res, chainHash, _ := verifyOnBlockchain(srv.URL, "", "", "FILE-V2-5", modHash, &rec, true)
		if res.State != utils.HASH_MISMATCH || chainHash != origHash {
			t.Fatalf("expected HASH_MISMATCH with on-chain hash %s, got state=%s hash=%s", origHash, res.State, chainHash)
		}
	})

	t.Run("Two wallets with same fileId and different hashes verify independently via getProofByFileIdAndRegistrant", func(t *testing.T) {
		walletB := "0x3333333333333333333333333333333333333333"
		parsedABI := loadV2ABIForTest(t)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				ID     interface{}   `json:"id"`
				Params []interface{} `json:"params"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			w.Header().Set("Content-Type", "application/json")

			callObj, _ := req.Params[0].(map[string]interface{})
			callDataHex, _ := callObj["input"].(string)
			if callDataHex == "" {
				callDataHex, _ = callObj["data"].(string)
			}
			callBytes := common.FromHex(strings.TrimPrefix(callDataHex, "0x"))
			if len(callBytes) < 4 {
				t.Fatalf("invalid call data: %q", callDataHex)
			}

			method, err := parsedABI.MethodById(callBytes[:4])
			if err != nil {
				t.Fatalf("unknown method selector: %v", err)
			}
			if method.Name != "getProofByFileIdAndRegistrant" {
				t.Fatalf("expected getProofByFileIdAndRegistrant, got %s", method.Name)
			}
			args, err := method.Inputs.Unpack(callBytes[4:])
			if err != nil {
				t.Fatalf("unpack args failed: %v", err)
			}
			reqRegistrant, _ := args[1].(common.Address)

			var docHash [32]byte
			var pid [32]byte
			if strings.EqualFold(reqRegistrant.Hex(), walletA) {
				copy(docHash[:], common.FromHex(origHash))
				pid[0] = 0x01
			} else {
				copy(docHash[:], common.FromHex(modHash))
				pid[0] = 0x02
			}

			packed, err := method.Outputs.Pack(
				pid, docHash, reqRegistrant, common.Address{}, uint8(0), false, true, big.NewInt(1700000000), "QmScoped",
			)
			if err != nil {
				t.Fatalf("pack output failed: %v", err)
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  "0x" + common.Bytes2Hex(packed),
			})
		}))
		defer srv.Close()

		// Wallet A registered origHash under SHARED-FILE-ID
		recA := models.FileRecord{FileID: "SHARED-FILE-ID", RegistryVersion: "v2", RegistrantAddress: walletA, RegistrationMode: "personal"}
		resAValid, _, _ := verifyOnBlockchain(srv.URL, "", "", "SHARED-FILE-ID", origHash, &recA, true)
		if resAValid.State != utils.VERIFIED {
			t.Fatalf("expected Wallet A origHash VERIFIED, got %s", resAValid.State)
		}
		recATamp := models.FileRecord{FileID: "SHARED-FILE-ID", RegistryVersion: "v2", RegistrantAddress: walletA, RegistrationMode: "personal"}
		resATamp, _, _ := verifyOnBlockchain(srv.URL, "", "", "SHARED-FILE-ID", modHash, &recATamp, true)
		if resATamp.State != utils.HASH_MISMATCH {
			t.Fatalf("expected Wallet A modHash HASH_MISMATCH, got %s", resATamp.State)
		}

		// Wallet B registered modHash under the exact same SHARED-FILE-ID
		recB := models.FileRecord{FileID: "SHARED-FILE-ID", RegistryVersion: "v2", RegistrantAddress: walletB, RegistrationMode: "personal"}
		resBValid, _, _ := verifyOnBlockchain(srv.URL, "", "", "SHARED-FILE-ID", modHash, &recB, true)
		if resBValid.State != utils.VERIFIED {
			t.Fatalf("expected Wallet B modHash VERIFIED, got %s", resBValid.State)
		}
		recBTamp := models.FileRecord{FileID: "SHARED-FILE-ID", RegistryVersion: "v2", RegistrantAddress: walletB, RegistrationMode: "personal"}
		resBTamp, _, _ := verifyOnBlockchain(srv.URL, "", "", "SHARED-FILE-ID", origHash, &recBTamp, true)
		if resBTamp.State != utils.HASH_MISMATCH {
			t.Fatalf("expected Wallet B origHash HASH_MISMATCH, got %s", resBTamp.State)
		}
	})
}
