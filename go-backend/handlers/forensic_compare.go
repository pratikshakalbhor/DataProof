package handlers

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"cryptovault/database"
	"cryptovault/models"
	"cryptovault/utils"
)

// ── Helpers ──────────────────────────────────────────────────

func countType(changes []map[string]interface{}, typ string) int {
	n := 0
	for _, c := range changes {
		if c["type"] == typ {
			n++
		}
	}
	return n
}
func sha256Hex(data []byte) string {
	h := sha256.Sum256(data)
	return fmt.Sprintf("%x", h)
}

func isTextContent(data []byte) bool {
	if len(data) == 0 {
		return true
	}
	sample := data
	if len(sample) > 8192 {
		sample = data[:8192]
	}
	return utf8.Valid(sample)
}

func riskScore(a, b []byte) int {
	if sha256Hex(a) == sha256Hex(b) {
		return 0
	}
	maxLen := len(a)
	if len(b) > maxLen {
		maxLen = len(b)
	}
	minLen := len(a)
	if len(b) < minLen {
		minLen = len(b)
	}
	diff := 0
	for i := 0; i < minLen; i++ {
		if a[i] != b[i] {
			diff++
		}
	}
	diff += maxLen - minLen
	score := int(float64(diff) / float64(maxLen) * 100)
	if score < 5 {
		score = 5
	}
	if score > 100 {
		score = 100
	}
	return score
}

func riskLevel(score int) string {
	switch {
	case score == 0:
		return "SECURE"
	case score <= 20:
		return "LOW"
	case score <= 50:
		return "MEDIUM"
	case score <= 80:
		return "HIGH"
	default:
		return "CRITICAL"
	}
}

func detectMime(filename string) string {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".docx":
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case ".pdf":
		return "application/pdf"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".txt":
		return "text/plain"
	case ".json":
		return "application/json"
	case ".csv":
		return "text/csv"
	case ".md":
		return "text/markdown"
	default:
		return "application/octet-stream"
	}
}

// generateLineDiff produces a diff array from two texts
func generateLineDiff(origText, tampText string) []map[string]interface{} {
	origLines := splitLines(origText)
	tampLines := splitLines(tampText)

	changes := []map[string]interface{}{}
	added, removed, modified := 0, 0, 0

	maxLines := len(origLines)
	if len(tampLines) > maxLines {
		maxLines = len(tampLines)
	}

	for i := 0; i < maxLines && len(changes) < 100; i++ {
		orig := ""
		tamp := ""
		if i < len(origLines) {
			orig = origLines[i]
		}
		if i < len(tampLines) {
			tamp = tampLines[i]
		}

		if orig == tamp {
			continue
		}

		lineNum := i + 1
		if orig == "" {
			changes = append(changes, map[string]interface{}{
				"line": lineNum, "type": "added",
				"before": "", "after": tamp,
			})
			added++
		} else if tamp == "" {
			changes = append(changes, map[string]interface{}{
				"line": lineNum, "type": "removed",
				"before": orig, "after": "",
			})
			removed++
		} else {
			changes = append(changes, map[string]interface{}{
				"line": lineNum, "type": "modified",
				"before": orig, "after": tamp,
			})
			modified++
		}
	}

	_ = added
	_ = removed
	_ = modified

	return changes
}

func splitLines(text string) []string {
	var lines []string
	scanner := bufio.NewScanner(strings.NewReader(text))
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	return lines
}

// ═════════════════════════════════════════════════════════════════════════════════
// readOriginalBytes — IPFS-first, local fallback
// This is the KEY fix for production deployment.
// Production (Render) has no local disk → must fetch from IPFS.
// ═════════════════════════════════════════════════════════════════════════════════
func readOriginalBytes(record models.FileRecord) ([]byte, error) {
	var ipfsErr error
	hasCID := record.IpfsCID != "" && !strings.HasPrefix(record.IpfsCID, "local-only")

	// 1. Try IPFS first (works in both local and production)
	if hasCID {
		fmt.Printf("[readOriginal] Fetching from IPFS CID: %s\n", record.IpfsCID)
		data, err := utils.FetchFromIPFS(record.IpfsCID)
		if err == nil && len(data) > 0 {
			fmt.Printf("[readOriginal] Got %d bytes from IPFS\n", len(data))
			return data, nil
		}
		ipfsErr = err
		fmt.Printf("[readOriginal] IPFS fetch failed: %v\n", err)
	}

	// 2. Local vault via encrypted_url (dev mode): "local-vault://<filename>"
	//    The plaintext original is stored at vault/<filename>. This handles
	//    legacy records where backup_path/vault_path columns are empty.
	if record.EncryptedURL != "" && strings.HasPrefix(record.EncryptedURL, "local-vault://") {
		vaultName := strings.TrimPrefix(record.EncryptedURL, "local-vault://")
		if raw, err := os.ReadFile(filepath.Join("vault", vaultName)); err == nil && len(raw) > 0 {
			fmt.Printf("[readOriginal] ✅ Got %d bytes from local vault (encrypted_url)\n", len(raw))
			return raw, nil
		}
	}

	// 3. Fallback to local backup (dev mode only) — explicit path
	if record.BackupPath != "" {
		raw, err := os.ReadFile(record.BackupPath)
		if err == nil {
			decrypted, decErr := utils.DecryptAES(raw)
			if decErr == nil {
				return decrypted, nil
			}
			if isTextContent(raw) || strings.EqualFold(filepath.Ext(record.Filename), ".docx") {
				fmt.Printf("[readOriginal] Warning: backup decryption failed for %s, using raw bytes: %v\n", record.FileID, decErr)
				return raw, nil
			}
			return nil, fmt.Errorf("backup found but decryption failed: %w", decErr)
		}
	}

	// 4. Derive backup path from file_id (legacy records: backup_path not populated)
	if record.BackupPath == "" && record.FileID != "" {
		derived, err := os.ReadFile(filepath.Join("backup", record.FileID+"_original"+filepath.Ext(record.Filename)))
		if err == nil {
			decrypted, decErr := utils.DecryptAES(derived)
			if decErr == nil {
				return decrypted, nil
			}
			if isTextContent(derived) || strings.EqualFold(filepath.Ext(record.Filename), ".docx") {
				fmt.Printf("[readOriginal] Warning: derived backup decryption failed for %s, using raw bytes: %v\n", record.FileID, decErr)
				return derived, nil
			}
			return nil, fmt.Errorf("derived backup found but decryption failed: %w", decErr)
		}
	}

	// 5. Fallback to local vault (dev mode only) — explicit path
	if record.VaultPath != "" {
		raw, err := os.ReadFile(record.VaultPath)
		if err == nil && len(raw) > 0 {
			return raw, nil
		}
	}

	if ipfsErr != nil {
		return nil, fmt.Errorf("original file unavailable: IPFS CID %s could not be retrieved: %w", record.IpfsCID, ipfsErr)
	}
	if !hasCID {
		return nil, fmt.Errorf("original file not available (no IPFS CID and no local backup)")
	}
	return nil, fmt.Errorf("original file not available (no IPFS/local backup)")
}

// readTamperedBytes reads the tampered file
// Priority: PostgreSQL tamperedText > local tampered path > IPFS tamperedCID
func readTamperedBytes(record models.FileRecord) ([]byte, error) {
	// 1. Try TamperedPath (local dev mode)
	if record.TamperedPath != "" {
		data, err := os.ReadFile(record.TamperedPath)
		if err == nil && len(data) > 0 {
			fmt.Printf("[readTampered] ✅ Read from TamperedPath: %s (%d bytes)\n",
				record.TamperedPath, len(data))
			return data, nil
		}
	}

	// 2. Try tamperedCID from IPFS
	if record.TamperedCID != "" {
		fmt.Printf("[readTampered] Fetching tampered from IPFS CID: %s\n", record.TamperedCID)
		data, err := utils.FetchFromIPFS(record.TamperedCID)
		if err == nil && len(data) > 0 {
			return data, nil
		}
	}

	// 3. Try standard tampered path pattern (local dev)
	cleanName := strings.ReplaceAll(record.Filename, " ", "_")
	tamperedPath := filepath.Join("tampered", record.FileID+"_"+cleanName)
	data, err := os.ReadFile(tamperedPath)
	if err == nil && len(data) > 0 {
		fmt.Printf("[readTampered] ✅ Read from standard tampered path: %s (%d bytes)\n",
			tamperedPath, len(data))
		return data, nil
	}

	return nil, fmt.Errorf("no tampered file found")
}

// ═════════════════════════════════════════════════════════════════════════════════
// ForensicCompare — GET /api/file/forensic-compare/:fileId
// Now works in production by fetching from IPFS
// ═════════════════════════════════════════════════════════════════════════════════
func ForensicCompare(c *gin.Context) {
	fileId := c.Param("fileId")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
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
		fileId).Scan(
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
			c.JSON(http.StatusNotFound, gin.H{"error": "File record not found"})
		} else {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Database query failed"})
		}
		return
	}
	record.SharedWith = sharedWith

	mimeType := record.MimeType
	if mimeType == "" {
		mimeType = detectMime(record.Filename)
	}
	ext := strings.ToLower(filepath.Ext(record.Filename))

	// ── Read ORIGINAL from IPFS (primary) or local backup (fallback) ──
	origBytes, err := readOriginalBytes(record)
	if err != nil {
		storedOrigText := strings.TrimSpace(record.ExtractedText)
		storedTampText := strings.TrimSpace(record.TamperedText)
		if storedOrigText != "" && storedTampText != "" {
			changes := generateLineDiff(storedOrigText, storedTampText)
			score := riskScore([]byte(storedOrigText), []byte(storedTampText))
			level := riskLevel(score)
			status := record.Status
			if storedOrigText != storedTampText {
				status = "tampered"
			}
			c.JSON(http.StatusOK, gin.H{
				"success": true, "tamperedAvailable": true, "comparisonMode": "text-only", "textOnlyFallback": true,
				"tamperedMessage": "Text-only comparison fallback: original binary unavailable; using stored extracted texts.",
				"fileId": record.FileID, "fileName": record.Filename, "mimeType": detectMime(record.Filename),
				"originalText": storedOrigText, "tamperedText": storedTampText, "original": storedOrigText, "modified": storedTampText,
				"originalHash": strings.ToLower(strings.TrimPrefix(record.OriginalHash, "0x")), "modifiedHash": "",
				"txHash": record.TxHash, "status": status, "riskScore": score, "riskLevel": level,
				"isBinary": false, "isTextComparable": true, "isIdentical": storedOrigText == storedTampText,
				"diff": changes, "changes": changes,
				"changeSummary": map[string]interface{}{"totalChanges": len(changes), "hasChanges": len(changes) > 0, "addedLines": countType(changes, "added"), "removedLines": countType(changes, "removed"), "modifiedLines": countType(changes, "modified")},
				"walletAddress": record.WalletAddress, "uploadedAt": record.UploadedAt, "fileSize": record.FileSize,
			})
			return
		}
		c.JSON(http.StatusNotFound, gin.H{
			"error": "Original file not found: " + err.Error(),
			"hint":  "File may not have been uploaded to IPFS during initial upload.",
		})
		return
	}

	// ── Read TAMPERED ──
	tampBytes, tampErr := readTamperedBytes(record)
	tamperedAvailable := tampErr == nil && len(tampBytes) > 0

	origHash := sha256Hex(origBytes)
	origText := extractTextByType(origBytes, ext)

	fmt.Printf("[ForensicCompare] fileId=%s orig=%d bytes tamp=%d bytes available=%v origHash=%s\n",
		fileId, len(origBytes), len(tampBytes), tamperedAvailable, origHash[:16])

	// No tampered version / text-only fallback.
	if !tamperedAvailable {
		storedOrigText := strings.TrimSpace(record.ExtractedText)
		storedTampText := strings.TrimSpace(record.TamperedText)
		if storedOrigText == "" {
			storedOrigText = origText
		}
		if storedOrigText != "" && storedTampText != "" {
			changes := generateLineDiff(storedOrigText, storedTampText)
			score := riskScore([]byte(storedOrigText), []byte(storedTampText))
			level := riskLevel(score)
			status := record.Status
			if storedOrigText != storedTampText {
				status = "tampered"
			}
			c.JSON(http.StatusOK, gin.H{
				"success": true, "tamperedAvailable": true, "comparisonMode": "text-only", "textOnlyFallback": true,
				"tamperedMessage": "Text-only comparison fallback: using stored extracted texts (binary tampered file unavailable).",
				"fileId": record.FileID, "fileName": record.Filename, "mimeType": mimeType,
				"originalText": storedOrigText, "tamperedText": storedTampText, "original": storedOrigText, "modified": storedTampText,
				"originalHash": origHash, "modifiedHash": "", "txHash": record.TxHash, "status": status, "riskScore": score, "riskLevel": level,
				"isBinary": false, "isTextComparable": true, "isIdentical": storedOrigText == storedTampText,
				"diff": changes, "changes": changes,
				"changeSummary": map[string]interface{}{"totalChanges": len(changes), "hasChanges": len(changes) > 0, "addedLines": countType(changes, "added"), "removedLines": countType(changes, "removed"), "modifiedLines": countType(changes, "modified")},
				"walletAddress": record.WalletAddress, "uploadedAt": record.UploadedAt, "fileSize": record.FileSize,
			})
			return
		}
		riskScoreVal := 0
		riskLevelVal := "SECURE"
		displayStatus := record.Status
		if strings.EqualFold(record.Status, "tampered") {
			riskScoreVal = 75
			riskLevelVal = "HIGH"
			displayStatus = "tampered"
		}
		c.JSON(http.StatusOK, gin.H{
			"success": true, "tamperedAvailable": false,
			"tamperedMessage": "No modified document available for comparison. Upload a modified copy to generate a forensic diff.",
			"fileId": record.FileID, "fileName": record.Filename, "mimeType": mimeType,
			"originalText": origText, "original": origText, "modified": "", "tamperedText": "",
			"originalHash": origHash, "modifiedHash": "", "txHash": record.TxHash, "status": displayStatus,
			"riskScore": riskScoreVal, "riskLevel": riskLevelVal, "isBinary": !isTextContent(origBytes), "isTextComparable": origText != "", "isIdentical": true,
			"walletAddress": record.WalletAddress, "uploadedAt": record.UploadedAt, "fileSize": record.FileSize,
			"diff": []interface{}{}, "changes": []interface{}{},
		})
		return
	}

	// ── Full comparison: original vs tampered ──
	tampHash := sha256Hex(tampBytes)
	tampText := extractTextByType(tampBytes, ext)

	fmt.Printf("[ForensicCompare] tampHash=%s origText=%d chars tampText=%d chars\n",
		tampHash[:16], len(origText), len(tampText))

	score := riskScore(origBytes, tampBytes)
	level := riskLevel(score)
	status := record.Status
	if origHash != tampHash {
		status = "tampered"
	} else {
		status = "valid"
	}

	// Line diff
	changes := generateLineDiff(origText, tampText)

	isBin := !isTextContent(origBytes) && ext != ".docx"

	// Base64 for binary preview
	origB64 := ""
	tampB64 := ""
	if isBin {
		origB64 = "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(origBytes)
		tampB64 = "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(tampBytes)
	}

	c.JSON(http.StatusOK, gin.H{
		"success":           true,
		"tamperedAvailable": true,
		"fileId":            record.FileID,
		"fileName":          record.Filename,
		"mimeType":          mimeType,
		"originalText":      origText,
		"tamperedText":      tampText,
		"original": func() string {
			if isBin {
				return origB64
			}
			return origText
		}(),
		"modified": func() string {
			if isBin {
				return tampB64
			}
			return tampText
		}(),
		"originalHash":     origHash,
		"modifiedHash":     tampHash,
		"txHash":           record.TxHash,
		"status":           status,
		"riskScore":        score,
		"riskLevel":        level,
		"isBinary":         isBin,
		"isTextComparable": origText != "",
		"isIdentical":      origHash == tampHash,
		"diff":             changes,
		"changes":          changes,
		"changeSummary": map[string]interface{}{
			"totalChanges": len(changes),
			"hasChanges":   len(changes) > 0,
		},
		"walletAddress": record.WalletAddress,
		"uploadedAt":    record.UploadedAt,
		"fileSize":      record.FileSize,
	})
}

// ═════════════════════════════════════════════════════════════════════════════════
// ForensicRestore — POST /api/restore/:fileId
// Now fetches original from IPFS (production-ready)
// ═════════════════════════════════════════════════════════════════════════════════
// ReattachOriginal allows the owner to reattach the exact original file bytes
// when storage is genuinely unavailable. The uploaded bytes MUST match the
// registered original SHA-256 hash. Never reconstruct from extracted text.
func classifyOriginalAvailabilityError(err error) (confirmedUnavailable bool, transient bool) {
	if err == nil {
		return false, false
	}
	msg := strings.ToLower(err.Error())
	// Transient / ambiguous FIRST: timeouts, auth, gateway/rate-limit, network failures.
	if strings.Contains(msg, "timeout") ||
		strings.Contains(msg, "deadline exceeded") ||
		strings.Contains(msg, "context canceled") ||
		strings.Contains(msg, "status 401") ||
		strings.Contains(msg, "status 403") ||
		strings.Contains(msg, "status 429") ||
		strings.Contains(msg, "status 5") ||
		strings.Contains(msg, "connection refused") ||
		strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "no such host") ||
		strings.Contains(msg, "network is unreachable") ||
		strings.Contains(msg, "i/o timeout") ||
		strings.Contains(msg, "tls handshake") ||
		strings.Contains(msg, "temporar") ||
		strings.Contains(msg, "too many requests") ||
		strings.Contains(msg, "service unavailable") ||
		strings.Contains(msg, "bad gateway") {
		return false, true
	}
	// Confirmed unavailable / corrupted: no source, missing object, decrypt/integrity failure.
	if strings.Contains(msg, "no ipfs cid") ||
		strings.Contains(msg, "not found in ipfs or any local backup") ||
		strings.Contains(msg, "no ipfs/local backup") ||
		strings.Contains(msg, "status 404") ||
		(strings.Contains(msg, "404") && strings.Contains(msg, "not found")) ||
		strings.Contains(msg, "decryption failed") ||
		strings.Contains(msg, "authentication tag mismatch") ||
		strings.Contains(msg, "cipher:") ||
		strings.Contains(msg, "integrity verification failed") ||
		strings.Contains(msg, "hash does not match") {
		return true, false
	}
	// Unknown errors are treated as transient/unsafe to avoid overwriting a potentially valid original.
	return false, true
}

func ReattachOriginal(c *gin.Context) {
	fileId := c.Param("fileId")
	file, header, err := c.Request.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "File is required", "code": "FILE_REQUIRED"})
		return
	}
	defer file.Close()

	fileBytes, err := io.ReadAll(file)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to read uploaded file", "code": "READ_FAILED"})
		return
	}
	if len(fileBytes) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Uploaded file is empty", "code": "EMPTY_FILE"})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	tx, err := database.BeginTx(ctx)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to start transaction", "code": "DB_ERROR"})
		return
	}
	defer tx.Rollback(ctx)

	var rec models.FileRecord
	err = tx.QueryRow(ctx,
		`SELECT id, file_id, COALESCE(original_hash,''), filename, wallet_address, COALESCE(tx_hash,''), block_number, status,
		        COALESCE(ipfs_cid,''), COALESCE(backup_path,''), COALESCE(vault_path,''), COALESCE(encrypted_url,'')
		 FROM documents WHERE file_id = $1 FOR UPDATE`,
		fileId).Scan(&rec.ID, &rec.FileID, &rec.OriginalHash, &rec.Filename, &rec.WalletAddress, &rec.TxHash, &rec.BlockNumber, &rec.Status, &rec.IpfsCID, &rec.BackupPath, &rec.VaultPath, &rec.EncryptedURL)
	if err != nil {
		if err == pgx.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "File record not found", "code": "FILE_NOT_FOUND"})
		} else {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Database query failed", "code": "DB_ERROR"})
		}
		return
	}

	uploadedHash := strings.ToLower(sha256Hex(fileBytes))
	trustedHash := strings.ToLower(strings.TrimPrefix(rec.OriginalHash, "0x"))
	if uploadedHash != trustedHash {
		_ = tx.Rollback(ctx)
		LogAudit(rec.WalletAddress, rec.FileID, rec.Filename, "FILE_REATTACH_REJECTED", rec.TxHash, rec.BlockNumber, fmt.Sprintf("Hash mismatch uploaded=%s expected=%s", uploadedHash[:16], trustedHash))
		c.JSON(http.StatusConflict, gin.H{"error": "Uploaded file hash does not match registered original hash", "code": "HASH_MISMATCH", "expectedSha256": trustedHash, "uploadedSha256": uploadedHash})
		return
	}

	// Safety check: do not replace a valid, retrievable, hash-matching original.
	existingBytes, existingErr := readOriginalBytes(rec)
	if existingErr == nil {
		existingHash := strings.ToLower(sha256Hex(existingBytes))
		if existingHash == trustedHash {
			_ = tx.Rollback(ctx)
			c.JSON(http.StatusConflict, gin.H{"error": "Original is already available and verified; reattachment is not necessary", "code": "ORIGINAL_ALREADY_AVAILABLE", "fileId": rec.FileID})
			return
		}
		// Existing bytes decrypt/read but hash mismatches trusted hash: treat as corrupted/unavailable for reattach purposes.
	} else {
		confirmedUnavailable, transient := classifyOriginalAvailabilityError(existingErr)
		if transient || !confirmedUnavailable {
			_ = tx.Rollback(ctx)
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Original availability could not be confirmed due to a temporary/storage access error; reattachment was not applied", "code": "ORIGINAL_AVAILABILITY_CHECK_FAILED", "detail": existingErr.Error()})
			return
		}
		// confirmed unavailable/corrupted/decrypt-failed -> allow reattach
	}

	encrypted, err := utils.EncryptAES(fileBytes)
	if err != nil {
		_ = tx.Rollback(ctx)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to encrypt file", "code": "ENCRYPT_FAILED"})
		return
	}

	update := map[string]interface{}{}
	if utils.IsLocal() {
		os.MkdirAll("./uploads", 0755)
		os.MkdirAll("./backup", 0755)
		os.MkdirAll("./vault", 0755)
		safeName := header.Filename
		if safeName == "" { safeName = rec.Filename }
		safeName = strings.ReplaceAll(safeName, " ", "_")
		unique := fmt.Sprintf("%d_%s", time.Now().Unix(), safeName)
		vaultPath := filepath.Join("vault", unique)
		backupPath := filepath.Join("backup", rec.FileID+"_original"+filepath.Ext(rec.Filename))
		if err := os.WriteFile(vaultPath, encrypted, 0644); err != nil {
			_ = tx.Rollback(ctx)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to store vault file", "code": "STORAGE_FAILED"})
			return
		}
		if err := os.WriteFile(backupPath, encrypted, 0644); err != nil {
			_ = tx.Rollback(ctx)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to store backup file", "code": "STORAGE_FAILED"})
			return
		}
		update["vault_path"] = vaultPath
		update["backup_path"] = backupPath
		update["encrypted_url"] = "local-vault://" + unique
	} else {
		_, cid, uploadErr := utils.UploadToPinata(encrypted, rec.Filename)
		if uploadErr != nil || cid == "" {
			_ = tx.Rollback(ctx)
			c.JSON(http.StatusBadGateway, gin.H{"error": "Failed to store original on IPFS: " + fmt.Sprint(uploadErr), "code": "IPFS_UPLOAD_FAILED"})
			return
		}
		update["ipfs_cid"] = cid
		gateway := os.Getenv("PINATA_GATEWAY")
		if gateway == "" { gateway = "https://gateway.pinata.cloud" }
		update["encrypted_url"] = gateway + "/ipfs/" + cid
	}

	setClauses := []string{}
	args := []interface{}{}
	i := 1
	for k, v := range update {
		setClauses = append(setClauses, fmt.Sprintf("%s = $%d", k, i))
		args = append(args, v)
		i++
	}
	setClauses = append(setClauses, fmt.Sprintf("updated_at = $%d", i))
	args = append(args, time.Now())
	i++
	args = append(args, rec.FileID)
	args = append(args, trustedHash)
	query := fmt.Sprintf("UPDATE documents SET %s WHERE file_id = $%d AND LOWER(COALESCE(original_hash,'')) = LOWER($%d)", strings.Join(setClauses, ", "), i, i+1)
	tag, err := tx.Exec(ctx, query, args...)
	if err != nil {
		_ = tx.Rollback(ctx)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update file record", "code": "DB_UPDATE_FAILED"})
		return
	}
	if tag.RowsAffected() == 0 {
		_ = tx.Rollback(ctx)
		c.JSON(http.StatusConflict, gin.H{"error": "Original record changed during reattachment; please retry", "code": "REATTACH_CONFLICT"})
		return
	}
	if err := tx.Commit(ctx); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to commit reattachment", "code": "DB_COMMIT_FAILED"})
		return
	}

	LogAudit(rec.WalletAddress, rec.FileID, rec.Filename, "FILE_ORIGINAL_REATTACHED", rec.TxHash, rec.BlockNumber, fmt.Sprintf("Owner reattached exact original (sha256=%s)", uploadedHash[:16]))
	c.JSON(http.StatusOK, gin.H{"success": true, "fileId": rec.FileID, "sha256": uploadedHash, "updated": update})
}

func ForensicRestore(c *gin.Context) {
	fileId := c.Param("fileId")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var record models.FileRecord
	err := database.QueryRow(ctx,
		`SELECT id, file_id, COALESCE(original_hash, ''), filename, wallet_address,
			COALESCE(tx_hash, ''), block_number, status,
			COALESCE(ipfs_cid, ''), COALESCE(backup_path, ''), COALESCE(vault_path, ''),
			COALESCE(encrypted_url, ''), COALESCE(mime_type, '')
		 FROM documents WHERE file_id = $1`,
		fileId).Scan(&record.ID, &record.FileID, &record.OriginalHash, &record.Filename,
		&record.WalletAddress, &record.TxHash, &record.BlockNumber, &record.Status,
		&record.IpfsCID, &record.BackupPath, &record.VaultPath,
		&record.EncryptedURL, &record.MimeType)
	if err != nil {
		if err == pgx.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "File record not found", "code": "FILE_NOT_FOUND"})
		} else {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Database query failed", "code": "DB_ERROR"})
		}
		return
	}

	origBytes, err := readOriginalBytes(record)
	if err != nil {
		code := "ORIGINAL_BYTES_UNAVAILABLE"
		status := http.StatusNotFound
		errMsg := err.Error()
		lower := strings.ToLower(errMsg)
		switch {
		case strings.Contains(lower, "decrypt"):
			code = "ORIGINAL_DECRYPT_FAILED"
			status = http.StatusUnprocessableEntity
		case strings.Contains(lower, "integrity") || strings.Contains(lower, "checksum"):
			code = "ORIGINAL_INTEGRITY_FAILED"
			status = http.StatusConflict
		case strings.Contains(lower, "no ipfs cid") || strings.Contains(lower, "not found in ipfs or any local backup"):
			code = "ORIGINAL_BYTES_UNAVAILABLE"
			status = http.StatusNotFound
		case strings.Contains(lower, "gateway") || strings.Contains(lower, "fetch") || strings.Contains(lower, "status 4") || strings.Contains(lower, "status 5"):
			code = "ORIGINAL_FETCH_FAILED"
			status = http.StatusBadGateway
		}
		hint := "Original bytes could not be retrieved. If the source is genuinely unavailable, owner may reattach the exact original file (SHA-256 must match)."
		c.JSON(status, gin.H{
			"error":  "Original file not available: " + errMsg,
			"code":   code,
			"hint":   hint,
			"fileId": record.FileID,
			"hasIpfsCid": record.IpfsCID != "" && !strings.HasPrefix(record.IpfsCID, "local-only"),
		})
		return
	}

	// ── Verify SHA-256 integrity against trusted original hash ──
	recoveredHash := strings.ToLower(sha256Hex(origBytes))
	trustedHash := strings.ToLower(strings.TrimPrefix(record.OriginalHash, "0x"))
	if recoveredHash != trustedHash {
		shortRecovered := recoveredHash
		if len(shortRecovered) > 16 { shortRecovered = shortRecovered[:16] }
		shortTrusted := trustedHash
		if len(shortTrusted) > 16 { shortTrusted = shortTrusted[:16] }
		LogAudit(record.WalletAddress, fileId, record.Filename, "FILE_RESTORE_INTEGRITY_FAILED",
			record.TxHash, record.BlockNumber,
			fmt.Sprintf("Recovered SHA-256 %s does not match trusted hash %s", shortRecovered, shortTrusted))
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Original file integrity verification failed — recovered hash does not match trusted original hash",
		})
		return
	}

	// Update DB status to valid
	now := time.Now()
	err = database.Exec(ctx,
		`UPDATE documents SET status = $1, updated_at = $2 WHERE file_id = $3`,
		"valid", now, fileId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update document status"})
		return
	}

	// Audit log for recovery
	LogAudit(record.WalletAddress, fileId, record.Filename, "FILE_RESTORED",
		record.TxHash, record.BlockNumber,
		fmt.Sprintf("Original file recovered and verified (SHA-256: %s)", recoveredHash[:16]))

	mimeType := record.MimeType
	if mimeType == "" {
		mimeType = detectMime(record.Filename)
	}

	c.Header("Content-Disposition",
		fmt.Sprintf(`attachment; filename="RESTORED_%s"`, record.Filename))
	c.Header("Content-Type", mimeType)
	c.Header("X-Checksum-SHA256", recoveredHash)
	c.Header("Access-Control-Expose-Headers", "Content-Disposition, X-Checksum-SHA256")
	c.Data(http.StatusOK, mimeType, origBytes)
}

// ═════════════════════════════════════════════════════════════════════════════════
// ForensicCompareWithUpload — POST /api/file/forensic-compare/:fileId
// Stores tampered file text in PostgreSQL for production access
// ═════════════════════════════════════════════════════════════════════════════════
func ForensicCompareWithUpload(c *gin.Context) {
	fileId := c.Param("fileId")

	// 1. Receive uploaded file
	file, header, err := c.Request.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Comparison file missing"})
		return
	}
	defer file.Close()

	tampBytes, err := io.ReadAll(file)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to read uploaded file"})
		return
	}

	// 2. Fetch original record
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var record models.FileRecord
	err = database.QueryRow(ctx,
		`SELECT id, file_id, filename, COALESCE(mime_type, ''), COALESCE(ipfs_cid, ''), COALESCE(backup_path, ''), COALESCE(vault_path, ''),
			wallet_address, uploaded_at, file_size
		 FROM documents WHERE file_id = $1`,
		fileId).Scan(&record.ID, &record.FileID, &record.Filename, &record.MimeType,
		&record.IpfsCID, &record.BackupPath, &record.VaultPath, &record.WalletAddress,
		&record.UploadedAt, &record.FileSize)
	if err != nil {
		if err == pgx.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "File record not found"})
		} else {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Database query failed"})
		}
		return
	}

	mimeType := record.MimeType
	if mimeType == "" {
		mimeType = detectMime(record.Filename)
	}
	ext := strings.ToLower(filepath.Ext(record.Filename))

	// 3. Read original bytes from IPFS (primary) or local backup (fallback)
	origBytes, err := readOriginalBytes(record)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{
			"error": "Original file not found: " + err.Error(),
		})
		return
	}

	// 4. Comparison
	origHash := sha256Hex(origBytes)
	tampHash := sha256Hex(tampBytes)

	origText := extractTextByType(origBytes, ext)
	tampText := extractTextByType(tampBytes, ext)

	score := riskScore(origBytes, tampBytes)
	level := riskLevel(score)
	status := record.Status
	if origHash != tampHash {
		status = "tampered"
	} else {
		status = "valid"
	}

	changes := generateLineDiff(origText, tampText)
	isBin := !isTextContent(origBytes) && ext != ".docx"

	origB64 := ""
	tampB64 := ""
	if isBin {
		origB64 = "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(origBytes)
		tampB64 = "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(tampBytes)
	}

	// 5. Save tampered file locally (dev) AND store tampered text in PostgreSQL (production-safe)
	updateFields := map[string]interface{}{
		"status":        status,
		"tampered_text": tampText,
	}

	if utils.IsLocal() {
		os.MkdirAll("tampered", 0755)
		cleanName := strings.ReplaceAll(record.Filename, " ", "_")
		tamperedPath := filepath.Join("tampered", record.FileID+"_"+cleanName)
		os.WriteFile(tamperedPath, tampBytes, 0644)
		updateFields["tampered_path"] = tamperedPath
	}

	// Upload tampered file to IPFS for production access
	if !utils.IsLocal() || record.IpfsCID != "" {
		encTamp, encErr := utils.EncryptAES(tampBytes)
		if encErr == nil {
			_, tampCID, uploadErr := utils.UploadToPinata(encTamp, "tampered_"+record.Filename)
			if uploadErr == nil {
				updateFields["tampered_cid"] = tampCID
				fmt.Printf("[ForensicCompare] ✅ Tampered file uploaded to IPFS: %s\n", tampCID)
			} else {
				fmt.Printf("[ForensicCompare] ⚠️ Tampered IPFS upload failed: %v\n", uploadErr)
			}
		}
	}

	// Build dynamic UPDATE query
	setClauses := []string{}
	args := []interface{}{}
	argIdx := 1
	for k, v := range updateFields {
		setClauses = append(setClauses, fmt.Sprintf("%s = $%d", k, argIdx))
		args = append(args, v)
		argIdx++
	}
	setClauses = append(setClauses, fmt.Sprintf("updated_at = $%d", argIdx))
	args = append(args, time.Now())
	argIdx++
	args = append(args, record.FileID)

	query := fmt.Sprintf("UPDATE documents SET %s WHERE file_id = $%d",
		strings.Join(setClauses, ", "), argIdx)

	err = database.Exec(ctx, query, args...)
	if err != nil {
		log.Printf("❌ Failed to update forensic compare data: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to save comparison"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success":           true,
		"tamperedAvailable": true,
		"fileId":            record.FileID,
		"fileName":          record.Filename,
		"mimeType":          mimeType,
		"originalText":      origText,
		"tamperedText":      tampText,
		"original": func() string {
			if isBin {
				return origB64
			}
			return origText
		}(),
		"modified": func() string {
			if isBin {
				return tampB64
			}
			return tampText
		}(),
		"originalHash":     origHash,
		"modifiedHash":     tampHash,
		"txHash":           record.TxHash,
		"status":           status,
		"riskScore":        score,
		"riskLevel":        level,
		"isBinary":         isBin,
		"isTextComparable": origText != "",
		"isIdentical":      origHash == tampHash,
		"diff":             changes,
		"changes":          changes,
		"changeSummary": map[string]interface{}{
			"totalChanges": len(changes),
			"hasChanges":   len(changes) > 0,
		},
		"walletAddress": record.WalletAddress,
		"uploadedAt":    record.UploadedAt,
		"fileSize":      header.Size,
	})
}

// ── extractTextByType extracts readable text based on extension ──
func extractTextByType(data []byte, ext string) string {
	switch ext {
	case ".docx":
		text, err := utils.ExtractDocxTextFromBytes(data)
		if err != nil {
			return ""
		}
		return text
	case ".txt", ".json", ".csv", ".md", ".go", ".py",
		".js", ".jsx", ".ts", ".tsx", ".html", ".css",
		".yaml", ".yml", ".env", ".sh", ".sql":
		if isTextContent(data) {
			return string(data)
		}
		return ""
	default:
		if isTextContent(data) {
			return string(data)
		}
		return ""
	}
}
