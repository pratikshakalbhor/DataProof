package handlers

import (
	"context"
	crand "crypto/rand"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"cryptovault/database"
	"cryptovault/models"
	"cryptovault/utils"
)

var randReader = crand.Reader

// UploadFile — POST /api/upload (authenticated)
func isSchemaMismatchError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "does not exist") || strings.Contains(msg, "undefined column") || strings.Contains(msg, "no such column")
}

func normalizeRegistrationMode(raw string) (string, error) {
	mode := strings.ToLower(strings.TrimSpace(raw))
	if mode == "" {
		return "personal", nil // documented default when omitted
	}
	switch mode {
	case "personal", "institutional":
		return mode, nil
	default:
		return "", fmt.Errorf("unsupported registrationMode")
	}
}

func requestIDFromContext(c *gin.Context) string {
	if v, ok := c.Get("requestID"); ok {
		if id, ok := v.(string); ok {
			return id
		}
	}
	return ""
}

func UploadFile(c *gin.Context) {
	wallet := walletAddressFromContext(c)
	if wallet == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Authentication required"})
		return
	}

	// ── 1. Receive file ──
	file, header, err := c.Request.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "File not found in request"})
		return
	}
	defer file.Close()

	// ── 2. Read file bytes ──
	fileBytes, err := io.ReadAll(file)
	if err != nil {
		log.Printf("❌ Failed to read uploaded file: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "File read error"})
		return
	}

	// ── 3. SHA-256 hash (server-side, authoritative) ──
	fileHash := strings.ToLower(utils.GenerateSHA256FromBytes(fileBytes))

	// ── 4. Client hash integrity check ──
	clientFileHash := c.PostForm("fileHash")
	if clientFileHash != "" {
		clientHash := strings.ToLower(strings.TrimPrefix(clientFileHash, "0x"))
		if clientHash != fileHash {
			log.Printf("❌ Hash mismatch: Client(%s) != Server(%s)", clientHash, fileHash)
			c.JSON(http.StatusBadRequest, gin.H{"error": "File integrity check failed — hash mismatch"})
			return
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()

	registrationMode, regErr := normalizeRegistrationMode(c.PostForm("registrationMode"))
	if regErr != nil {
		reqID := requestIDFromContext(c)
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid registrationMode. Supported values: personal, institutional", "code": "INVALID_REGISTRATION_MODE", "requestId": reqID})
		return
	}
	registryVersion := strings.ToLower(strings.TrimSpace(c.PostForm("registryVersion")))
	v2Addr := os.Getenv("REGISTRY_V2_ADDRESS")
	if registryVersion == "" {
		if v2Addr != "" {
			registryVersion = "v2"
		} else {
			registryVersion = "v1"
		}
	}
	contractAddrForRecord := os.Getenv("CRYPTO_VAULT_ADDRESS")
	if registryVersion == "v2" && v2Addr != "" {
		contractAddrForRecord = v2Addr
	}
	certificateID := strings.TrimSpace(c.PostForm("certificateId"))
	recipientAddr := strings.TrimSpace(c.PostForm("recipientAddress"))
	if recipientAddr == "" {
		recipientAddr = wallet
	}

	// ── 5. Duplicate prevention (scoped to wallet + hash + registration_mode) ──
	var existingID int
	var existingFileID string
	var existingFilename string
	var existingFileSize int64
	var existingTxHash string
	var existingBlockNumber uint64
	var existingIpfsCID string
	var existingChainStatus string
	var existingUploadedAt time.Time
	var existingSelfRegistered bool

	err = database.QueryRow(ctx,
		`SELECT d.id, d.file_id, d.filename, d.file_size, COALESCE(d.tx_hash, ''), d.block_number,
			COALESCE(d.ipfs_cid, ''), COALESCE(d.chain_status, ''), d.uploaded_at, d.self_registered
		 FROM documents d
		 WHERE d.wallet_address = $1
		   AND (d.original_hash = $2 OR d.original_hash = $3)
		   AND COALESCE(d.registration_mode, 'personal') = $4
		   AND d.is_archived = FALSE
		 LIMIT 1`,
		wallet, fileHash, "0x"+fileHash, registrationMode).Scan(
		&existingID, &existingFileID, &existingFilename, &existingFileSize,
		&existingTxHash, &existingBlockNumber, &existingIpfsCID,
		&existingChainStatus, &existingUploadedAt, &existingSelfRegistered)

	if err == nil {
		log.Printf("⚠️  Duplicate file detected for user %s (%s): %s (chainStatus=%s)", wallet, registrationMode, existingFileID, existingChainStatus)
		c.JSON(http.StatusOK, gin.H{
			"success":          true,
			"fileId":           existingFileID,
			"fileHash":         fileHash,
			"filename":         existingFilename,
			"fileSize":         existingFileSize,
			"txHash":           existingTxHash,
			"blockNumber":      existingBlockNumber,
			"ipfsCID":          existingIpfsCID,
			"chainStatus":      existingChainStatus,
			"uploadedAt":       existingUploadedAt,
			"registryVersion":  registryVersion,
			"registrationMode": registrationMode,
			"contractAddress":  contractAddrForRecord,
			"message":          "File already registered for this wallet and mode",
			"existing":         true,
			"selfRegistered":   existingSelfRegistered,
		})
		return
	} else if err != pgx.ErrNoRows {
		reqID := requestIDFromContext(c)
		log.Printf("[UPLOAD][%s] duplicate-check failed wallet=%s mode=%s err=%v", reqID, wallet, registrationMode, err)
		errMsg := "Upload failed during duplicate check"
		code := "DB_DUPLICATE_CHECK_FAILED"
		if isSchemaMismatchError(err) {
			errMsg = "Database schema is not up to date (missing migration). Please apply latest migrations."
			code = "DB_SCHEMA_MISMATCH"
		}
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":     errMsg,
			"code":      code,
			"requestId": reqID,
		})
		return
	}

	// ── 6. AES-256-GCM encryption ──
	encryptedBytes, err := utils.EncryptAES(fileBytes)
	if err != nil {
		log.Printf("❌ Encryption failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "File encryption failed"})
		return
	}

	// ── 7. Upload to Pinata/IPFS ──
	ipfsURL, ipfsCID, err := utils.UploadToPinata(encryptedBytes, header.Filename)
	if err != nil {
		log.Printf("⚠️  Pinata upload FAILED: %v", err)
		if !utils.IsLocal() {
			c.JSON(http.StatusServiceUnavailable, gin.H{
				"error":  "IPFS upload failed — file cannot be stored permanently",
				"detail": err.Error(),
			})
			return
		}
		log.Println("ℹ️  Proceeding with local-only storage (dev mode)")
		ipfsCID = "local-only-" + strings.ToLower(utils.GenerateSHA256FromBytes(encryptedBytes))[:12]
		ipfsURL = "local-vault://" + header.Filename
	}

	// ── 8. Parse optional metadata (UUID-based fileId prevents timestamp collisions) ──
	fileID := "FILE-" + generateUUIDv4()
	publicID := randomString(10)
	txHash := ""
	chainIDVal, _ := strconv.ParseUint(strings.TrimSpace(os.Getenv("CHAIN_ID")), 10, 64)

	expiryStr := c.PostForm("expiryDate")
	var expiryDate *time.Time
	if expiryStr != "" {
		if t, e := time.Parse(time.RFC3339, expiryStr); e == nil {
			expiryDate = &t
		}
	}

	// ── 9. Local storage (dev only) ──
	if utils.IsLocal() {
		os.MkdirAll("backup", 0755)
		os.MkdirAll("vault", 0755)
		ext := filepath.Ext(header.Filename)
		_ = utils.SaveFileLocally("backup", fileID+"_original"+ext, encryptedBytes)
		_ = utils.SaveFileLocally("vault", header.Filename, fileBytes)
	}

	// ── 10. Extract text for forensic comparison ──
	ext := strings.ToLower(filepath.Ext(header.Filename))
	var extractedText string
	if strings.ToLower(ext) == ".docx" {
		if text, e := utils.ExtractDocxTextFromBytes(fileBytes); e == nil {
			extractedText = text
		}
	} else if utils.IsTextFile(ext) {
		extractedText = string(fileBytes)
	}

	// ── 11. Insert document record and version in a transaction ──
	now := time.Now()

	err = database.WithTransaction(ctx, func(tx pgx.Tx) error {
		// Ensure user exists
		_, err := tx.Exec(ctx,
			"INSERT INTO users (wallet_address, created_at, updated_at) VALUES ($1, NOW(), NOW()) ON CONFLICT (wallet_address) DO NOTHING",
			wallet)
		if err != nil {
			return err
		}

		// Insert document (with chain_id and race-safe conflict handling)
		isInst := registrationMode == "institutional"
		err = tx.QueryRow(ctx,
			`INSERT INTO documents (
				file_id, public_id, filename, file_extension, original_hash,
				encrypted_url, ipfs_cid, file_size, mime_type, backup_path,
				vault_path, extracted_text, wallet_address, tx_hash, block_number,
				status, is_revoked, is_archived, visibility, shared_with,
				expiry_date, version, uploaded_at, updated_at, chain_status,
				is_issuer_cert, self_registered, registry_version, chain_id, contract_address,
				registrant_address, registration_mode, certificate_id, recipient_address, created_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15,
				$16, $17, $18, $19, $20, $21, $22, $23, $24, $25, $26, $27, $28, $29, $30,
				$31, $32, $33, $34, $35)
			 RETURNING id`,
			fileID, publicID, header.Filename, ext, fileHash,
			ipfsURL, ipfsCID, header.Size, header.Header.Get("Content-Type"), "",
			"", extractedText, wallet, txHash, 0,
			"pending", false, false, "private", []string{},
			expiryDate, 1, now, now,
			string(utils.PENDING), isInst, !isInst, registryVersion, chainIDVal, contractAddrForRecord,
			wallet, registrationMode, certificateID, recipientAddr, now).Scan(&existingID)
		if err != nil {
			return err
		}

		// Insert initial version
		_, err = tx.Exec(ctx,
			`INSERT INTO document_versions (document_id, version, hash, timestamp, storage_path, tx_hash, created_at)
			 VALUES ($1, 1, $2, NOW(), $3, $4, NOW())`,
			existingID, fileHash, ipfsURL, txHash)
		return err
	})
	if err != nil {
		reqID := requestIDFromContext(c)
		log.Printf("[UPLOAD][%s] insert failed wallet=%s fileId=%s err=%v", reqID, wallet, fileID, err)
		errMsg := "Database save failed"
		if isSchemaMismatchError(err) {
			errMsg = "Database schema is not up to date (missing migration). Please apply latest migrations."
		}
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":     errMsg,
			"code":      "DB_INSERT_FAILED",
			"requestId": reqID,
		})
		return
	}

	log.Printf("💾 Saving record — fileId: %s | hash: %s | CID: %s | wallet: %s",
		fileID, fileHash, ipfsCID, wallet)

	// ── 12. Audit log ──
	LogAudit(wallet, fileID, header.Filename, "FILE_UPLOADED", "", 0,
		"File encrypted and stored. Pending blockchain seal.")

	// ── 13. Response ──
	c.JSON(http.StatusCreated, gin.H{
		"success":          true,
		"fileId":           fileID,
		"publicId":         publicID,
		"filename":         header.Filename,
		"fileHash":         fileHash,
		"ipfsCID":          ipfsCID,
		"ipfsURL":          ipfsURL,
		"encryptedUrl":     ipfsURL,
		"fileSize":         header.Size,
		"txHash":           "",
		"chainStatus":      "PENDING",
		"registryVersion":  registryVersion,
		"registrationMode": registrationMode,
		"contractAddress":  contractAddrForRecord,
		"selfRegistered":   registrationMode != "institutional",
		"message":          "File uploaded. Seal on blockchain to complete registration.",
	})
}

// SealTransaction — POST /api/seal (backend-initiated blockchain seal)
func SealTransaction(c *gin.Context) {
	wallet := walletAddressFromContext(c)
	if wallet == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Authentication required"})
		return
	}

	var body struct {
		FileID  string `json:"fileId" binding:"required"`
		TxHash  string `json:"txHash" binding:"required"`
		ChainID uint64 `json:"chainId"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request: " + err.Error()})
		return
	}

	if !strings.HasPrefix(body.TxHash, "0x") || len(body.TxHash) != 66 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid transaction hash format"})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Fetch the file record
	var record models.FileRecord
	err := database.QueryRow(ctx,
		`SELECT id, file_id, filename, wallet_address, COALESCE(tx_hash, ''), block_number, status, COALESCE(chain_status, '')
		 FROM documents WHERE file_id = $1`,
		body.FileID).Scan(
		&record.ID, &record.FileID, &record.Filename, &record.WalletAddress,
		&record.TxHash, &record.BlockNumber, &record.Status, &record.ChainStatus)
	if err != nil {
		if err == pgx.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "File not found"})
		} else {
			log.Printf("❌ Query error: %v", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Database query failed"})
		}
		return
	}

	// Authorization: only owner can seal
	if !strings.EqualFold(record.WalletAddress, wallet) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Access denied — you do not own this file"})
		return
	}

	// Record the txHash as PENDING (awaiting confirmation)
	err = database.Exec(ctx,
		`UPDATE documents SET tx_hash = $1, status = $2, chain_status = $3, updated_at = NOW()
		 WHERE file_id = $4`,
		body.TxHash, "pending", string(utils.PENDING), body.FileID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update transaction hash"})
		return
	}

	LogAudit(wallet, body.FileID, record.Filename, "FILE_SEALING_PENDING", body.TxHash, 0,
		"Transaction submitted for blockchain sealing — awaiting confirmation")

	c.JSON(http.StatusOK, gin.H{
		"success":     true,
		"fileId":      body.FileID,
		"txHash":      body.TxHash,
		"chainStatus": "PENDING",
		"message":     "Transaction recorded. Confirmation will be verified on-chain.",
	})
}

// ConfirmTransaction — POST /api/confirm-tx (backend validates receipt)
func ConfirmTransaction(c *gin.Context) {
	wallet := walletAddressFromContext(c)
	if wallet == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Authentication required"})
		return
	}

	var body struct {
		FileID          string `json:"fileId" binding:"required"`
		TxHash          string `json:"txHash" binding:"required"`
		RegistryVersion string `json:"registryVersion"`
		ProofID         string `json:"proofId"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request: " + err.Error()})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// Prevent transaction reuse across different documents
	var reusedFileID string
	if err := database.QueryRow(ctx,
		`SELECT file_id FROM documents WHERE LOWER(tx_hash) = LOWER($1) AND file_id <> $2 LIMIT 1`,
		body.TxHash, body.FileID).Scan(&reusedFileID); err == nil && reusedFileID != "" {
		c.JSON(http.StatusConflict, gin.H{"error": "Transaction hash already bound to another document"})
		return
	}

	// Fetch file record
	var record models.FileRecord
	err := database.QueryRow(ctx,
		`SELECT id, file_id, filename, wallet_address, COALESCE(tx_hash, ''), block_number, original_hash,
			COALESCE(registry_version, 'v1'), COALESCE(registration_mode, 'personal')
		 FROM documents WHERE file_id = $1`,
		body.FileID).Scan(
		&record.ID, &record.FileID, &record.Filename, &record.WalletAddress,
		&record.TxHash, &record.BlockNumber, &record.OriginalHash,
		&record.RegistryVersion, &record.RegistrationMode)
	if err != nil {
		if err == pgx.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "File not found"})
		} else {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Database query failed"})
		}
		return
	}

	if !strings.EqualFold(record.WalletAddress, wallet) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Access denied"})
		return
	}

	if !strings.EqualFold(record.TxHash, body.TxHash) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Transaction hash does not match record"})
		return
	}

	// On-chain validation: verify receipt, events, sender, contract, and authoritative proof
	rpcURL := os.Getenv("RPC_URL")
	v2Addr := os.Getenv("REGISTRY_V2_ADDRESS")
	isV2 := strings.EqualFold(record.RegistryVersion, "v2") || strings.EqualFold(body.RegistryVersion, "v2") || body.ProofID != ""

	if isV2 && rpcURL != "" && v2Addr != "" {
		v2Reader, err := utils.NewRegistryV2Reader(rpcURL, v2Addr)
		if err != nil {
			database.Exec(ctx,
				`UPDATE documents SET chain_status = $1, chain_error = $2, updated_at = NOW() WHERE file_id = $3`,
				string(utils.NETWORK_UNAVAILABLE), err.Error(), body.FileID)
			c.JSON(http.StatusOK, gin.H{
				"success":     false,
				"chainStatus": string(utils.NETWORK_UNAVAILABLE),
				"message":     "RPC unavailable — cannot verify V2 registration",
			})
			return
		}
		defer v2Reader.Close()

		proof, blockNumber, vErr := v2Reader.VerifyReceiptAndRegistration(
			common.HexToHash(body.TxHash), wallet, record.OriginalHash,
		)
		if vErr != nil {
			database.Exec(ctx,
				`UPDATE documents SET chain_status = $1, chain_error = $2, updated_at = NOW() WHERE file_id = $3`,
				string(utils.REGISTRATION_FAILED), vErr.Error(), body.FileID)
			c.JSON(http.StatusOK, gin.H{
				"success":     false,
				"chainStatus": string(utils.REGISTRATION_FAILED),
				"message":     vErr.Error(),
			})
			return
		}

		regMode := "personal"
		isInst := proof.Mode == 1
		if isInst {
			regMode = "institutional"
		}
		now := time.Now()
		err = database.Exec(ctx,
			`UPDATE documents SET chain_status = $1, status = $2, chain_verified_at = $3,
				updated_at = $3, chain_tx_hash = $4, chain_block_number = $5, block_number = $5,
				chain_owner = $6, chain_timestamp = $7, registry_version = 'v2',
				contract_address = $8, proof_id = $9, registrant_address = $6,
				registration_mode = $10, is_issuer_cert = $11, self_registered = $12,
				issuer_address = $13, issuer_active = $14, chain_error = ''
			 WHERE file_id = $15`,
			string(utils.VERIFIED), "valid", now, body.TxHash, blockNumber,
			proof.Registrant, proof.Timestamp, v2Addr, proof.ProofID,
			regMode, isInst, !isInst, proof.Issuer, proof.IssuerActive, body.FileID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update V2 chain status"})
			return
		}

		LogAudit(wallet, body.FileID, record.Filename, "TX_CONFIRMED_V2", body.TxHash, blockNumber,
			fmt.Sprintf("V2 mode=%s proofId=%s", regMode, proof.ProofID))

		c.JSON(http.StatusOK, gin.H{
			"success":          true,
			"fileId":           body.FileID,
			"txHash":           body.TxHash,
			"blockNumber":      blockNumber,
			"chainStatus":      string(utils.VERIFIED),
			"registryVersion":  "v2",
			"registrationMode": regMode,
			"proofId":          proof.ProofID,
			"onChainHash":      proof.DocHash,
			"chainOwner":       proof.Registrant,
			"chainTimestamp":   proof.Timestamp,
			"issuerActive":     proof.IssuerActive,
			"contractAddress":  v2Addr,
			"network":          utils.NetworkNameFromEnv(),
			"message":          "V2 registration verified on-chain",
		})
		return
	}

	contractAddr := os.Getenv("CRYPTO_VAULT_ADDRESS")
	if rpcURL != "" && contractAddr != "" {
		reader, err := utils.NewCryptoVaultReader(rpcURL, contractAddr)
		if err != nil {
			log.Printf("⚠️  Cannot connect to RPC for tx validation: %v", err)
			database.Exec(ctx,
				`UPDATE documents SET chain_status = $1, chain_error = $2, updated_at = NOW() WHERE file_id = $3`,
				string(utils.UNVERIFIED), err.Error(), body.FileID)
			c.JSON(http.StatusOK, gin.H{
				"success":     false,
				"chainStatus": "UNVERIFIED",
				"message":     "RPC unavailable — transaction recorded but not validated on-chain",
			})
			return
		}
		defer reader.Close()

		blockNumber := record.BlockNumber
		if receipt, rErr := reader.TransactionReceipt(common.HexToHash(body.TxHash)); rErr == nil && receipt != nil {
			if receipt.BlockNumber != nil {
				blockNumber = receipt.BlockNumber.Uint64()
			}
			if receipt.Status == 0 {
				database.Exec(ctx,
					`UPDATE documents SET chain_status = $1, status = $2, chain_error = $3, block_number = $4, updated_at = NOW() WHERE file_id = $5`,
					string(utils.REGISTRATION_FAILED), "failed", "Transaction reverted on-chain", blockNumber, body.FileID)
				c.JSON(http.StatusOK, gin.H{
					"success":     false,
					"fileId":      body.FileID,
					"txHash":      body.TxHash,
					"blockNumber": blockNumber,
					"chainStatus": string(utils.REGISTRATION_FAILED),
					"message":     "Transaction reverted on-chain",
				})
				return
			}
		}

		exists, isMatch, onChainHash, isRevoked, chainOwner, chainTimestamp, err := reader.VerifyFileOnCryptoVault(body.FileID, record.OriginalHash)
		if err != nil {
			log.Printf("⚠️  On-chain validation failed: %v", err)
			database.Exec(ctx,
				`UPDATE documents SET chain_status = $1, chain_error = $2, updated_at = NOW() WHERE file_id = $3`,
				string(utils.NETWORK_UNAVAILABLE), err.Error(), body.FileID)
			c.JSON(http.StatusOK, gin.H{
				"success":     false,
				"chainStatus": string(utils.NETWORK_UNAVAILABLE),
				"message":     "On-chain validation unavailable",
				"error":       err.Error(),
			})
			return
		}

		now := time.Now()
		var chainStatus string
		var status string

		if isRevoked {
			chainStatus = string(utils.REVOKED)
			status = "revoked"
		} else if !exists {
			chainStatus = string(utils.NOT_REGISTERED)
			status = "pending"
		} else if !isMatch {
			chainStatus = string(utils.HASH_MISMATCH)
			status = "hash_mismatch"
		} else {
			chainStatus = string(utils.VERIFIED)
			status = "valid"
		}

		err = database.Exec(ctx,
			`UPDATE documents SET chain_status = $1, status = $2, chain_verified_at = $3,
				updated_at = $3, chain_tx_hash = $4, chain_block_number = $5, block_number = $5,
				chain_owner = $6, chain_timestamp = $7, chain_error = ''
			 WHERE file_id = $8`,
			chainStatus, status, now, body.TxHash, blockNumber, chainOwner, chainTimestamp, body.FileID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update chain status"})
			return
		}

		LogAudit(wallet, body.FileID, record.Filename, "TX_CONFIRMED", body.TxHash, blockNumber,
			fmt.Sprintf("Chain status: %s", chainStatus))

		c.JSON(http.StatusOK, gin.H{
			"success":         chainStatus == string(utils.VERIFIED),
			"fileId":          body.FileID,
			"txHash":          body.TxHash,
			"blockNumber":     blockNumber,
			"chainStatus":     chainStatus,
			"onChainHash":     onChainHash,
			"chainOwner":      chainOwner,
			"chainTimestamp":  chainTimestamp,
			"contractAddress": contractAddr,
			"network":         utils.NetworkNameFromEnv(),
			"exists":          exists,
			"isMatch":         isMatch,
			"isRevoked":       isRevoked,
			"message":         "Transaction confirmed on-chain",
		})
		return
	}

	// No RPC configured — mark as UNVERIFIED
	database.Exec(ctx,
		`UPDATE documents SET chain_status = $1, chain_error = $2, updated_at = NOW() WHERE file_id = $3`,
		string(utils.UNVERIFIED), "RPC_URL not configured", body.FileID)
	c.JSON(http.StatusOK, gin.H{
		"success":     false,
		"chainStatus": "UNVERIFIED",
		"message":     "RPC not configured — cannot validate on-chain",
	})
}

func generateUUIDv4() string {
	b := make([]byte, 16)
	if _, err := randReader.Read(b); err != nil {
		return fmt.Sprintf("%d-%s", time.Now().UnixNano(), randomString(8))
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func randomString(n int) string {
	letters := []rune("ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789")
	s := make([]rune, n)
	buf := make([]byte, n)
	if _, err := randReader.Read(buf); err != nil {
		for i := range s {
			s[i] = letters[int(time.Now().UnixNano()+int64(i))%len(letters)]
		}
		return string(s)
	}
	for i := range s {
		s[i] = letters[int(buf[i])%len(letters)]
	}
	return string(s)
}
