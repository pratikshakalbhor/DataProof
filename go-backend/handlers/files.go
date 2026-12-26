package handlers

import (
	"context"
	"fmt"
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

// GetAllFiles — GET /api/files (authenticated, returns only caller's files)
func GetAllFiles(c *gin.Context) {
	wallet := walletAddressFromContext(c)
	if wallet == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Authentication required"})
		return
	}

	isBlockchain := c.Query("blockchain") == "true"
	includeArchived := c.Query("includeArchived") == "true"

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	query := `
		SELECT id, file_id, COALESCE(public_id, ''), filename, COALESCE(file_extension, ''), original_hash,
			COALESCE(encrypted_url, ''), COALESCE(ipfs_cid, ''), file_size, COALESCE(mime_type, ''), COALESCE(backup_path, ''), COALESCE(vault_path, ''),
			COALESCE(tampered_path, ''), COALESCE(tampered_cid, ''), COALESCE(extracted_text, ''), COALESCE(tampered_text, ''), wallet_address,
			COALESCE(tx_hash, ''), block_number, status, is_revoked, is_archived, archived_at,
			visibility, shared_with, expiry_date, version, uploaded_at, verified_at,
			updated_at, COALESCE(chain_status, ''), COALESCE(chain_owner, ''), COALESCE(chain_signer, ''), chain_timestamp,
			COALESCE(chain_ipfs_cid, ''), chain_block_number, COALESCE(chain_block_hash, ''), COALESCE(chain_tx_hash, ''),
			chain_verified_at, COALESCE(chain_error, ''), is_issuer_cert, COALESCE(issuer_address, ''), COALESCE(issuer_name, ''),
			self_registered, created_at
		FROM documents
		WHERE wallet_address = $1`
	args := []interface{}{wallet}
	argIdx := 2

	if !includeArchived {
		query += fmt.Sprintf(" AND is_archived = $%d", argIdx)
		args = append(args, false)
		argIdx++
	}

	if isBlockchain {
		query += " AND tx_hash != '' AND tx_hash IS NOT NULL"
	}

	query += " ORDER BY uploaded_at DESC"

	rows, err := database.Query(ctx, query, args...)
	if err != nil {
		log.Printf("❌ PostgreSQL Find failed: %v", err)
		c.JSON(http.StatusOK, gin.H{"success": true, "files": []models.FileRecord{}, "count": 0})
		return
	}
	defer rows.Close()

	var files []models.FileRecord
	for rows.Next() {
		var f models.FileRecord
		var sharedWith []string
		if err := rows.Scan(
			&f.ID, &f.FileID, &f.PublicID, &f.Filename, &f.FileExtension, &f.OriginalHash,
			&f.EncryptedURL, &f.IpfsCID, &f.FileSize, &f.MimeType, &f.BackupPath, &f.VaultPath,
			&f.TamperedPath, &f.TamperedCID, &f.ExtractedText, &f.TamperedText, &f.WalletAddress,
			&f.TxHash, &f.BlockNumber, &f.Status, &f.IsRevoked, &f.IsArchived, &f.ArchivedAt,
			&f.Visibility, &sharedWith, &f.ExpiryDate, &f.Version, &f.UploadedAt, &f.VerifiedAt,
			&f.UpdatedAt, &f.ChainStatus, &f.ChainOwner, &f.ChainSigner, &f.ChainTimestamp,
			&f.ChainIPFSCID, &f.ChainBlockNumber, &f.ChainBlockHash, &f.ChainTxHash,
			&f.ChainVerifiedAt, &f.ChainError, &f.IsIssuerCert, &f.IssuerAddress, &f.IssuerName,
			&f.SelfRegistered, &f.CreatedAt,
		); err != nil {
			log.Printf("❌ Failed to scan file row: %v", err)
			continue
		}
		f.SharedWith = sharedWith
		files = append(files, f)
	}

	if files == nil {
		files = []models.FileRecord{}
	}

	// Strip sensitive fields from response (wallet address already known to caller)
	for i := range files {
		files[i].WalletAddress = ""
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "files": files, "count": len(files)})
}

// GetFileByID — GET /api/files/:id (authenticated, owner or public)
func GetFileByID(c *gin.Context) {
	fileID := c.Param("id")
	wallet := walletAddressFromContext(c)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var record models.FileRecord
	var sharedWith []string
	err := database.QueryRow(ctx,
		`SELECT id, file_id, COALESCE(public_id, ''), filename, COALESCE(file_extension, ''), original_hash,
			COALESCE(encrypted_url, ''), COALESCE(ipfs_cid, ''), file_size, COALESCE(mime_type, ''), COALESCE(backup_path, ''), COALESCE(vault_path, ''),
			COALESCE(tampered_path, ''), COALESCE(tampered_cid, ''), COALESCE(extracted_text, ''), COALESCE(tampered_text, ''), wallet_address,
			COALESCE(tx_hash, ''), block_number, status, is_revoked, is_archived, archived_at,
			visibility, shared_with, expiry_date, version, uploaded_at, verified_at,
			updated_at, COALESCE(chain_status, ''), COALESCE(chain_owner, ''), COALESCE(chain_signer, ''), chain_timestamp,
			COALESCE(chain_ipfs_cid, ''), chain_block_number, COALESCE(chain_block_hash, ''), COALESCE(chain_tx_hash, ''),
			chain_verified_at, COALESCE(chain_error, ''), is_issuer_cert, COALESCE(issuer_address, ''), COALESCE(issuer_name, ''),
			self_registered, created_at
		 FROM documents WHERE file_id = $1`,
		fileID).Scan(
		&record.ID, &record.FileID, &record.PublicID, &record.Filename, &record.FileExtension, &record.OriginalHash,
		&record.EncryptedURL, &record.IpfsCID, &record.FileSize, &record.MimeType, &record.BackupPath, &record.VaultPath,
		&record.TamperedPath, &record.TamperedCID, &record.ExtractedText, &record.TamperedText, &record.WalletAddress,
		&record.TxHash, &record.BlockNumber, &record.Status, &record.IsRevoked, &record.IsArchived, &record.ArchivedAt,
		&record.Visibility, &sharedWith, &record.ExpiryDate, &record.Version, &record.UploadedAt, &record.VerifiedAt,
		&record.UpdatedAt, &record.ChainStatus, &record.ChainOwner, &record.ChainSigner, &record.ChainTimestamp,
		&record.ChainIPFSCID, &record.ChainBlockNumber, &record.ChainBlockHash, &record.ChainTxHash,
		&record.ChainVerifiedAt, &record.ChainError, &record.IsIssuerCert, &record.IssuerAddress, &record.IssuerName,
		&record.SelfRegistered, &record.CreatedAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "File not found"})
		} else {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Database query failed"})
		}
		return
	}
	record.SharedWith = sharedWith

	// Authorization: owner or public document
	if !strings.EqualFold(record.WalletAddress, wallet) && record.Visibility != "public" {
		c.JSON(http.StatusForbidden, gin.H{"error": "Access denied — you do not own this document"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "file": record})
}

// RevokeFile — PUT /api/files/:id/revoke (authenticated, owner only)
func RevokeFile(c *gin.Context) {
	fileID := c.Param("id")
	wallet := walletAddressFromContext(c)
	if wallet == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Authentication required"})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var record models.FileRecord
	err := database.QueryRow(ctx,
		`SELECT id, file_id, filename, wallet_address, COALESCE(tx_hash, ''), block_number, is_revoked
		 FROM documents WHERE file_id = $1`,
		fileID).Scan(&record.ID, &record.FileID, &record.Filename, &record.WalletAddress,
		&record.TxHash, &record.BlockNumber, &record.IsRevoked)
	if err != nil {
		if err == pgx.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "File not found"})
		} else {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Database query failed"})
		}
		return
	}

	if !strings.EqualFold(record.WalletAddress, wallet) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Access denied — you do not own this document"})
		return
	}

	if record.IsRevoked {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Already revoked"})
		return
	}

	now := time.Now()
	err = database.Exec(ctx,
		`UPDATE documents SET is_revoked = TRUE, status = $1, is_archived = TRUE,
			archived_at = $2, updated_at = $2 WHERE file_id = $3`,
		"revoked", now, fileID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Revoke failed"})
		return
	}

	LogAudit(wallet, fileID, record.Filename, "FILE_REVOKED", record.TxHash, record.BlockNumber,
		"Owner revoked document")
	NotifyRevoked(wallet, record.Filename, fileID)

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": fileID + " revoked successfully",
	})
}

// GetFileVersions — GET /api/files/:id/versions (authenticated, owner or public)
func GetFileVersions(c *gin.Context) {
	fileID := c.Param("id")
	wallet := walletAddressFromContext(c)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// First verify ownership/access
	var walletAddr string
	var visibility string
	err := database.QueryRow(ctx,
		`SELECT wallet_address, visibility FROM documents WHERE file_id = $1`,
		fileID).Scan(&walletAddr, &visibility)
	if err != nil {
		if err == pgx.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "File not found"})
		} else {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Database query failed"})
		}
		return
	}

	if !strings.EqualFold(walletAddr, wallet) && visibility != "public" {
		c.JSON(http.StatusForbidden, gin.H{"error": "Access denied"})
		return
	}

	// Fetch versions
	rows, err := database.Query(ctx,
		`SELECT id, document_id, version, hash, timestamp, storage_path, tx_hash, created_at
		 FROM document_versions WHERE document_id = (SELECT id FROM documents WHERE file_id = $1)
		 ORDER BY version`,
		fileID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch versions"})
		return
	}
	defer rows.Close()

	var versions []models.DocumentVersion
	for rows.Next() {
		var v models.DocumentVersion
		if err := rows.Scan(&v.ID, &v.DocumentID, &v.Version, &v.Hash, &v.Timestamp,
			&v.StoragePath, &v.TxHash, &v.CreatedAt); err != nil {
			continue
		}
		versions = append(versions, v)
	}

	if versions == nil {
		versions = []models.DocumentVersion{}
	}

	c.JSON(http.StatusOK, gin.H{
		"success":  true,
		"fileId":   fileID,
		"versions": versions,
		"total":    len(versions),
	})
}

// GetStats — GET /api/stats (authenticated, caller's stats only)
func GetStats(c *gin.Context) {
	wallet := walletAddressFromContext(c)
	if wallet == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Authentication required"})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var total, secure, tampered, archived, pending int64

	database.QueryRow(ctx, `SELECT COUNT(*) FROM documents WHERE wallet_address = $1`, wallet).Scan(&total)
	database.QueryRow(ctx, `SELECT COUNT(*) FROM documents WHERE wallet_address = $1 AND status IN ('valid','SECURE')`, wallet).Scan(&secure)
	database.QueryRow(ctx, `SELECT COUNT(*) FROM documents WHERE wallet_address = $1 AND status = 'tampered'`, wallet).Scan(&tampered)
	database.QueryRow(ctx, `SELECT COUNT(*) FROM documents WHERE wallet_address = $1 AND is_archived = TRUE`, wallet).Scan(&archived)
	database.QueryRow(ctx, `SELECT COUNT(*) FROM documents WHERE wallet_address = $1 AND status = 'pending'`, wallet).Scan(&pending)

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"stats": gin.H{
			"total":    total,
			"secure":   secure,
			"tampered": tampered,
			"archived": archived,
			"pending":  pending,
		},
	})
}

// UpdateVisibility — PUT /api/files/:id/visibility (authenticated, owner only)
func UpdateVisibility(c *gin.Context) {
	fileID := c.Param("id")
	wallet := walletAddressFromContext(c)
	if wallet == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Authentication required"})
		return
	}

	var body struct {
		Visibility string   `json:"visibility"`
		SharedWith []string `json:"sharedWith"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request"})
		return
	}

	if body.Visibility != "private" && body.Visibility != "public" && body.Visibility != "shared" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid visibility — use private/public/shared"})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var exists bool
	err := database.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM documents WHERE file_id = $1 AND wallet_address = $2)`,
		fileID, wallet).Scan(&exists)
	if err != nil || !exists {
		c.JSON(http.StatusNotFound, gin.H{"error": "File not found or access denied"})
		return
	}

	now := time.Now()
	err = database.Exec(ctx,
		`UPDATE documents SET visibility = $1, shared_with = $2, updated_at = $3 WHERE file_id = $4`,
		body.Visibility, body.SharedWith, now, fileID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Update failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success":    true,
		"fileId":     fileID,
		"visibility": body.Visibility,
		"sharedWith": body.SharedWith,
	})
}

// UpdateTxHash — PATCH /api/files/:id/tx (authenticated, owner only)
func UpdateTxHash(c *gin.Context) {
	fileID := c.Param("id")
	wallet := walletAddressFromContext(c)
	if wallet == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Authentication required"})
		return
	}

	var body struct {
		TxHash      string `json:"txHash"`
		BlockNumber uint64 `json:"blockNumber"`
		ChainStatus string `json:"chainStatus"`
		ChainError  string `json:"chainError"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request"})
		return
	}

	if body.TxHash != "" && (!strings.HasPrefix(body.TxHash, "0x") || len(body.TxHash) != 66) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid transaction hash format"})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var currentChainStatus string
	err := database.QueryRow(ctx, `SELECT COALESCE(chain_status, '') FROM documents WHERE file_id = $1 AND wallet_address = $2`,
		fileID, wallet).Scan(&currentChainStatus)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "File not found or access denied"})
		return
	}

	now := time.Now()
	if body.TxHash != "" {
		err = database.Exec(ctx,
			`UPDATE documents SET tx_hash = $1, block_number = $2, status = $3,
				chain_status = $4, updated_at = $5 WHERE file_id = $6`,
			body.TxHash, body.BlockNumber, "pending", string(utils.PENDING), now, fileID)
	} else if body.ChainStatus == string(utils.REGISTRATION_FAILED) && currentChainStatus != string(utils.VERIFIED) {
		err = database.Exec(ctx,
			`UPDATE documents SET status = $1, chain_status = $2, chain_error = $3, updated_at = $4 WHERE file_id = $5`,
			"pending", string(utils.REGISTRATION_FAILED), body.ChainError, now, fileID)
	} else {
		err = database.Exec(ctx,
			`UPDATE documents SET block_number = $1, updated_at = $2 WHERE file_id = $3`,
			body.BlockNumber, now, fileID)
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Update failed"})
		return
	}

	LogAudit(wallet, fileID, "", "TX_HASH_UPDATED", body.TxHash, body.BlockNumber,
		"Transaction hash recorded — pending on-chain confirmation")

	c.JSON(http.StatusOK, gin.H{"success": true, "txHash": body.TxHash})
}

// ArchiveFile — PUT /api/files/:id/archive (authenticated, owner only)
func ArchiveFile(c *gin.Context) {
	fileID := c.Param("id")
	wallet := walletAddressFromContext(c)
	if wallet == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Authentication required"})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var walletAddr string
	err := database.QueryRow(ctx, `SELECT wallet_address FROM documents WHERE file_id = $1`,
		fileID).Scan(&walletAddr)
	if err != nil {
		if err == pgx.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "File not found"})
		} else {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Database query failed"})
		}
		return
	}

	if !strings.EqualFold(walletAddr, wallet) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Access denied — you do not own this document"})
		return
	}

	now := time.Now()
	err = database.Exec(ctx,
		`UPDATE documents SET is_archived = TRUE, archived_at = $1, status = $2, updated_at = $1 WHERE file_id = $3`,
		now, "ARCHIVED", fileID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Archive failed"})
		return
	}

	LogAudit(wallet, fileID, "", "FILE_ARCHIVED", "", 0, "File moved to archive")

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "File moved to archive"})
}

// GetArchivedFiles — GET /api/files/archive/all (authenticated, caller's archives)
func GetArchivedFiles(c *gin.Context) {
	wallet := walletAddressFromContext(c)
	if wallet == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Authentication required"})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	rows, err := database.Query(ctx,
		`SELECT id, file_id, COALESCE(public_id, ''), filename, COALESCE(file_extension, ''), original_hash,
			COALESCE(encrypted_url, ''), COALESCE(ipfs_cid, ''), file_size, COALESCE(mime_type, ''), COALESCE(backup_path, ''), COALESCE(vault_path, ''),
			COALESCE(tampered_path, ''), COALESCE(tampered_cid, ''), COALESCE(extracted_text, ''), COALESCE(tampered_text, ''), wallet_address,
			COALESCE(tx_hash, ''), block_number, status, is_revoked, is_archived, archived_at,
			visibility, shared_with, expiry_date, version, uploaded_at, verified_at,
			updated_at, COALESCE(chain_status, ''), COALESCE(chain_owner, ''), COALESCE(chain_signer, ''), chain_timestamp,
			COALESCE(chain_ipfs_cid, ''), chain_block_number, COALESCE(chain_block_hash, ''), COALESCE(chain_tx_hash, ''),
			chain_verified_at, COALESCE(chain_error, ''), is_issuer_cert, COALESCE(issuer_address, ''), COALESCE(issuer_name, ''),
			self_registered, created_at
		 FROM documents WHERE wallet_address = $1 AND is_archived = TRUE ORDER BY uploaded_at DESC`,
		wallet)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": true, "files": []interface{}{}})
		return
	}
	defer rows.Close()

	var files []models.FileRecord
	for rows.Next() {
		var f models.FileRecord
		var sharedWith []string
		if err := rows.Scan(
			&f.ID, &f.FileID, &f.PublicID, &f.Filename, &f.FileExtension, &f.OriginalHash,
			&f.EncryptedURL, &f.IpfsCID, &f.FileSize, &f.MimeType, &f.BackupPath, &f.VaultPath,
			&f.TamperedPath, &f.TamperedCID, &f.ExtractedText, &f.TamperedText, &f.WalletAddress,
			&f.TxHash, &f.BlockNumber, &f.Status, &f.IsRevoked, &f.IsArchived, &f.ArchivedAt,
			&f.Visibility, &sharedWith, &f.ExpiryDate, &f.Version, &f.UploadedAt, &f.VerifiedAt,
			&f.UpdatedAt, &f.ChainStatus, &f.ChainOwner, &f.ChainSigner, &f.ChainTimestamp,
			&f.ChainIPFSCID, &f.ChainBlockNumber, &f.ChainBlockHash, &f.ChainTxHash,
			&f.ChainVerifiedAt, &f.ChainError, &f.IsIssuerCert, &f.IssuerAddress, &f.IssuerName,
			&f.SelfRegistered, &f.CreatedAt,
		); err != nil {
			continue
		}
		f.SharedWith = sharedWith
		files = append(files, f)
	}

	if files == nil {
		files = []models.FileRecord{}
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "files": files})
}

// RestoreFromArchive — PUT /api/files/:id/restore-archive (authenticated, owner only)
func RestoreFromArchive(c *gin.Context) {
	fileID := c.Param("id")
	wallet := walletAddressFromContext(c)
	if wallet == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Authentication required"})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var walletAddr string
	var filename string
	err := database.QueryRow(ctx,
		`SELECT wallet_address, filename FROM documents WHERE file_id = $1`,
		fileID).Scan(&walletAddr, &filename)
	if err != nil {
		if err == pgx.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "File not found"})
		} else {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Database query failed"})
		}
		return
	}

	if !strings.EqualFold(walletAddr, wallet) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Access denied — you do not own this document"})
		return
	}

	now := time.Now()
	err = database.Exec(ctx,
		`UPDATE documents SET is_archived = FALSE, archived_at = NULL, status = $1, updated_at = $2 WHERE file_id = $3`,
		"SECURE", now, fileID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Restore failed"})
		return
	}

	LogAudit(wallet, fileID, filename, "FILE_RESTORED", "", 0, "File restored from archive")
	NotifyRestored(wallet, filename, fileID)

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "File restored from archive"})
}

// PermanentDeleteFile — DELETE /api/files/:id/permanent (authenticated, owner only)
func PermanentDeleteFile(c *gin.Context) {
	fileID := c.Param("id")
	wallet := walletAddressFromContext(c)
	if wallet == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Authentication required"})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var walletAddr string
	var filename string
	var txHash string
	err := database.QueryRow(ctx,
		`SELECT wallet_address, filename, COALESCE(tx_hash, '') FROM documents WHERE file_id = $1`,
		fileID).Scan(&walletAddr, &filename, &txHash)
	if err != nil {
		if err == pgx.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "File not found"})
		} else {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Database query failed"})
		}
		return
	}

	if !strings.EqualFold(walletAddr, wallet) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Access denied — you do not own this document"})
		return
	}

	err = database.Exec(ctx, `DELETE FROM documents WHERE file_id = $1`, fileID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Delete failed"})
		return
	}

	LogAudit(wallet, fileID, filename, "FILE_PERMANENT_DELETED", txHash, 0,
		"File permanently deleted by owner")

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "File permanently deleted"})
}

// PublicVerify — GET /api/public/verify/:id (no auth — minimal info only)
func PublicVerify(c *gin.Context) {
	fileId := c.Param("id")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var record struct {
		FileID       string
		Filename     string
		Status       string
		OriginalHash string
		TxHash       string
		UploadedAt   time.Time
		ChainStatus  string
		IsRevoked    bool
	}
	err := database.QueryRow(ctx,
		`SELECT file_id, filename, status, original_hash, COALESCE(tx_hash, ''), uploaded_at,
			COALESCE(chain_status, ''), is_revoked FROM documents WHERE file_id = $1`,
		fileId).Scan(
		&record.FileID, &record.Filename, &record.Status, &record.OriginalHash,
		&record.TxHash, &record.UploadedAt, &record.ChainStatus, &record.IsRevoked)
	if err != nil {
		if err == pgx.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "Verify link invalid or expired"})
		} else {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Database query failed"})
		}
		return
	}

	// Only expose minimal verification info — no wallet, no IPFS CID, no internal paths
	resp := gin.H{
		"fileId":     record.FileID,
		"fileName":   record.Filename,
		"status":     record.Status,
		"hash":       record.OriginalHash,
		"txHash":     record.TxHash,
		"uploadedAt": record.UploadedAt,
		"network":    "Ethereum Sepolia Testnet",
	}

	if record.ChainStatus != "" {
		resp["chainStatus"] = record.ChainStatus
	}
	if record.IsRevoked {
		resp["revoked"] = true
	}

	c.JSON(http.StatusOK, resp)
}

// DownloadOriginal — GET /api/files/:id/download (authenticated, owner or public)
func DownloadOriginal(c *gin.Context) {
	fileID := c.Param("id")
	wallet := walletAddressFromContext(c)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var record struct {
		Filename      string
		IpfsCID       string
		VaultPath     string
		BackupPath    string
		WalletAddress string
		MimeType      string
	}
	err := database.QueryRow(ctx,
		`SELECT filename, COALESCE(ipfs_cid, ''), vault_path, backup_path, wallet_address, COALESCE(mime_type, '')
		 FROM documents WHERE file_id = $1`,
		fileID).Scan(&record.Filename, &record.IpfsCID, &record.VaultPath,
		&record.BackupPath, &record.WalletAddress, &record.MimeType)
	if err != nil {
		if err == pgx.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "File not found", "fileId": fileID})
		} else {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Database query failed"})
		}
		return
	}

	// Authorization: owner or public document
	var visibility string
	database.QueryRow(ctx, `SELECT visibility FROM documents WHERE file_id = $1`, fileID).Scan(&visibility)

	if !strings.EqualFold(record.WalletAddress, wallet) && visibility != "public" {
		c.JSON(http.StatusForbidden, gin.H{"error": "Access denied — you do not own this document"})
		return
	}

	filename := record.Filename
	if filename == "" {
		filename = fileID + ".bin"
	}

	// 1. Try IPFS first
	if record.IpfsCID != "" && !strings.HasPrefix(record.IpfsCID, "local-only") {
		data, err := utils.FetchFromIPFS(record.IpfsCID)
		if err == nil && len(data) > 0 {
			c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
			c.Header("Content-Type", "application/octet-stream")
			c.Data(http.StatusOK, "application/octet-stream", data)
			return
		}
	}

	// 2. Local fallback (dev only)
	if utils.IsLocal() {
		if record.VaultPath != "" {
			if data, err := utils.ReadFileLocally(record.VaultPath); err == nil {
				c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
				c.Data(http.StatusOK, "application/octet-stream", data)
				return
			}
		}
		backupPaths := []string{
			record.BackupPath,
			filepath.Join("backup", fileID+"_original"+filepath.Ext(filename)),
		}
		for _, p := range backupPaths {
			if p == "" {
				continue
			}
			if data, err := utils.ReadFileLocally(p); err == nil {
				decrypted, err := utils.DecryptAES(data)
				if err == nil {
					c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
					c.Data(http.StatusOK, "application/octet-stream", decrypted)
					return
				}
			}
		}
	}

	c.JSON(http.StatusNotFound, gin.H{
		"error":  "File not available",
		"fileId": fileID,
	})
}

// DownloadModified — GET /api/files/:id/download-modified
// Downloads the tampered/modified document associated with the original.
func DownloadModified(c *gin.Context) {
	fileID := c.Param("id")
	wallet := walletAddressFromContext(c)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var record struct {
		Filename      string
		FileExtension string
		TamperedPath  string
		TamperedCID   string
		WalletAddress string
		MimeType      string
	}
	err := database.QueryRow(ctx,
		`SELECT filename, COALESCE(file_extension, ''), COALESCE(tampered_path, ''), COALESCE(tampered_cid, ''),
			wallet_address, COALESCE(mime_type, '')
		 FROM documents WHERE file_id = $1`,
		fileID).Scan(&record.Filename, &record.FileExtension, &record.TamperedPath,
		&record.TamperedCID, &record.WalletAddress, &record.MimeType)
	if err != nil {
		if err == pgx.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "File not found", "fileId": fileID})
		} else {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Database query failed"})
		}
		return
	}

	if record.TamperedPath == "" && record.TamperedCID == "" {
		c.JSON(http.StatusNotFound, gin.H{"error": "No modified document available for this file", "fileId": fileID})
		return
	}

	// Authorization: owner only
	if !strings.EqualFold(record.WalletAddress, wallet) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Access denied — you do not own this document"})
		return
	}

	filename := record.Filename
	if filename == "" {
		filename = fileID + "_modified" + record.FileExtension
	}
	if record.FileExtension != "" && !strings.HasSuffix(filename, record.FileExtension) {
		filename = filename + record.FileExtension
	}

	mimeType := record.MimeType
	if mimeType == "" {
		mimeType = detectMime(filename)
	}

	// 1. Try local tampered path (dev mode)
	if record.TamperedPath != "" {
		data, err := os.ReadFile(record.TamperedPath)
		if err == nil && len(data) > 0 {
			c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
			c.Header("Content-Type", mimeType)
			c.Header("Access-Control-Expose-Headers", "Content-Disposition")
			c.Data(http.StatusOK, mimeType, data)
			return
		}
	}

	// 2. Try IPFS tampered CID
	if record.TamperedCID != "" {
		data, err := utils.FetchFromIPFS(record.TamperedCID)
		if err == nil && len(data) > 0 {
			// FetchFromIPFS returns decrypted bytes.
			c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
			c.Header("Content-Type", mimeType)
			c.Header("Access-Control-Expose-Headers", "Content-Disposition")
			c.Data(http.StatusOK, mimeType, data)
			return
		}
		log.Printf("Failed to fetch tampered file from IPFS (cid=%s, fileId=%s): %v", record.TamperedCID, fileID, err)
	}

	c.JSON(http.StatusNotFound, gin.H{
		"error":  "Modified document not available",
		"fileId": fileID,
	})
}

// Trash aliases
func GetTrashFiles(c *gin.Context) {
	GetArchivedFiles(c)
}

func RestoreFromTrash(c *gin.Context) {
	RestoreFromArchive(c)
}

func TrashFile(c *gin.Context) {
	ArchiveFile(c)
}
