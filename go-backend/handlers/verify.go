package handlers

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"cryptovault/database"
	"cryptovault/models"
	"cryptovault/utils"
)

// VerifyFile — POST /api/verify (authenticated)
// Verifies document integrity against PostgreSQL AND on-chain records.
// Returns meaningful verification states: VERIFIED, HASH_MISMATCH, REVOKED,
// NOT_REGISTERED, PENDING, UNVERIFIED, NETWORK_UNAVAILABLE.
// Never reports blockchain success when RPC fails.
func VerifyFile(c *gin.Context) {
	wallet := walletAddressFromContext(c)

	file, header, err := c.Request.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "File missing"})
		return
	}
	defer file.Close()

	fileId := strings.TrimSpace(c.PostForm("fileId"))

	fileBytes, err := io.ReadAll(file)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to read file"})
		return
	}

	// ── 1. SHA-256 hash ──
	newHash := strings.ToLower(utils.GenerateSHA256FromBytes(fileBytes))

	// ── 2. PostgreSQL fetch ──
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	var record models.FileRecord
	var sharedWith []string
	dbFound := true

	var scanErr error
	if fileId != "" && fileId != "undefined" && fileId != "null" {
		scanErr = queryDocumentRecord(ctx, "file_id = $1", &record, &sharedWith, fileId)
	} else {
		// Try by hash, then 0x-prefixed hash, then filename
		scanErr = queryDocumentRecord(ctx, "original_hash = $1", &record, &sharedWith, newHash)
		if scanErr != nil {
			scanErr = queryDocumentRecord(ctx, "original_hash = $1", &record, &sharedWith, "0x"+newHash)
			if scanErr != nil {
				scanErr = queryDocumentRecord(ctx, "filename = $1", &record, &sharedWith, header.Filename)
			}
		}
	}
	if scanErr != nil {
		if scanErr == pgx.ErrNoRows {
			dbFound = false
		} else {
			log.Printf("❌ PostgreSQL query error: %v", scanErr)
			dbFound = false
		}
	}

	record.SharedWith = sharedWith

	dbHash := ""
	storedSize := int64(0)
	if dbFound {
		dbHash = strings.ToLower(strings.TrimPrefix(record.OriginalHash, "0x"))
		storedSize = record.FileSize
		if fileId == "" {
			fileId = record.FileID
		}
	}

	// ── 3. DB-level integrity decision ──
	var dbStatus string
	switch {
	case !dbFound:
		dbStatus = "NOT_REGISTERED"
	case newHash == dbHash:
		dbStatus = "VALID"
	default:
		dbStatus = "TAMPERED"
	}

	// ── 4. On-chain verification (authoritative, never silently substituted by DB) ──
	rpcURL := os.Getenv("RPC_URL")
	registryAddr := os.Getenv("FILE_REGISTRY_ADDRESS")
	vaultAddr := os.Getenv("CRYPTO_VAULT_ADDRESS")

	chainResult, onChainHash, usedContract := verifyOnBlockchain(rpcURL, vaultAddr, registryAddr, fileId, newHash, &record, dbFound)

	// ── 5. Combined authoritative decision ──
	var finalStatus, message string
	var isMatch bool

	switch {
	case record.IsRevoked || chainResult.State == utils.REVOKED:
		finalStatus = "REVOKED"
		chainResult.State = utils.REVOKED
		isMatch = false
		message = "File has been revoked on the blockchain"
	case chainResult.State == utils.ISSUER_INACTIVE:
		finalStatus = "ISSUER_INACTIVE"
		isMatch = false
		message = "Issuer Inactive — institutional issuer is no longer approved on-chain"
	case chainResult.State == utils.VERIFIED:
		finalStatus = "VERIFIED"
		isMatch = true
		if record.RegistrationMode == "institutional" || record.IsIssuerCert {
			message = "Institution Verified — document hash matches approved institutional certificate"
		} else {
			message = "Self-Registered — document hash matches personal on-chain registration"
		}
	case chainResult.State == utils.HASH_MISMATCH:
		finalStatus = "HASH_MISMATCH"
		isMatch = false
		message = "Modified Document — uploaded file hash does not match blockchain-registered hash"
	case chainResult.State == utils.NETWORK_UNAVAILABLE:
		finalStatus = "NETWORK_UNAVAILABLE"
		isMatch = false
		message = "Blockchain Verification Unavailable — RPC node unreachable"
	case chainResult.State == utils.PENDING:
		finalStatus = "PENDING"
		isMatch = false
		message = "Pending Confirmation — transaction submitted and awaiting block confirmation"
	case chainResult.State == utils.REGISTRATION_FAILED:
		finalStatus = "REGISTRATION_FAILED"
		isMatch = false
		message = "Registration Failed — document was not sealed on the blockchain"
	default:
		finalStatus = "NOT_REGISTERED"
		chainResult.State = utils.NOT_REGISTERED
		isMatch = false
		message = "Not Registered on Blockchain — no on-chain seal found for this document"
	}

	// ── 6. Forensic comparison (strictly separated from blockchain verification) ──
	authoritativeOrigHash := onChainHash
	if authoritativeOrigHash == "" {
		authoritativeOrigHash = dbHash
	}

	var diffResult gin.H
	if dbFound && (finalStatus == "HASH_MISMATCH" || (dbStatus == "TAMPERED" && finalStatus != "VERIFIED")) {
		diffResult = generateFileDiffFromIPFS(record, fileBytes, header.Filename)
	}

	// ── 7. Update PostgreSQL record ──
	now := time.Now()
	if dbFound {
		dbRecordStatus := strings.ToLower(finalStatus)
		if finalStatus == "HASH_MISMATCH" {
			dbRecordStatus = "tampered"
		}
		err := database.Exec(ctx,
			`UPDATE documents SET status = $1, verified_at = $2, chain_status = $3,
				chain_owner = $4, chain_signer = $5, chain_timestamp = $6,
				chain_ipfs_cid = $7, chain_block_number = $8, chain_block_hash = $9,
				chain_tx_hash = $10, chain_verified_at = $11, chain_error = $12,
				is_revoked = $13, updated_at = $2
			 WHERE file_id = $14`,
			dbRecordStatus, now, string(chainResult.State),
			chainResult.Owner, chainResult.Signer, chainResult.Timestamp,
			chainResult.IPFSCID, chainResult.BlockNumber, chainResult.BlockHash,
			chainResult.TxHash, now, chainResult.Error,
			chainResult.State == utils.REVOKED, record.FileID)
		if err != nil {
			log.Printf("❌ Failed to update verification record: %v", err)
		}

		if finalStatus == "HASH_MISMATCH" {
			// Insert into verification_history (replaces tamper_logs)
			err = database.Exec(ctx,
				`INSERT INTO verification_history (document_id, file_id, filename, wallet_address,
					original_hash, tampered_hash, original_size, tampered_size, detected_at,
					chain_state, diff_data, is_tampered)
				 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NOW(), $9, $10, TRUE)`,
				record.ID, record.FileID, record.Filename, record.WalletAddress,
				authoritativeOrigHash, newHash, storedSize, header.Size, chainResult.State, diffToJSON(diffResult))
			if err != nil {
				log.Printf("❌ Failed to insert verification history: %v", err)
			}

			// Persist the tampered (modified) document for forensic comparison.
			ext := strings.ToLower(filepath.Ext(header.Filename))
			tamperedText := ""
			if ext == ".docx" {
				if t, e := utils.ExtractDocxTextFromBytes(fileBytes); e == nil {
					tamperedText = t
				} else {
					log.Printf("[Verify] Warning: failed to extract tampered DOCX text for %s: %v", record.FileID, e)
				}
			} else if utils.IsTextFile(ext) {
				tamperedText = string(fileBytes)
			}

			// Always persist tampered text (production-safe) even when local disk/IPFS is unavailable.
			if tamperedText != "" {
				if uErr := database.Exec(ctx,
					`UPDATE documents SET tampered_text = $1, updated_at = NOW() WHERE file_id = $2`,
					tamperedText, record.FileID); uErr != nil {
					log.Printf("Failed to persist tampered_text for %s: %v", record.FileID, uErr)
				}
			}

			// Save tampered file locally (dev mode)
			tamperedStoragePath := ""
			if utils.IsLocal() {
				os.MkdirAll("tampered", 0755)
				cleanName := strings.ReplaceAll(header.Filename, " ", "_")
				tamperedPath := filepath.Join("tampered", record.FileID+"_"+cleanName)
				if writeErr := os.WriteFile(tamperedPath, fileBytes, 0644); writeErr == nil {
					tamperedStoragePath = tamperedPath
					if uErr := database.Exec(ctx,
						`UPDATE documents SET tampered_path = $1, updated_at = NOW() WHERE file_id = $2`,
						tamperedPath, record.FileID); uErr != nil {
						log.Printf("Failed to update tampered_path for %s: %v", record.FileID, uErr)
					}
				} else {
					log.Printf("Failed to write tampered file for %s: %v", record.FileID, writeErr)
				}
			}

			// Upload tampered file to IPFS for production access
			if !utils.IsLocal() || record.IpfsCID != "" {
				encTamp, encErr := utils.EncryptAES(fileBytes)
				if encErr != nil {
					log.Printf("[Verify] Warning: failed to encrypt tampered file for IPFS upload (%s): %v", record.FileID, encErr)
				} else {
					_, tampCID, uploadErr := utils.UploadToPinata(encTamp, "tampered_"+record.Filename)
					if uploadErr == nil {
						if uErr := database.Exec(ctx,
							`UPDATE documents SET tampered_cid = $1, updated_at = NOW() WHERE file_id = $2`,
							tampCID, record.FileID); uErr != nil {
							log.Printf("Failed to update tampered_cid for %s: %v", record.FileID, uErr)
						} else {
							log.Printf("[Verify] Tampered file uploaded to IPFS: %s", tampCID)
						}
					} else {
						log.Printf("[Verify] Warning: tampered IPFS upload failed for %s: %v", record.FileID, uploadErr)
					}
				}
			}

			// Create document_versions record (version 2 = modified copy). Best-effort.
			if tamperedStoragePath == "" {
				tamperedStoragePath = record.TamperedPath
			}
			if uErr := database.Exec(ctx,
				`INSERT INTO document_versions (document_id, version, hash, timestamp, storage_path, tx_hash, created_at)
				 VALUES ($1, 2, $2, NOW(), $3, $4, NOW())`,
				record.ID, newHash, tamperedStoragePath, ""); uErr != nil {
				log.Printf("[Verify] Warning: could not insert tampered document version for %s: %v", record.FileID, uErr)
			}
		}

		// Notifications
		switch finalStatus {
		case "VERIFIED":
			if wallet != "" {
				NotifyVerifyValid(record.WalletAddress, record.Filename, record.FileID)
			}
		case "HASH_MISMATCH":
			if wallet != "" {
				NotifyTamperDetected(record.WalletAddress, record.Filename, record.FileID)
			}
		case "REVOKED":
			if wallet != "" {
				NotifyRevoked(record.WalletAddress, record.Filename, record.FileID)
			}
		}

		LogAudit(wallet, record.FileID, record.Filename, "FILE_VERIFIED",
			record.TxHash, record.BlockNumber,
			fmt.Sprintf("Result: %s | Chain: %s", finalStatus, chainResult.State))
	}

	// ── 8. Response ──
	blockNumber := chainResult.BlockNumber
	if blockNumber == 0 {
		blockNumber = record.ChainBlockNumber
	}
	if blockNumber == 0 {
		blockNumber = record.BlockNumber
	}
	txHashOut := record.TxHash
	if chainResult.TxHash != "" {
		txHashOut = chainResult.TxHash
	}
	uploaderWallet := chainResult.Owner
	if uploaderWallet == "" {
		uploaderWallet = record.WalletAddress
	}

	resp := gin.H{
		"success":         true,
		"status":          finalStatus,
		"isMatch":         isMatch,
		"dbVerified":      dbFound && newHash == dbHash,
		"chainVerified":   chainResult.State == utils.VERIFIED,
		"chainState":      string(chainResult.State),
		"currentHash":     newHash,
		"originalHash":    authoritativeOrigHash,
		"blockchainHash":  onChainHash,
		"dbHash":          dbHash,
		"message":         message,
		"fileId":          fileId,
		"filename":        record.Filename,
		"fileName":        record.Filename,
		"txHash":          txHashOut,
		"chainTxHash":     chainResult.TxHash,
		"blockNumber":     blockNumber,
		"chainTimestamp":  chainResult.Timestamp,
		"walletAddress":   uploaderWallet,
		"uploadedAt":      record.UploadedAt,
		"ipfsCID":         record.IpfsCID,
		"chainOwner":      chainResult.Owner,
		"chainSigner":     chainResult.Signer,
		"chainError":      chainResult.Error,
		"contractAddress":  usedContract,
		"network":          chainResult.Network,
		"registryVersion":  record.RegistryVersion,
		"registrationMode": record.RegistrationMode,
		"proofId":          record.ProofID,
		"issuerActive":     record.IssuerActive,
		"blockchainVerification": gin.H{
			"state":           string(chainResult.State),
			"verified":        chainResult.State == utils.VERIFIED,
			"blockchainHash":  onChainHash,
			"txHash":          txHashOut,
			"blockNumber":     blockNumber,
			"timestamp":       chainResult.Timestamp,
			"uploaderWallet":  uploaderWallet,
			"contractAddress": usedContract,
			"network":         chainResult.Network,
			"error":           chainResult.Error,
		},
	}
	if comparison := buildComparison(dbFound, authoritativeOrigHash, newHash, storedSize, header.Size); comparison != nil {
		resp["comparison"] = comparison
		resp["forensicComparison"] = comparison
	}
	if diffResult != nil {
		resp["diff"] = diffResult
	}

	c.JSON(http.StatusOK, resp)
}

// VerifyByHash — POST /api/verify-hash (private verification, no file bytes)
// Verifies a client-supplied SHA-256 hash against DB and on-chain records.
// Used by the privacy-preserving "Private Verification" mode: the browser
// computes SHA-256 locally and sends ONLY the hash + optional reference.
// The server never trusts a client-supplied hash as proof of contents of a
// file uploaded for storage; this endpoint only ever reads DB/chain state.
func VerifyByHash(c *gin.Context) {
	wallet := walletAddressFromContext(c)

	var body struct {
		Hash   string `json:"hash" binding:"required"`
		FileID string `json:"fileId"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request: " + err.Error()})
		return
	}
	newHash := strings.ToLower(strings.TrimPrefix(body.Hash, "0x"))
	if len(newHash) != 64 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid SHA-256 hash (expect 64 hex)"})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// DB lookup by hash (or by fileId if provided).
	var record models.FileRecord
	var sharedWith []string
	dbFound := true
	var scanErr error

	if body.FileID != "" && body.FileID != "undefined" && body.FileID != "null" {
		scanErr = queryDocumentRecord(ctx, "file_id = $1", &record, &sharedWith, body.FileID)
	} else {
		scanErr = queryDocumentRecord(ctx, "original_hash = $1 OR original_hash = $2", &record, &sharedWith, newHash, "0x"+newHash)
	}
	record.SharedWith = sharedWith
	if scanErr != nil {
		if scanErr == pgx.ErrNoRows {
			dbFound = false
		} else {
			log.Printf("❌ VerifyByHash DB query error: %v", scanErr)
			dbFound = false
		}
	}

	dbHash := ""
	if dbFound {
		dbHash = strings.ToLower(strings.TrimPrefix(record.OriginalHash, "0x"))
	}

	rpcURL := os.Getenv("RPC_URL")
	registryAddr := os.Getenv("FILE_REGISTRY_ADDRESS")
	vaultAddr := os.Getenv("CRYPTO_VAULT_ADDRESS")

	targetFileID := body.FileID
	if targetFileID == "" && dbFound {
		targetFileID = record.FileID
	}

	chainResult, onChainHash, usedContract := verifyOnBlockchain(rpcURL, vaultAddr, registryAddr, targetFileID, newHash, &record, dbFound)

	var finalStatus, message string
	isMatch := false
	switch {
	case record.IsRevoked || chainResult.State == utils.REVOKED:
		finalStatus = "REVOKED"
		chainResult.State = utils.REVOKED
		message = "File has been revoked on the blockchain"
	case chainResult.State == utils.ISSUER_INACTIVE:
		finalStatus = "ISSUER_INACTIVE"
		message = "Issuer Inactive — institutional issuer is no longer approved on-chain"
	case chainResult.State == utils.VERIFIED:
		finalStatus = "VERIFIED"
		isMatch = true
		if record.RegistrationMode == "institutional" || record.IsIssuerCert {
			message = "Institution Verified — hash matches approved institutional certificate"
		} else {
			message = "Self-Registered — hash matches personal on-chain registration"
		}
	case chainResult.State == utils.HASH_MISMATCH:
		finalStatus = "HASH_MISMATCH"
		message = "Modified Document — hash does not match blockchain-registered hash"
	case chainResult.State == utils.NETWORK_UNAVAILABLE:
		finalStatus = "NETWORK_UNAVAILABLE"
		message = "Blockchain Verification Unavailable — RPC node unreachable"
	case chainResult.State == utils.PENDING:
		finalStatus = "PENDING"
		message = "Pending Confirmation — transaction awaiting block confirmation"
	case chainResult.State == utils.REGISTRATION_FAILED:
		finalStatus = "REGISTRATION_FAILED"
		message = "Registration Failed — document was not sealed on the blockchain"
	default:
		finalStatus = "NOT_REGISTERED"
		chainResult.State = utils.NOT_REGISTERED
		message = "Not Registered on Blockchain"
	}

	authoritativeHash := onChainHash
	if authoritativeHash == "" {
		authoritativeHash = dbHash
	}

	_ = wallet
	c.JSON(http.StatusOK, gin.H{
		"success":         true,
		"mode":            "private",
		"status":          finalStatus,
		"chainState":      string(chainResult.State),
		"chainVerified":   chainResult.State == utils.VERIFIED,
		"isMatch":         isMatch,
		"currentHash":     newHash,
		"originalHash":    authoritativeHash,
		"blockchainHash":  onChainHash,
		"fileId":          targetFileID,
		"filename":        record.Filename,
		"txHash":          record.TxHash,
		"blockNumber":     record.ChainBlockNumber,
		"chainTimestamp":  chainResult.Timestamp,
		"chainOwner":      chainResult.Owner,
		"contractAddress":  usedContract,
		"network":          chainResult.Network,
		"registryVersion":  record.RegistryVersion,
		"registrationMode": record.RegistrationMode,
		"proofId":          record.ProofID,
		"issuerActive":     record.IssuerActive,
		"message":         message,
	})
}

// verifyOnBlockchain retrieves the authoritative on-chain record without ever
// substituting database-only verification. Supports V2 (DataProofRegistryV2) and V1 (CryptoVault/FileRegistry).
func verifyOnBlockchain(rpcURL, vaultAddr, registryAddr, fileID, currentHash string, record *models.FileRecord, dbFound bool) (*utils.ChainVerificationResult, string, string) {
	netName := utils.NetworkNameFromEnv()
	res := &utils.ChainVerificationResult{
		State:   utils.NOT_REGISTERED,
		Network: netName,
	}

	v2Addr := os.Getenv("REGISTRY_V2_ADDRESS")
	if v2Addr == "" && strings.EqualFold(record.RegistryVersion, "v2") {
		v2Addr = record.ContractAddress
	}

	if rpcURL == "" || (vaultAddr == "" && registryAddr == "" && v2Addr == "") {
		res.State = utils.NETWORK_UNAVAILABLE
		res.Error = "RPC_URL or contract address not configured"
		return res, "", ""
	}

	normalizedCurrent := strings.ToLower(strings.TrimPrefix(currentHash, "0x"))

	// 0. Check DataProofRegistryV2 when record is V2 or REGISTRY_V2_ADDRESS is configured
	if v2Addr != "" && (strings.EqualFold(record.RegistryVersion, "v2") || record.ProofID != "" || vaultAddr == "") {
		v2Reader, err := utils.NewRegistryV2Reader(rpcURL, v2Addr)
		if err != nil {
			res.State = utils.NETWORK_UNAVAILABLE
			res.Error = fmt.Sprintf("V2 RPC connection failed: %v", err)
			return res, "", v2Addr
		}
		defer v2Reader.Close()

		var proof *utils.V2ProofResult
		var vErr error
		if record.ProofID != "" {
			proof, vErr = v2Reader.VerifyProof(record.ProofID)
		} else if fileID != "" {
			registrant := record.RegistrantAddress
			if registrant == "" {
				registrant = record.WalletAddress
			}
			if registrant != "" {
				var modeInt uint8
				if strings.EqualFold(record.RegistrationMode, "institutional") || record.IsIssuerCert {
					modeInt = 1
				}
				proof, vErr = v2Reader.GetProofByFileIdAndRegistrant(fileID, registrant, modeInt)
			}
		}
		if vErr != nil {
			res.State = utils.NETWORK_UNAVAILABLE
			res.Error = fmt.Sprintf("V2 RPC call failed: %v", vErr)
			return res, "", v2Addr
		}
		if proof != nil && proof.Exists {
			res.Exists = true
			res.Owner = proof.Registrant
			res.Timestamp = proof.Timestamp
			res.Network = netName
			record.ProofID = proof.ProofID
			record.RegistryVersion = "v2"
			record.ContractAddress = v2Addr
			if proof.Mode == 1 {
				record.RegistrationMode = "institutional"
				record.IsIssuerCert = true
			} else {
				record.RegistrationMode = "personal"
				record.IsIssuerCert = false
			}
			record.IssuerActive = proof.IssuerActive
			if proof.Revoked {
				res.State = utils.REVOKED
				res.Valid = false
			} else if proof.DocHash != normalizedCurrent {
				res.State = utils.HASH_MISMATCH
				res.Valid = false
			} else if proof.Mode == 1 && !proof.IssuerActive {
				res.State = utils.ISSUER_INACTIVE
				res.Valid = false
			} else {
				res.State = utils.VERIFIED
				res.Valid = true
			}
			return res, proof.DocHash, v2Addr
		}
	}

	// 1. Prefer CryptoVault V1 authoritative lookup when fileID and vaultAddr are available
	if vaultAddr != "" && fileID != "" {
		vaultReader, err := utils.NewCryptoVaultReader(rpcURL, vaultAddr)
		if err != nil {
			res.State = utils.NETWORK_UNAVAILABLE
			res.Error = fmt.Sprintf("RPC connection failed: %v", err)
			return res, "", vaultAddr
		}
		defer vaultReader.Close()

		exists, isMatch, onChainHash, isRevoked, owner, ts, err := vaultReader.VerifyFileOnCryptoVault(fileID, currentHash)
		if err != nil {
			res.State = utils.NETWORK_UNAVAILABLE
			res.Error = fmt.Sprintf("CryptoVault RPC failed: %v", err)
			return res, "", vaultAddr
		}

		if exists {
			res.Exists = true
			res.Owner = owner
			res.Timestamp = ts
			res.Network = netName
			if isRevoked {
				res.State = utils.REVOKED
				res.Valid = false
			} else if isMatch {
				res.State = utils.VERIFIED
				res.Valid = true
			} else {
				res.State = utils.HASH_MISMATCH
				res.Valid = false
			}
			return res, onChainHash, vaultAddr
		}
	}

	// 2. Fallback to FileRegistry lookup by hash
	if registryAddr != "" {
		reader, err := utils.NewFileRegistryReader(rpcURL, registryAddr)
		if err != nil {
			res.State = utils.NETWORK_UNAVAILABLE
			res.Error = fmt.Sprintf("RPC connection failed: %v", err)
			return res, "", registryAddr
		}
		defer reader.Close()

		cvResult, err := reader.VerifyHash(currentHash)
		if err != nil {
			res.State = utils.NETWORK_UNAVAILABLE
			res.Error = fmt.Sprintf("FileRegistry RPC failed: %v", err)
			return res, "", registryAddr
		}
		cvResult.Network = netName
		if cvResult.Exists && cvResult.Valid {
			return cvResult, currentHash, registryAddr
		}
		if cvResult.State == utils.NETWORK_UNAVAILABLE {
			return cvResult, "", registryAddr
		}
	}

	// 3. Not found on-chain: distinguish PENDING / REGISTRATION_FAILED / NOT_REGISTERED
	if dbFound {
		if strings.EqualFold(record.ChainStatus, string(utils.REGISTRATION_FAILED)) {
			res.State = utils.REGISTRATION_FAILED
			res.Error = record.ChainError
			return res, "", vaultAddr
		}
		if record.TxHash != "" && strings.HasPrefix(record.TxHash, "0x") &&
			(strings.EqualFold(record.ChainStatus, string(utils.PENDING)) || strings.EqualFold(record.Status, "pending")) {
			res.State = utils.PENDING
			res.TxHash = record.TxHash
			return res, "", vaultAddr
		}
	}

	res.State = utils.NOT_REGISTERED
	return res, "", vaultAddr
}
// diffToJSON converts a gin.H diff result to JSON string for storage.
func diffToJSON(diffResult gin.H) string {
	if diffResult == nil {
		return "{}"
	}
	b, err := json.Marshal(diffResult)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// buildComparison creates a size comparison object.
func buildComparison(dbFound bool, dbHash, newHash string, storedSize, currentSize int64) gin.H {
	if !dbFound {
		return nil
	}
	sizeChanged := storedSize != currentSize
	comparison := gin.H{
		"sizeMatch":        !sizeChanged,
		"originalFileSize": storedSize,
		"currentFileSize":  currentSize,
		"hashMatch":        dbHash == newHash,
	}
	if sizeChanged {
		comparison["auditMessage"] = fmt.Sprintf("File size changed from %.1f KB to %.1f KB",
			float64(storedSize)/1024, float64(currentSize)/1024)
	} else {
		comparison["auditMessage"] = "File content modified (same size, different hash)"
	}
	return comparison
}

// ── generateFileDiffFromIPFS — Fetch original from IPFS for diff ──
func generateFileDiffFromIPFS(record models.FileRecord, currentBytes []byte, filename string) gin.H {
	ext := strings.ToLower(filepath.Ext(filename))
	textTypes := map[string]bool{
		".txt": true, ".json": true, ".js": true, ".jsx": true,
		".ts": true, ".go": true, ".py": true, ".java": true,
		".html": true, ".css": true, ".md": true, ".csv": true,
		".yaml": true, ".yml": true, ".sh": true, ".sql": true,
	}

	if !textTypes[ext] && ext != ".docx" {
		return gin.H{"available": false, "message": fmt.Sprintf("Diff not available for %s", ext)}
	}

	origBytes, err := readOriginalBytes(record)
	if err != nil {
		return gin.H{"available": false, "message": "Original not available: " + err.Error()}
	}

	var origText, currText string
	if ext == ".docx" {
		origText, _ = utils.ExtractDocxTextFromBytes(origBytes)
		currText, _ = utils.ExtractDocxTextFromBytes(currentBytes)
	} else {
		origText = string(origBytes)
		currText = string(currentBytes)
	}

	origLines := splitTextLines(origText)
	currLines := splitTextLines(currText)

	changes := []gin.H{}
	added, removed, modified := 0, 0, 0

	maxLines := len(origLines)
	if len(currLines) > maxLines {
		maxLines = len(currLines)
	}

	for i := 0; i < maxLines && len(changes) < 50; i++ {
		orig := ""
		curr := ""
		if i < len(origLines) {
			orig = origLines[i]
		}
		if i < len(currLines) {
			curr = currLines[i]
		}
		if orig == curr {
			continue
		}

		lineNum := i + 1
		if orig == "" {
			changes = append(changes, gin.H{"line": lineNum, "type": "added", "before": "", "after": curr})
			added++
		} else if curr == "" {
			changes = append(changes, gin.H{"line": lineNum, "type": "removed", "before": orig, "after": ""})
			removed++
		} else {
			changes = append(changes, gin.H{"line": lineNum, "type": "modified", "before": orig, "after": curr})
			modified++
		}
	}

	return gin.H{
		"available":    true,
		"originalText": origText,
		"currentText":  currText,
		"changes":      changes,
		"summary": gin.H{
			"totalChanges":  len(changes),
			"addedLines":    added,
			"removedLines":  removed,
			"modifiedLines": modified,
			"originalLines": len(origLines),
			"currentLines":  len(currLines),
		},
	}
}

func queryDocumentRecord(ctx context.Context, whereClause string, record *models.FileRecord, sharedWith *[]string, args ...interface{}) error {
	query := `SELECT id, file_id, COALESCE(public_id, ''), filename, COALESCE(file_extension, ''), original_hash,
		COALESCE(encrypted_url, ''), COALESCE(ipfs_cid, ''), file_size, COALESCE(mime_type, ''), COALESCE(backup_path, ''), COALESCE(vault_path, ''),
		COALESCE(tampered_path, ''), COALESCE(tampered_cid, ''), COALESCE(extracted_text, ''), COALESCE(tampered_text, ''), wallet_address,
		COALESCE(tx_hash, ''), block_number, status, is_revoked, is_archived, archived_at,
		visibility, shared_with, expiry_date, version, uploaded_at, verified_at,
		updated_at, COALESCE(chain_status, ''), COALESCE(chain_owner, ''), COALESCE(chain_signer, ''), chain_timestamp,
		COALESCE(chain_ipfs_cid, ''), chain_block_number, COALESCE(chain_block_hash, ''), COALESCE(chain_tx_hash, ''),
		chain_verified_at, COALESCE(chain_error, ''), is_issuer_cert, COALESCE(issuer_address, ''), COALESCE(issuer_name, ''),
		self_registered, COALESCE(registry_version, 'v1'), chain_id, COALESCE(contract_address, ''),
		COALESCE(proof_id, ''), COALESCE(registrant_address, ''), COALESCE(registration_mode, 'personal'), issuer_active,
		created_at
	 FROM documents WHERE ` + whereClause + ` LIMIT 1`
	return database.QueryRow(ctx, query, args...).Scan(
		&record.ID, &record.FileID, &record.PublicID, &record.Filename, &record.FileExtension, &record.OriginalHash,
		&record.EncryptedURL, &record.IpfsCID, &record.FileSize, &record.MimeType, &record.BackupPath, &record.VaultPath,
		&record.TamperedPath, &record.TamperedCID, &record.ExtractedText, &record.TamperedText, &record.WalletAddress,
		&record.TxHash, &record.BlockNumber, &record.Status, &record.IsRevoked, &record.IsArchived, &record.ArchivedAt,
		&record.Visibility, sharedWith, &record.ExpiryDate, &record.Version, &record.UploadedAt, &record.VerifiedAt,
		&record.UpdatedAt, &record.ChainStatus, &record.ChainOwner, &record.ChainSigner, &record.ChainTimestamp,
		&record.ChainIPFSCID, &record.ChainBlockNumber, &record.ChainBlockHash, &record.ChainTxHash,
		&record.ChainVerifiedAt, &record.ChainError, &record.IsIssuerCert, &record.IssuerAddress, &record.IssuerName,
		&record.SelfRegistered, &record.RegistryVersion, &record.ChainID, &record.ContractAddress,
		&record.ProofID, &record.RegistrantAddress, &record.RegistrationMode, &record.IssuerActive,
		&record.CreatedAt)
}

func splitTextLines(text string) []string {
	var lines []string
	scanner := bufio.NewScanner(strings.NewReader(text))
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	return lines
}
