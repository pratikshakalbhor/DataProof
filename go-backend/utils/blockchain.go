package utils

import (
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
)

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
	if err := json.Unmarshal(abiData, &contractABI); err != nil {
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
	if err := json.Unmarshal(abiData, &contractABI); err != nil {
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
func (r *CryptoVaultReader) GetFile(fileID string) (exists bool, fileHash string, isRevoked bool, owner string, err error) {
	data, err := r.contractABI.Pack("getFile", fileID)
	if err != nil {
		return false, "", false, "", fmt.Errorf("failed to pack getFile: %w", err)
	}

	result, err := r.client.CallContract(context.Background(), ethereum.CallMsg{
		To:   &r.contractAddr,
		Data: data,
	}, nil)
	if err != nil {
		// Contract call reverted — file likely doesn't exist
		return false, "", false, "", nil
	}

	unpacked, err := r.contractABI.Unpack("getFile", result)
	if err != nil {
		return false, "", false, "", fmt.Errorf("failed to unpack getFile: %w", err)
	}

	// Returns: (fileId, filename, fileHash, ipfsCID, fileSize, timestamp, owner, isRevoked)
	if len(unpacked) >= 8 {
		fileHash, _ = unpacked[2].(string)
		ownerAddr, _ := unpacked[6].(common.Address)
		isRevoked, _ = unpacked[7].(bool)
		return true, fileHash, isRevoked, strings.ToLower(ownerAddr.Hex()), nil
	}

	return false, "", false, "", nil
}

// VerifyFileOnCryptoVault checks whether a file's current hash matches the on-chain sealed hash.
// Returns isMatch and the on-chain fileHash if the file exists.
func (r *CryptoVaultReader) VerifyFileOnCryptoVault(fileID, currentHash string) (exists bool, isMatch bool, onChainHash string, isRevoked bool, err error) {
	// quickVerify is a view function — use it instead of state-changing verifyFile
	qvData, err := r.contractABI.Pack("quickVerify", fileID, currentHash)
	if err != nil {
		return false, false, "", false, fmt.Errorf("failed to pack quickVerify: %w", err)
	}

	result, err := r.client.CallContract(context.Background(), ethereum.CallMsg{
		To:   &r.contractAddr,
		Data: qvData,
	}, nil)
	if err != nil {
		// Call reverted — file not found or revoked
		// Try getFile to determine if file exists and is revoked
		exists, fileHash, revoked, _, gErr := r.GetFile(fileID)
		if gErr != nil || !exists {
			return false, false, "", false, nil
		}
		return true, false, fileHash, revoked, nil
	}

	// quickVerify returns (bool isMatch)
	unpacked, err := r.contractABI.Unpack("quickVerify", result)
	if err != nil {
		return false, false, "", false, fmt.Errorf("failed to unpack quickVerify: %w", err)
	}
	match, _ := unpacked[0].(bool)

	// Get additional info from getFile
	exists, fileHash, revoked, _, gErr := r.GetFile(fileID)
	if gErr != nil || !exists {
		return true, match, "", false, nil
	}

	return true, match, fileHash, revoked, nil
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
	if err := json.Unmarshal(abiData, &contractABI); err != nil {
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
