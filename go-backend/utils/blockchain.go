package utils

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/ethclient"
)

// ChainVerificationState represents the result of an on-chain verification attempt.
type ChainVerificationState string

const (
	// VERIFIED — the hash exists on-chain and matches the expected record
	VERIFIED ChainVerificationState = "VERIFIED"
	// HASH_MISMATCH — the document hash differs from the on-chain record
	HASH_MISMATCH ChainVerificationState = "HASH_MISMATCH"
	// REVOKED — the on-chain record has been revoked
	REVOKED ChainVerificationState = "REVOKED"
	// NOT_REGISTERED — no on-chain record exists for this hash
	NOT_REGISTERED ChainVerificationState = "NOT_REGISTERED"
	// PENDING — transaction submitted but not yet confirmed
	PENDING ChainVerificationState = "PENDING"
	// UNVERIFIED — verification was attempted but result is inconclusive
	UNVERIFIED ChainVerificationState = "UNVERIFIED"
	// NETWORK_UNAVAILABLE — RPC call failed; blockchain could not be consulted
	NETWORK_UNAVAILABLE ChainVerificationState = "NETWORK_UNAVAILABLE"
	// REGISTRATION_FAILED — on-chain registration failed or was rejected
	REGISTRATION_FAILED ChainVerificationState = "REGISTRATION_FAILED"
	// ISSUER_INACTIVE — institutional certificate whose issuer is no longer active
	ISSUER_INACTIVE ChainVerificationState = "ISSUER_INACTIVE"
)

// isContractRevertError distinguishes an EVM contract revert from an RPC/network error.
func isContractRevertError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "revert") ||
		strings.Contains(msg, "file not found") ||
		strings.Contains(msg, "file revoked") ||
		strings.Contains(msg, "execution reverted")
}

// NetworkNameFromEnv returns a human-readable network label based on CHAIN_ID.
func NetworkNameFromEnv() string {
	switch strings.TrimSpace(os.Getenv("CHAIN_ID")) {
	case "31337":
		return "Hardhat Localhost (31337)"
	case "11155111", "":
		return "Ethereum Sepolia Testnet"
	default:
		return "Ethereum Network (" + strings.TrimSpace(os.Getenv("CHAIN_ID")) + ")"
	}
}

// ChainVerificationResult holds the complete on-chain verification outcome.
type ChainVerificationResult struct {
	State       ChainVerificationState `json:"state"`
	Exists      bool                   `json:"exists"`
	Valid       bool                   `json:"valid"`
	Owner       string                 `json:"owner,omitempty"`
	IPFSCID     string                 `json:"ipfsCID,omitempty"`
	Signer      string                 `json:"signer,omitempty"`
	Timestamp   uint64                 `json:"timestamp,omitempty"`
	BlockHash   string                 `json:"blockHash,omitempty"`
	BlockNumber uint64                 `json:"blockNumber,omitempty"`
	TxHash      string                 `json:"txHash,omitempty"`
	Error       string                 `json:"error,omitempty"`
	Network     string                 `json:"network,omitempty"`
}

// ContractCallResult is a generic result from a smart contract read call.
type ContractCallResult struct {
	Success bool        `json:"success"`
	Data    interface{} `json:"data,omitempty"`
	Error   string      `json:"error,omitempty"`
}

// FileRegistryReader provides read-only access to the FileRegistry contract.
type FileRegistryReader struct {
	client       *ethclient.Client
	contractABI  abi.ABI
	contractAddr common.Address
}

// NewFileRegistryReader creates a reader for the FileRegistry contract.
func NewFileRegistryReader(rpcURL, contractAddrStr string) (*FileRegistryReader, error) {
	if rpcURL == "" {
		return nil, fmt.Errorf("RPC_URL is required")
	}
	if contractAddrStr == "" {
		return nil, fmt.Errorf("FILE_REGISTRY_ADDRESS is required")
	}

	client, err := ethclient.Dial(rpcURL)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to Ethereum RPC: %w", err)
	}

	abiData, err := os.ReadFile("abi/FileRegistry.json")
	if err != nil {
		client.Close()
		return nil, fmt.Errorf("failed to read FileRegistry ABI: %w", err)
	}

	var contractABI abi.ABI
	if err := json.Unmarshal(bytes.TrimPrefix(abiData, []byte("\xef\xbb\xbf")), &contractABI); err != nil {
		client.Close()
		return nil, fmt.Errorf("failed to parse FileRegistry ABI: %w", err)
	}

	return &FileRegistryReader{
		client:       client,
		contractABI:  contractABI,
		contractAddr: common.HexToAddress(contractAddrStr),
	}, nil
}

// Close releases the RPC client connection.
func (r *FileRegistryReader) Close() {
	if r.client != nil {
		r.client.Close()
	}
}

// VerifyHash checks whether a file hash is registered on-chain.
// Returns a ChainVerificationResult with the appropriate state.
// If the RPC call fails, state is NETWORK_UNAVAILABLE and error is set.
func (r *FileRegistryReader) VerifyHash(fileHash string) (*ChainVerificationResult, error) {

	// Normalize hash: strip 0x prefix for contract call
	hash := strings.TrimPrefix(strings.ToLower(fileHash), "0x")

	// Check existence first (view call, no gas cost)
	existsData, err := r.contractABI.Pack("fileExists", hash)
	if err != nil {
		return nil, fmt.Errorf("failed to pack fileExists call: %w", err)
	}

	existsResult, err := r.client.CallContract(context.Background(), ethereum.CallMsg{
		To:   &r.contractAddr,
		Data: existsData,
	}, nil)
	if err != nil {
		return &ChainVerificationResult{
			State:   NETWORK_UNAVAILABLE,
			Error:   fmt.Sprintf("RPC call failed: %v", err),
			Network: "ethereum",
		}, nil
	}

	existsUnpacked, err := r.contractABI.Unpack("fileExists", existsResult)
	if err != nil {
		return nil, fmt.Errorf("failed to unpack fileExists result: %w", err)
	}

	existsBool, ok := existsUnpacked[0].(bool)
	if !ok || !existsBool {
		return &ChainVerificationResult{
			State:   NOT_REGISTERED,
			Exists:  false,
			Valid:   false,
			Network: "ethereum",
		}, nil
	}

	// Hash exists — fetch full details via verifyFile
	verifyData, err := r.contractABI.Pack("verifyFile", hash)
	if err != nil {
		return nil, fmt.Errorf("failed to pack verifyFile call: %w", err)
	}

	verifyResult, err := r.client.CallContract(context.Background(), ethereum.CallMsg{
		To:   &r.contractAddr,
		Data: verifyData,
	}, nil)
	if err != nil {
		return &ChainVerificationResult{
			State:   NETWORK_UNAVAILABLE,
			Error:   fmt.Sprintf("RPC call failed: %v", err),
			Exists:  true,
			Network: "ethereum",
		}, nil
	}

	verifyUnpacked, err := r.contractABI.Unpack("verifyFile", verifyResult)
	if err != nil {
		return nil, fmt.Errorf("failed to unpack verifyFile result: %w", err)
	}

	// Solidity returns: (bool valid, address owner, string ipfsCID, address signer, uint256 timestamp)
	valid, _ := verifyUnpacked[0].(bool)
	owner, _ := verifyUnpacked[1].(common.Address)
	ipfsCID, _ := verifyUnpacked[2].(string)
	signer, _ := verifyUnpacked[3].(common.Address)
	timestamp, _ := verifyUnpacked[4].(uint64)

	state := VERIFIED
	if !valid {
		state = HASH_MISMATCH
	}

	return &ChainVerificationResult{
		State:     state,
		Exists:    true,
		Valid:     valid,
		Owner:     strings.ToLower(owner.Hex()),
		IPFSCID:   ipfsCID,
		Signer:    strings.ToLower(signer.Hex()),
		Timestamp: timestamp,
		Network:   "ethereum",
	}, nil
}

// CryptoVaultReader provides read access to the CryptoVault contract.
type CryptoVaultReader struct {
	client       *ethclient.Client
	contractABI  abi.ABI
	contractAddr common.Address
}

// NewCryptoVaultReader creates a reader for the CryptoVault contract.
func NewCryptoVaultReader(rpcURL, contractAddrStr string) (*CryptoVaultReader, error) {
	if rpcURL == "" {
		return nil, fmt.Errorf("RPC_URL is required")
	}
	if contractAddrStr == "" {
		return nil, fmt.Errorf("CRYPTO_VAULT_ADDRESS is required")
	}

	client, err := ethclient.Dial(rpcURL)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to Ethereum RPC: %w", err)
	}

	abiData, err := os.ReadFile("abi/CryptoVault.json")
	if err != nil {
		client.Close()
		return nil, fmt.Errorf("failed to read CryptoVault ABI: %w", err)
	}

	var contractABI abi.ABI
	if err := json.Unmarshal(bytes.TrimPrefix(abiData, []byte("\xef\xbb\xbf")), &contractABI); err != nil {
		client.Close()
		return nil, fmt.Errorf("failed to parse CryptoVault ABI: %w", err)
	}

	return &CryptoVaultReader{
		client:       client,
		contractABI:  contractABI,
		contractAddr: common.HexToAddress(contractAddrStr),
	}, nil
}

// Close releases the RPC client connection.
func (r *CryptoVaultReader) Close() {
	if r.client != nil {
		r.client.Close()
	}
}

// GetFile retrieves a file record from CryptoVault by fileId.
// Distinguishes contract "File not found" reverts from RPC/network errors.
func (r *CryptoVaultReader) GetFile(fileID string) (exists bool, fileHash string, isRevoked bool, owner string, timestamp uint64, err error) {
	data, err := r.contractABI.Pack("getFile", fileID)
	if err != nil {
		return false, "", false, "", 0, fmt.Errorf("failed to pack getFile: %w", err)
	}

	ctx, cancel := WithRPCTimeout(10 * time.Second)
	defer cancel()

	result, err := r.client.CallContract(ctx, ethereum.CallMsg{
		To:   &r.contractAddr,
		Data: data,
	}, nil)
	if err != nil {
		if isContractRevertError(err) {
			// Contract reverted with "File not found"
			return false, "", false, "", 0, nil
		}
		return false, "", false, "", 0, fmt.Errorf("RPC call failed: %w", err)
	}

	unpacked, err := r.contractABI.Unpack("getFile", result)
	if err != nil {
		return false, "", false, "", 0, fmt.Errorf("failed to unpack getFile: %w", err)
	}

	// Returns: (fileId, filename, fileHash, ipfsCID, fileSize, timestamp, owner, isRevoked, isIssuerCert, issuerAddress)
	if len(unpacked) >= 8 {
		fileHash, _ = unpacked[2].(string)
		if tsBig, ok := unpacked[5].(*big.Int); ok && tsBig != nil {
			timestamp = tsBig.Uint64()
		}
		ownerAddr, _ := unpacked[6].(common.Address)
		isRevoked, _ = unpacked[7].(bool)
		return true, strings.ToLower(strings.TrimPrefix(fileHash, "0x")), isRevoked, strings.ToLower(ownerAddr.Hex()), timestamp, nil
	}

	return false, "", false, "", 0, nil
}

// TransactionReceipt returns the receipt for a transaction hash.
func (r *CryptoVaultReader) TransactionReceipt(txHash common.Hash) (*types.Receipt, error) {
	ctx, cancel := WithRPCTimeout(10 * time.Second)
	defer cancel()
	return r.client.TransactionReceipt(ctx, txHash)
}

// ValidateBlockchainStartup verifies at startup that the configured RPC node
// matches expectedChainID and that contractAddr has deployed bytecode.
// Returns (reachable, error). If RPC is unreachable, reachable is false.
func ValidateBlockchainStartup(rpcURL, contractAddrStr string, expectedChainID uint64) (bool, error) {
	if rpcURL == "" {
		return false, fmt.Errorf("RPC_URL is not configured")
	}
	client, err := ethclient.Dial(rpcURL)
	if err != nil {
		return false, fmt.Errorf("RPC dial failed: %w", err)
	}
	defer client.Close()

	ctx, cancel := WithRPCTimeout(8 * time.Second)
	defer cancel()

	chainID, err := client.ChainID(ctx)
	if err != nil {
		return false, fmt.Errorf("RPC eth_chainId failed: %w", err)
	}
	if expectedChainID > 0 && chainID.Uint64() != expectedChainID {
		return true, fmt.Errorf("RPC chainId mismatch: expected %d, got %d", expectedChainID, chainID.Uint64())
	}

	if contractAddrStr != "" {
		code, err := client.CodeAt(ctx, common.HexToAddress(contractAddrStr), nil)
		if err != nil {
			return false, fmt.Errorf("RPC eth_getCode failed: %w", err)
		}
		if len(code) == 0 {
			return true, fmt.Errorf("no contract bytecode deployed at %s on chainId %d", contractAddrStr, chainID.Uint64())
		}
	}

	return true, nil
}

// VerifyFileOnCryptoVault retrieves the authoritative on-chain record for fileID
// and compares currentHash against the on-chain fileHash.
func (r *CryptoVaultReader) VerifyFileOnCryptoVault(fileID, currentHash string) (exists bool, isMatch bool, onChainHash string, isRevoked bool, owner string, timestamp uint64, err error) {
	exists, fileHash, revoked, recOwner, ts, gErr := r.GetFile(fileID)
	if gErr != nil {
		return false, false, "", false, "", 0, gErr
	}
	if !exists {
		return false, false, "", false, "", 0, nil
	}
	normalizedCurrent := strings.ToLower(strings.TrimPrefix(currentHash, "0x"))
	match := !revoked && fileHash != "" && fileHash == normalizedCurrent
	return true, match, fileHash, revoked, recOwner, ts, nil
}

// TimeoutDialContext creates a context with timeout for RPC calls.
func WithRPCTimeout(timeout time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), timeout)
}

// MerkleBatchReader provides read-only access to the MerkleBatchRegistry contract.
type MerkleBatchReader struct {
	client       *ethclient.Client
	contractABI  abi.ABI
	contractAddr common.Address
}

// NewMerkleBatchReader creates a reader for the MerkleBatchRegistry contract.
func NewMerkleBatchReader(rpcURL, contractAddrStr string) (*MerkleBatchReader, error) {
	if rpcURL == "" {
		return nil, fmt.Errorf("RPC_URL is required")
	}
	if contractAddrStr == "" {
		return nil, fmt.Errorf("MERKLE_BATCH_REGISTRY_ADDRESS is required")
	}

	client, err := ethclient.Dial(rpcURL)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to Ethereum RPC: %w", err)
	}

	abiData, err := os.ReadFile("abi/MerkleBatchRegistry.json")
	if err != nil {
		client.Close()
		return nil, fmt.Errorf("failed to read MerkleBatchRegistry ABI: %w", err)
	}

	var contractABI abi.ABI
	if err := json.Unmarshal(bytes.TrimPrefix(abiData, []byte("\xef\xbb\xbf")), &contractABI); err != nil {
		client.Close()
		return nil, fmt.Errorf("failed to parse MerkleBatchRegistry ABI: %w", err)
	}

	return &MerkleBatchReader{
		client:       client,
		contractABI:  contractABI,
		contractAddr: common.HexToAddress(contractAddrStr),
	}, nil
}

// Close releases the RPC client connection.
func (r *MerkleBatchReader) Close() {
	if r.client != nil {
		r.client.Close()
	}
}

// BatchExists returns whether a batch is registered and active on-chain.
func (r *MerkleBatchReader) BatchExists(batchId string) (registered, active bool, err error) {
	data, err := r.contractABI.Pack("batchExists", common.HexToHash(batchId))
	if err != nil {
		return false, false, fmt.Errorf("failed to pack batchExists: %w", err)
	}
	result, err := r.client.CallContract(context.Background(), ethereum.CallMsg{
		To:   &r.contractAddr,
		Data: data,
	}, nil)
	if err != nil {
		return false, false, fmt.Errorf("batchExists RPC call failed: %w", err)
	}
	unpacked, err := r.contractABI.Unpack("batchExists", result)
	if err != nil {
		return false, false, fmt.Errorf("failed to unpack batchExists: %w", err)
	}
	if len(unpacked) >= 2 {
		registered, _ = unpacked[0].(bool)
		active, _ = unpacked[1].(bool)
	}
	return registered, active, nil
}

// GetBatch returns the on-chain batch record for batchId.
func (r *MerkleBatchReader) GetBatch(batchId string) (root, issuer string, timestamp, docCount uint64, registered, active bool, err error) {
	data, err := r.contractABI.Pack("getBatch", common.HexToHash(batchId))
	if err != nil {
		return "", "", 0, 0, false, false, fmt.Errorf("failed to pack getBatch: %w", err)
	}
	result, err := r.client.CallContract(context.Background(), ethereum.CallMsg{
		To:   &r.contractAddr,
		Data: data,
	}, nil)
	if err != nil {
		return "", "", 0, 0, false, false, fmt.Errorf("getBatch RPC call failed: %w", err)
	}
	unpacked, err := r.contractABI.Unpack("getBatch", result)
	if err != nil {
		return "", "", 0, 0, false, false, fmt.Errorf("failed to unpack getBatch: %w", err)
	}
	if len(unpacked) < 7 {
		return "", "", 0, 0, false, false, fmt.Errorf("unexpected getBatch result length: %d", len(unpacked))
	}
	rootBytes, _ := unpacked[1].([32]byte)
	root = common.BytesToHash(rootBytes[:]).Hex()
	issuerAddr, _ := unpacked[2].(common.Address)
	issuer = strings.ToLower(issuerAddr.Hex())
	timestamp = unpacked[3].(*big.Int).Uint64()
	docCount = unpacked[4].(*big.Int).Uint64()
	registered, _ = unpacked[5].(bool)
	active, _ = unpacked[6].(bool)
	return root, issuer, timestamp, docCount, registered, active, nil
}

// IsAuthorizedIssuer reports whether addr is an authorized issuer on-chain.
func (r *MerkleBatchReader) IsAuthorizedIssuer(addr string) (bool, error) {
	data, err := r.contractABI.Pack("isAuthorizedIssuer", common.HexToAddress(addr))
	if err != nil {
		return false, fmt.Errorf("failed to pack isAuthorizedIssuer: %w", err)
	}
	result, err := r.client.CallContract(context.Background(), ethereum.CallMsg{
		To:   &r.contractAddr,
		Data: data,
	}, nil)
	if err != nil {
		return false, fmt.Errorf("isAuthorizedIssuer RPC call failed: %w", err)
	}
	unpacked, err := r.contractABI.Unpack("isAuthorizedIssuer", result)
	if err != nil {
		return false, fmt.Errorf("failed to unpack isAuthorizedIssuer: %w", err)
	}
	if len(unpacked) >= 1 {
		if b, ok := unpacked[0].(bool); ok {
			return b, nil
		}
	}
	return false, nil
}

// TransactionReceipt returns the receipt for a transaction hash.
func (r *MerkleBatchReader) TransactionReceipt(txHash common.Hash) (*types.Receipt, error) {
	return r.client.TransactionReceipt(context.Background(), txHash)
}

// TransactionByHash returns the transaction for a hash.
func (r *MerkleBatchReader) TransactionByHash(txHash common.Hash) (*types.Transaction, bool, error) {
	return r.client.TransactionByHash(context.Background(), txHash)
}

// ─── DataProofRegistryV2Reader ───────────────────────────────────────

// V2ProofResult holds an authoritative proof record read from DataProofRegistryV2.
type V2ProofResult struct {
	Exists       bool
	ProofID      string
	DocHash      string
	Registrant   string
	Issuer       string
	Mode         uint8 // 0 = PERSONAL, 1 = INSTITUTIONAL
	Revoked      bool
	IssuerActive bool
	Timestamp    uint64
	FileID       string
	IPFSCID      string
}

// RegistryV2Reader provides read-only access to DataProofRegistryV2.
type RegistryV2Reader struct {
	client       *ethclient.Client
	contractABI  abi.ABI
	contractAddr common.Address
}

// NewRegistryV2Reader creates a reader for DataProofRegistryV2.
func NewRegistryV2Reader(rpcURL, contractAddrStr string) (*RegistryV2Reader, error) {
	if rpcURL == "" {
		return nil, fmt.Errorf("RPC_URL is required")
	}
	if contractAddrStr == "" {
		return nil, fmt.Errorf("REGISTRY_V2_ADDRESS is required")
	}
	client, err := ethclient.Dial(rpcURL)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to Ethereum RPC: %w", err)
	}
	abiData, err := os.ReadFile("abi/DataProofRegistryV2.json")
	if err != nil {
		client.Close()
		return nil, fmt.Errorf("failed to read DataProofRegistryV2 ABI: %w", err)
	}
	var contractABI abi.ABI
	if err := json.Unmarshal(bytes.TrimPrefix(abiData, []byte("\xef\xbb\xbf")), &contractABI); err != nil {
		client.Close()
		return nil, fmt.Errorf("failed to parse DataProofRegistryV2 ABI: %w", err)
	}
	return &RegistryV2Reader{
		client:       client,
		contractABI:  contractABI,
		contractAddr: common.HexToAddress(contractAddrStr),
	}, nil
}

// Close releases the RPC client connection.
func (r *RegistryV2Reader) Close() {
	if r.client != nil {
		r.client.Close()
	}
}

// VerifyProof reads an authoritative proof record from DataProofRegistryV2 by proofId.
func (r *RegistryV2Reader) VerifyProof(proofID string) (*V2ProofResult, error) {
	data, err := r.contractABI.Pack("verifyProof", common.HexToHash(proofID))
	if err != nil {
		return nil, fmt.Errorf("failed to pack verifyProof: %w", err)
	}
	ctx, cancel := WithRPCTimeout(10 * time.Second)
	defer cancel()

	raw, err := r.client.CallContract(ctx, ethereum.CallMsg{
		To:   &r.contractAddr,
		Data: data,
	}, nil)
	if err != nil {
		return nil, fmt.Errorf("verifyProof RPC call failed: %w", err)
	}
	unpacked, err := r.contractABI.Unpack("verifyProof", raw)
	if err != nil {
		return nil, fmt.Errorf("failed to unpack verifyProof: %w", err)
	}
	if len(unpacked) < 10 {
		return nil, fmt.Errorf("unexpected verifyProof result length: %d", len(unpacked))
	}

	exists, _ := unpacked[0].(bool)
	if !exists {
		return &V2ProofResult{Exists: false, ProofID: strings.ToLower(proofID)}, nil
	}
	docHashBytes, _ := unpacked[1].([32]byte)
	regAddr, _ := unpacked[2].(common.Address)
	issAddr, _ := unpacked[3].(common.Address)
	mode, _ := unpacked[4].(uint8)
	revoked, _ := unpacked[5].(bool)
	issuerActive, _ := unpacked[6].(bool)
	var ts uint64
	if tsBig, ok := unpacked[7].(*big.Int); ok && tsBig != nil {
		ts = tsBig.Uint64()
	}
	fid, _ := unpacked[8].(string)
	cid, _ := unpacked[9].(string)

	return &V2ProofResult{
		Exists:       true,
		ProofID:      strings.ToLower(proofID),
		DocHash:      strings.ToLower(common.Bytes2Hex(docHashBytes[:])),
		Registrant:   strings.ToLower(regAddr.Hex()),
		Issuer:       strings.ToLower(issAddr.Hex()),
		Mode:         mode,
		Revoked:      revoked,
		IssuerActive: issuerActive,
		Timestamp:    ts,
		FileID:       fid,
		IPFSCID:      cid,
	}, nil
}

// GetProofByFileId reads a V2 proof record by global fileId (legacy fallback only).
func (r *RegistryV2Reader) GetProofByFileId(fileID string) (*V2ProofResult, error) {
	return r.callFileIdLookup("getProofByFileId", fileID, fileID)
}

// GetProofByFileIdAndRegistrant reads an authoritative V2 proof record scoped by
// fileId, registrant wallet, and registration mode (0 = personal, 1 = institutional).
func (r *RegistryV2Reader) GetProofByFileIdAndRegistrant(fileID, registrant string, mode uint8) (*V2ProofResult, error) {
	return r.callFileIdLookup("getProofByFileIdAndRegistrant", fileID, fileID, common.HexToAddress(registrant), mode)
}

func (r *RegistryV2Reader) callFileIdLookup(method, fileID string, args ...interface{}) (*V2ProofResult, error) {
	data, err := r.contractABI.Pack(method, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to pack %s: %w", method, err)
	}
	ctx, cancel := WithRPCTimeout(10 * time.Second)
	defer cancel()

	raw, err := r.client.CallContract(ctx, ethereum.CallMsg{
		To:   &r.contractAddr,
		Data: data,
	}, nil)
	if err != nil {
		return nil, fmt.Errorf("%s RPC call failed: %w", method, err)
	}
	unpacked, err := r.contractABI.Unpack(method, raw)
	if err != nil {
		return nil, fmt.Errorf("failed to unpack %s: %w", method, err)
	}
	if len(unpacked) < 9 {
		return nil, fmt.Errorf("unexpected %s result length: %d", method, len(unpacked))
	}

	pidBytes, _ := unpacked[0].([32]byte)
	pidHex := "0x" + strings.ToLower(common.Bytes2Hex(pidBytes[:]))
	if pidBytes == ([32]byte{}) {
		return &V2ProofResult{Exists: false}, nil
	}
	docHashBytes, _ := unpacked[1].([32]byte)
	regAddr, _ := unpacked[2].(common.Address)
	issAddr, _ := unpacked[3].(common.Address)
	modeOut, _ := unpacked[4].(uint8)
	revoked, _ := unpacked[5].(bool)
	issuerActive, _ := unpacked[6].(bool)
	var ts uint64
	if tsBig, ok := unpacked[7].(*big.Int); ok && tsBig != nil {
		ts = tsBig.Uint64()
	}
	cid, _ := unpacked[8].(string)

	return &V2ProofResult{
		Exists:       true,
		ProofID:      pidHex,
		DocHash:      strings.ToLower(common.Bytes2Hex(docHashBytes[:])),
		Registrant:   strings.ToLower(regAddr.Hex()),
		Issuer:       strings.ToLower(issAddr.Hex()),
		Mode:         modeOut,
		Revoked:      revoked,
		IssuerActive: issuerActive,
		Timestamp:    ts,
		FileID:       fileID,
		IPFSCID:      cid,
	}, nil
}

// VerifyReceiptAndRegistration verifies tx receipt status, contract address,
// transaction sender, emitted DocumentRegistered event, and independent verifyProof read-back.
func (r *RegistryV2Reader) VerifyReceiptAndRegistration(
	txHash common.Hash,
	expectedSender string,
	expectedDocHash string,
) (*V2ProofResult, uint64, error) {
	ctx, cancel := WithRPCTimeout(10 * time.Second)
	defer cancel()

	receipt, err := r.client.TransactionReceipt(ctx, txHash)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to fetch transaction receipt: %w", err)
	}
	if receipt == nil {
		return nil, 0, fmt.Errorf("transaction receipt not found (pending)")
	}
	if receipt.Status != 1 {
		return nil, receipt.BlockNumber.Uint64(), fmt.Errorf("transaction reverted on-chain (status=%d)", receipt.Status)
	}

	tx, _, err := r.client.TransactionByHash(ctx, txHash)
	if err != nil {
		return nil, receipt.BlockNumber.Uint64(), fmt.Errorf("failed to fetch transaction: %w", err)
	}
	if tx.To() == nil || !strings.EqualFold(tx.To().Hex(), r.contractAddr.Hex()) {
		return nil, receipt.BlockNumber.Uint64(), fmt.Errorf("transaction target contract mismatch")
	}

	signer := types.LatestSignerForChainID(tx.ChainId())
	fromAddr, err := types.Sender(signer, tx)
	if err != nil {
		return nil, receipt.BlockNumber.Uint64(), fmt.Errorf("failed to recover transaction sender: %w", err)
	}
	if expectedSender != "" && !strings.EqualFold(fromAddr.Hex(), expectedSender) {
		return nil, receipt.BlockNumber.Uint64(), fmt.Errorf("transaction sender %s does not match expected %s", fromAddr.Hex(), expectedSender)
	}

	eventSig := r.contractABI.Events["DocumentRegistered"].ID
	var matchedProofID string
	normalizedExpectedHash := strings.ToLower(strings.TrimPrefix(expectedDocHash, "0x"))

	for _, lg := range receipt.Logs {
		if !strings.EqualFold(lg.Address.Hex(), r.contractAddr.Hex()) || len(lg.Topics) < 4 {
			continue
		}
		if lg.Topics[0] != eventSig {
			continue
		}
		evProofID := strings.ToLower(lg.Topics[1].Hex())
		evDocHash := strings.ToLower(strings.TrimPrefix(lg.Topics[2].Hex(), "0x"))
		evRegistrant := strings.ToLower(common.BytesToAddress(lg.Topics[3].Bytes()).Hex())

		if evDocHash == normalizedExpectedHash && strings.EqualFold(evRegistrant, fromAddr.Hex()) {
			matchedProofID = evProofID
			break
		}
	}

	if matchedProofID == "" {
		return nil, receipt.BlockNumber.Uint64(), fmt.Errorf("DocumentRegistered event for expected hash/sender not found in receipt logs")
	}

	proof, err := r.VerifyProof(matchedProofID)
	if err != nil {
		return nil, receipt.BlockNumber.Uint64(), err
	}
	if !proof.Exists || proof.DocHash != normalizedExpectedHash {
		return nil, receipt.BlockNumber.Uint64(), fmt.Errorf("independent contract read-back failed for proofId %s", matchedProofID)
	}

	return proof, receipt.BlockNumber.Uint64(), nil
}
