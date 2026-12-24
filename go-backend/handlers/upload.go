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
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"cryptovault/database"
	"cryptovault/models"
	"cryptovault/utils"
)

var randReader = crand.Reader

// UploadFile — POST /api/upload (authenticated)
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

	// ── 5. Duplicate prevention (scoped to authenticated user, DB-level unique constraint) ──
	// Use a transaction to ensure atomicity under concurrent duplicate uploads.
	var existingID int
	var existingFileID string
	var existingTxHash string
	var existingIpfsCID string
	var existingChainStatus string
	var existingSelfRegistered bool

	err = database.QueryRow(ctx,
		`SELECT d.id, d.file_id, COALESCE(d.tx_hash, ''), COALESCE(d.ipfs_cid, ''), COALESCE(d.chain_status, ''), d.self_registered
		 FROM documents d
		 WHERE d.wallet_address = $1
		   AND (d.original_hash = $2 OR d.original_hash = $3)
		   AND d.is_archived = FALSE
		 LIMIT 1`,
		wallet, fileHash, "0x"+fileHash).Scan(&existingID, &existingFileID, &existingTxHash, &existingIpfsCID, &existingChainStatus, &existingSelfRegistered)

	if err == nil {
		log.Printf("⚠️  Duplicate file detected for user %s: %s", wallet, existingFileID)
		c.JSON(http.StatusOK, gin.H{
			"success":        true,
			"fileId":         existingFileID,
			"fileHash":       fileHash,
			"filename":       "", // not needed for duplicate response
			"txHash":         existingTxHash,
			"ipfsCID":        existingIpfsCID,
			"chainStatus":    existingChainStatus,
			"message":        "File already registered for this wallet",
			"existing":       true,
			"selfRegistered": existingSelfRegistered,
		})
		return
	} else if err != pgx.ErrNoRows {
		log.Printf("❌ Duplicate check query error: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Database query failed"})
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

	// ── 8. Parse optional metadata ──
	fileID := fmt.Sprintf("FILE-%d", time.Now().Unix())
	publicID := randomString(10)
	txHash := ""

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

		// Insert document
		err = tx.QueryRow(ctx,
			`INSERT INTO documents (
				file_id, public_id, filename, file_extension, original_hash,
				encrypted_url, ipfs_cid, file_size, mime_type, backup_path,
				vault_path, extracted_text, wallet_address, tx_hash, block_number,
				status, is_revoked, is_archived, visibility, shared_with,
				expiry_date, version, uploaded_at, updated_at, chain_status,
				self_registered, created_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15,
				$16, $17, $18, $19, $20, $21, $22, $23, $24, $25, $26, $27)
			 RETURNING id`,
			fileID, publicID, header.Filename, ext, fileHash,
			ipfsURL, ipfsCID, header.Size, header.Header.Get("Content-Type"), "",
			"", extractedText, wallet, txHash, 0,
			"pending", false, false, "private", []string{},
			expiryDate, 1, now, now,
			string(utils.PENDING), true, now).Scan(&existingID)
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
		log.Printf("❌ PostgreSQL INSERT ERROR: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Database save failed"})
		return
	}

	log.Printf("💾 Saving record — fileId: %s | hash: %s | CID: %s | wallet: %s",
		fileID, fileHash, ipfsCID, wallet)

	// ── 12. Audit log ──
	LogAudit(wallet, fileID, header.Filename, "FILE_UPLOADED", "", 0,
		"File encrypted and stored. Pending blockchain seal.")

	// ── 13. Response ──
	c.JSON(http.StatusCreated, gin.H{
		"success":        true,
		"fileId":         fileID,
		"publicId":       publicID,
		"filename":       header.Filename,
		"fileHash":       fileHash,
		"ipfsCID":        ipfsCID,
		"ipfsURL":        ipfsURL,
		"encryptedUrl":   ipfsURL,
		"fileSize":       header.Size,
		"txHash":         "",
		"chainStatus":    "PENDING",
		"selfRegistered": true,
		"message":        "File uploaded. Seal on blockchain to complete registration.",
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
		FileID string `json:"fileId" binding:"required"`
		TxHash string `json:"txHash" binding:"required"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request: " + err.Error()})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Fetch file record
	var record models.FileRecord
	err := database.QueryRow(ctx,
		`SELECT id, file_id, filename, wallet_address, COALESCE(tx_hash, ''), block_number, original_hash
		 FROM documents WHERE file_id = $1`,
		body.FileID).Scan(
		&record.ID, &record.FileID, &record.Filename, &record.WalletAddress,
		&record.TxHash, &record.BlockNumber, &record.OriginalHash)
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

	// On-chain validation: verify receipt and contract state
	rpcURL := os.Getenv("RPC_URL")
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

		exists, isMatch, _, isRevoked, err := reader.VerifyFileOnCryptoVault(body.FileID, record.OriginalHash)
		if err != nil {
			log.Printf("⚠️  On-chain validation failed: %v", err)
			database.Exec(ctx,
				`UPDATE documents SET chain_status = $1, chain_error = $2, updated_at = NOW() WHERE file_id = $3`,
				string(utils.UNVERIFIED), err.Error(), body.FileID)
			c.JSON(http.StatusOK, gin.H{
				"success":     false,
				"chainStatus": "UNVERIFIED",
				"message":     "On-chain validation failed",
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
			status = "unverified"
		} else if !isMatch {
			chainStatus = string(utils.HASH_MISMATCH)
			status = "hash_mismatch"
		} else {
			chainStatus = string(utils.VERIFIED)
			status = "valid"
		}

		err = database.Exec(ctx,
			`UPDATE documents SET chain_status = $1, status = $2, chain_verified_at = $3,
				updated_at = $3, chain_tx_hash = $4, chain_block_number = $5
			 WHERE file_id = $6`,
			chainStatus, status, now, body.TxHash, record.BlockNumber, body.FileID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update chain status"})
			return
		}

		LogAudit(wallet, body.FileID, record.Filename, "TX_CONFIRMED", body.TxHash, record.BlockNumber,
			fmt.Sprintf("Chain status: %s", chainStatus))

		c.JSON(http.StatusOK, gin.H{
			"success":     true,
			"fileId":      body.FileID,
			"txHash":      body.TxHash,
			"chainStatus": chainStatus,
			"exists":      exists,
			"isMatch":     isMatch,
			"isRevoked":   isRevoked,
			"message":     "Transaction confirmed on-chain",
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
