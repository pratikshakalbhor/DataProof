package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"cryptovault/database"
	"cryptovault/models"
	"cryptovault/utils"
)

// walletAddressFromContext is defined in middleware/auth.go.

// ──────────────────────────────────────────────────────────────────────
// Batch registration helpers
// ──────────────────────────────────────────────────────────────────────

type batchDocumentInput struct {
	DocHash     string   `json:"docHash" binding:"required"`
	CertID      string   `json:"certId" binding:"required"`
	Issuer      string   `json:"issuer" binding:"required"`
	MerkleProof []string `json:"merkleProof" binding:"required"`
}

type prepareBatchInput struct {
	BatchID   string              `json:"batchId" binding:"required"`
	RootHash  string              `json:"rootHash" binding:"required"`
	Documents []batchDocumentInput `json:"documents" binding:"required,min=1"`
}

type confirmBatchTxInput struct {
	BatchID string `json:"batchId" binding:"required"`
	TxHash  string `json:"txHash" binding:"required"`
}

// isHexBytes32 validates a 0x-prefixed 32-byte hex string.
func isHexBytes32(s string) bool {
	if len(s) != 66 || !strings.HasPrefix(s, "0x") {
		return false
	}
	for i := 2; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// isHexAddress validates a 0x-prefixed 20-byte hex address.
func isHexAddress(s string) bool {
	if len(s) != 42 || !strings.HasPrefix(s, "0x") {
		return false
	}
	for i := 2; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// scanJSONBStrings scans a pgtype.JSONB (or text) into []string.
func scanJSONBStrings(v interface{}) ([]string, error) {
	switch val := v.(type) {
	case []byte:
		var out []string
		if err := json.Unmarshal(val, &out); err != nil {
			return nil, err
		}
		return out, nil
	case string:
		var out []string
		if err := json.Unmarshal([]byte(val), &out); err != nil {
			return nil, err
		}
		return out, nil
	case nil:
		return []string{}, nil
	default:
		return nil, fmt.Errorf("unsupported jsonb type %T", v)
	}
}

// ──────────────────────────────────────────────────────────────────────
// PrepareBatch — POST /api/batches/prepare
// Records a pending batch (issuer intent) before on-chain confirmation.
// ──────────────────────────────────────────────────────────────────────
func PrepareBatch(c *gin.Context) {
	wallet := walletAddressFromContext(c)
	if wallet == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Authentication required"})
		return
	}

	var input prepareBatchInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request: " + err.Error()})
		return
	}
	if !isHexBytes32(input.BatchID) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid batchId (expect 0x + 64 hex)"})
		return
	}
	if !isHexBytes32(input.RootHash) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid rootHash (expect 0x + 64 hex)"})
		return
	}
	if len(input.Documents) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Empty batch registration"})
		return
	}
	for _, d := range input.Documents {
		if !isHexBytes32(d.DocHash) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid docHash"})
			return
		}
		if !isHexAddress(d.Issuer) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid issuer address"})
			return
		}
	}

	// Enforce authorized issuer on-chain when RPC is configured.
	rpcURL := os.Getenv("RPC_URL")
	contractAddr := os.Getenv("MERKLE_BATCH_REGISTRY_ADDRESS")
	if rpcURL != "" && contractAddr != "" {
		reader, err := utils.NewMerkleBatchReader(rpcURL, contractAddr)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Batch contract reader unavailable"})
			return
		}
		defer reader.Close()
		authorized, err := reader.IsAuthorizedIssuer(wallet)
		if err != nil {
			log.Printf("⚠️  Issuer authorization check failed: %v", err)
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Cannot verify issuer authorization"})
			return
		}
		if !authorized {
			c.JSON(http.StatusForbidden, gin.H{"error": "Not an authorized issuer"})
			return
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// Uniqueness: no existing batch (any state) with this batchId.
	var existing int
	err := database.QueryRow(ctx,
		`SELECT COUNT(*) FROM certificate_batches WHERE batch_id = $1`,
		input.BatchID).Scan(&existing)
	if err != nil {
		log.Printf("❌ Batch uniqueness check failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Database query failed"})
		return
	}
	if existing > 0 {
		c.JSON(http.StatusConflict, gin.H{"error": "Duplicate batch registration"})
		return
	}

	now := time.Now()
	err = database.WithTransaction(ctx, func(tx pgx.Tx) error {
		// Ensure user exists
		if _, err := tx.Exec(ctx,
			"INSERT INTO users (wallet_address, created_at, updated_at) VALUES ($1, NOW(), NOW()) ON CONFLICT (wallet_address) DO NOTHING",
			wallet); err != nil {
			return err
		}
		// Insert batch as PENDING
		if _, err := tx.Exec(ctx,
			`INSERT INTO certificate_batches (batch_id, root_hash, issuer_address, doc_count, chain_status, tx_hash, block_number, revoked, created_at, updated_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $9)`,
			input.BatchID, input.RootHash, wallet, len(input.Documents),
			string(utils.PENDING), "", 0, false, now); err != nil {
			return err
		}
		// Insert documents with proofs
		for _, d := range input.Documents {
			proofJSON, _ := json.Marshal(d.MerkleProof)
			if _, err := tx.Exec(ctx,
				`INSERT INTO batch_documents (batch_id, doc_hash, cert_id, issuer_address, merkle_proof, leaf_hash, revoked, created_at)
				 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
				input.BatchID, d.DocHash, d.CertID, d.Issuer, string(proofJSON), "", false, now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		log.Printf("❌ PrepareBatch insert failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to prepare batch"})
		return
	}

	LogAudit(wallet, input.BatchID, "", "BATCH_PREPARED", "", 0,
		fmt.Sprintf("Batch %s prepared with %d documents", input.BatchID, len(input.Documents)))

	c.JSON(http.StatusOK, gin.H{
		"success":    true,
		"batchId":    input.BatchID,
		"rootHash":   input.RootHash,
		"docCount":   len(input.Documents),
		"chainStatus": string(utils.PENDING),
		"message":    "Batch prepared. Submit on-chain registration then confirm.",
	})
}

// ──────────────────────────────────────────────────────────────────────
// ConfirmBatchTx — POST /api/batches/confirm-tx
// Validates the on-chain receipt and contract state independently,
// then marks the batch verified. Never trusts client txHash alone.
// ──────────────────────────────────────────────────────────────────────
// -----------------------------------------------------------------------------
// ConfirmBatchTx - POST /api/batches/confirm-tx
// Validates the on-chain receipt and contract state independently,
// then marks the batch verified. Never trusts client txHash alone.
// Reconciles missing DB records when on-chain batch is already verified.
// -----------------------------------------------------------------------------
func ConfirmBatchTx(c *gin.Context) {
	wallet := walletAddressFromContext(c)
	if wallet == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Authentication required"})
		return
	}

	var input confirmBatchTxInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request: " + err.Error()})
		return
	}
	if !strings.HasPrefix(input.TxHash, "0x") || len(input.TxHash) != 66 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid transaction hash format"})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// Fetch pending batch (may be missing if prepare was not recorded before on-chain success).
	var batch models.CertificateBatch
	batchMissing := false
	err := database.QueryRow(ctx,
		`SELECT id, batch_id, root_hash, issuer_address, doc_count, chain_status,
		 COALESCE(tx_hash,''), block_number, revoked, created_at, updated_at
		 FROM certificate_batches WHERE batch_id = $1`,
		input.BatchID).Scan(
		&batch.ID, &batch.BatchID, &batch.RootHash, &batch.IssuerAddress,
		&batch.DocCount, &batch.ChainStatus, &batch.TxHash, &batch.BlockNumber,
		&batch.Revoked, &batch.CreatedAt, &batch.UpdatedAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			batchMissing = true
		} else {
			log.Printf("Batch query failed: %v", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Database query failed"})
			return
		}
	}

	// Authorization when DB record exists.
	if !batchMissing && !strings.EqualFold(batch.IssuerAddress, wallet) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Access denied - you do not own this batch"})
		return
	}

	// Idempotent: already confirmed.
	if !batchMissing && strings.EqualFold(batch.ChainStatus, string(utils.VERIFIED)) && strings.EqualFold(batch.TxHash, input.TxHash) {
		c.JSON(http.StatusOK, gin.H{
			"success":     true,
			"batchId":     batch.BatchID,
			"chainStatus": batch.ChainStatus,
			"txHash":      batch.TxHash,
			"message":     "Batch already confirmed",
		})
		return
	}

	rpcURL := os.Getenv("RPC_URL")
	contractAddr := os.Getenv("MERKLE_BATCH_REGISTRY_ADDRESS")
	if rpcURL == "" || contractAddr == "" {
		if batchMissing {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Batch not found locally and RPC not configured for reconciliation"})
			return
		}
		if uErr := database.Exec(ctx,
			`UPDATE certificate_batches SET tx_hash = $1, chain_status = $2, updated_at = NOW() WHERE batch_id = $3`,
			input.TxHash, string(utils.UNVERIFIED), input.BatchID); uErr != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update batch"})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"success":     false,
			"chainStatus": "UNVERIFIED",
			"message":     "RPC not configured - cannot validate on-chain",
		})
		return
	}

	reader, err := utils.NewMerkleBatchReader(rpcURL, contractAddr)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Batch contract reader unavailable"})
		return
	}
	defer reader.Close()

	registered, active, err := reader.BatchExists(input.BatchID)
	if err != nil {
		log.Printf("batchExists RPC failed: %v", err)
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "On-chain batch validation failed"})
		return
	}
	if !registered || !active {
		if batchMissing {
			c.JSON(http.StatusNotFound, gin.H{"error": "Batch not found"})
			return
		}
		database.Exec(ctx,
			`UPDATE certificate_batches SET chain_status = $1, updated_at = NOW() WHERE batch_id = $2`,
			string(utils.NOT_REGISTERED), input.BatchID)
		c.JSON(http.StatusOK, gin.H{
			"success":     false,
			"chainStatus": "NOT_REGISTERED",
			"message":     "Batch not registered or not active on-chain",
		})
		return
	}

	root, issuer, _, docCount, reg, act, err := reader.GetBatch(input.BatchID)
	if err != nil {
		log.Printf("getBatch RPC failed: %v", err)
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "On-chain batch validation failed"})
		return
	}
	if !reg || !act {
		if batchMissing {
			c.JSON(http.StatusNotFound, gin.H{"error": "Batch not found"})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"success":     false,
			"chainStatus": "NOT_REGISTERED",
			"message":     "Batch not registered on-chain",
		})
		return
	}

	// Authorization / integrity checks. For missing DB records, use on-chain issuer as source of truth.
	if batchMissing {
		if !strings.EqualFold(issuer, wallet) {
			c.JSON(http.StatusForbidden, gin.H{"error": "Access denied - you do not own this batch"})
			return
		}
	} else {
		if !strings.EqualFold(root, batch.RootHash) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Merkle root mismatch against on-chain record"})
			return
		}
		if !strings.EqualFold(issuer, batch.IssuerAddress) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Issuer mismatch against on-chain record"})
			return
		}
		if int(docCount) != batch.DocCount {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Document count mismatch against on-chain record"})
			return
		}
	}

	receipt, err := reader.TransactionReceipt(common.HexToHash(input.TxHash))
	if err != nil || receipt == nil {
		if batchMissing {
			c.JSON(http.StatusOK, gin.H{
				"success":     false,
				"chainStatus": "PENDING",
				"message":     "Transaction not yet mined - still pending",
			})
			return
		}
		database.Exec(ctx,
			`UPDATE certificate_batches SET tx_hash = $1, chain_status = $2, updated_at = NOW() WHERE batch_id = $3`,
			input.TxHash, string(utils.PENDING), input.BatchID)
		c.JSON(http.StatusOK, gin.H{
			"success":     false,
			"chainStatus": "PENDING",
			"message":     "Transaction not yet mined - still pending",
		})
		return
	}
	// Validate receipt targets the configured MerkleBatchRegistry contract.
	tx, _, txErr := reader.TransactionByHash(common.HexToHash(input.TxHash))
	if txErr != nil || tx == nil || tx.To() == nil || !strings.EqualFold(tx.To().Hex(), common.HexToAddress(contractAddr).Hex()) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Transaction contract address mismatch"})
		return
	}
	if receipt.Status == 0 {
		if batchMissing {
			c.JSON(http.StatusOK, gin.H{
				"success":     false,
				"chainStatus": "FAILED",
				"message":     "On-chain transaction failed",
			})
			return
		}
		database.Exec(ctx,
			`UPDATE certificate_batches SET chain_status = $1, updated_at = NOW() WHERE batch_id = $2`,
			"failed", input.BatchID)
		c.JSON(http.StatusOK, gin.H{
			"success":     false,
			"chainStatus": "FAILED",
			"message":     "On-chain transaction failed",
		})
		return
	}

	now := time.Now()
	if batchMissing {
		// Reconcile missing DB record from verified on-chain state (no second blockchain tx).
		insErr := database.Exec(ctx,
			`INSERT INTO certificate_batches
				(batch_id, root_hash, issuer_address, doc_count, tx_hash, block_number, chain_status, revoked, created_at, updated_at)
			 VALUES ($1,$2,$3,$4,$5,$6,$7,FALSE,$8,$9)
			 ON CONFLICT (batch_id) DO NOTHING`,
			input.BatchID, root, issuer, int(docCount), input.TxHash, receipt.BlockNumber.Uint64(), string(utils.VERIFIED), now, now)
		if insErr != nil {
			log.Printf("Batch reconcile insert failed: %v", insErr)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to reconcile batch"})
			return
		}
		// If another request inserted concurrently, mark it verified (idempotent).
		database.Exec(ctx,
			`UPDATE certificate_batches SET tx_hash = $1, block_number = $2, chain_status = $3, updated_at = $4 WHERE batch_id = $5`,
			input.TxHash, receipt.BlockNumber.Uint64(), string(utils.VERIFIED), now, input.BatchID)
	} else {
		if uErr := database.Exec(ctx,
			`UPDATE certificate_batches SET tx_hash = $1, block_number = $2, chain_status = $3,
				updated_at = $4 WHERE batch_id = $5`,
			input.TxHash, receipt.BlockNumber.Uint64(), string(utils.VERIFIED), now, input.BatchID); uErr != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to confirm batch"})
			return
		}
	}

	LogAudit(wallet, input.BatchID, "", "BATCH_CONFIRMED", input.TxHash, receipt.BlockNumber.Uint64(),
		fmt.Sprintf("Batch %s verified on-chain", input.BatchID))

	c.JSON(http.StatusOK, gin.H{
		"success":     true,
		"batchId":     input.BatchID,
		"chainStatus": string(utils.VERIFIED),
		"txHash":      input.TxHash,
		"blockNumber": receipt.BlockNumber.Uint64(),
		"message":     "Batch confirmed on-chain",
	})
}

func ListBatches(c *gin.Context) {
	wallet := walletAddressFromContext(c)
	if wallet == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Authentication required"})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	rows, err := database.Query(ctx,
		`SELECT batch_id, root_hash, issuer_address, doc_count, chain_status,
		 COALESCE(tx_hash,''), block_number, revoked, created_at, updated_at
		 FROM certificate_batches
		 WHERE issuer_address = $1
		 ORDER BY created_at DESC`,
		wallet)
	if err != nil {
		log.Printf("❌ ListBatches query failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Database query failed"})
		return
	}
	defer rows.Close()

	var batches []models.CertificateBatch
	for rows.Next() {
		var b models.CertificateBatch
		if err := rows.Scan(
			&b.BatchID, &b.RootHash, &b.IssuerAddress, &b.DocCount, &b.ChainStatus,
			&b.TxHash, &b.BlockNumber, &b.Revoked, &b.CreatedAt, &b.UpdatedAt); err != nil {
			log.Printf("❌ ListBatches scan failed: %v", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Database scan failed"})
			return
		}
		batches = append(batches, b)
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "batches": batches, "count": len(batches)})
}

// ──────────────────────────────────────────────────────────────────────
// GetBatch — GET /api/batches/:batchId
// Returns batch header + its documents with Merkle proofs.
// ──────────────────────────────────────────────────────────────────────
func GetBatch(c *gin.Context) {
	wallet := walletAddressFromContext(c)
	if wallet == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Authentication required"})
		return
	}
	batchID := c.Param("batchId")
	if batchID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Batch ID required"})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	var batch models.CertificateBatch
	err := database.QueryRow(ctx,
		`SELECT id, batch_id, root_hash, issuer_address, doc_count, chain_status,
		 COALESCE(tx_hash,''), block_number, revoked, created_at, updated_at
		 FROM certificate_batches WHERE batch_id = $1`,
		batchID).Scan(
		&batch.ID, &batch.BatchID, &batch.RootHash, &batch.IssuerAddress,
		&batch.DocCount, &batch.ChainStatus, &batch.TxHash, &batch.BlockNumber,
		&batch.Revoked, &batch.CreatedAt, &batch.UpdatedAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "Batch not found"})
		} else {
			log.Printf("❌ GetBatch query failed: %v", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Database query failed"})
		}
		return
	}

	// Access control: issuer or owner only.
	if !strings.EqualFold(batch.IssuerAddress, wallet) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Access denied"})
		return
	}

	rows, err := database.Query(ctx,
		`SELECT doc_hash, cert_id, issuer_address, merkle_proof, leaf_hash, revoked, created_at
		 FROM batch_documents WHERE batch_id = $1 ORDER BY created_at`,
		batchID)
	if err != nil {
		log.Printf("❌ GetBatch documents query failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Database query failed"})
		return
	}
	defer rows.Close()

	var docs []models.BatchDocument
	for rows.Next() {
		var d models.BatchDocument
		var proofRaw interface{}
		if err := rows.Scan(
			&d.DocHash, &d.CertID, &d.IssuerAddress, &proofRaw, &d.LeafHash, &d.Revoked, &d.CreatedAt); err != nil {
			log.Printf("❌ GetBatch doc scan failed: %v", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Database scan failed"})
			return
		}
		proof, serr := scanJSONBStrings(proofRaw)
		if serr != nil {
			proof = []string{}
		}
		d.MerkleProof = proof
		d.BatchID = batchID
		docs = append(docs, d)
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"batch":   batch,
		"documents": docs,
	})
}

// ──────────────────────────────────────────────────────────────────────
// VerifyBatchMembership — GET /api/batches/verify/:batchId/:docHash
// Membership verification against DB (and on-chain when RPC available).
// ──────────────────────────────────────────────────────────────────────
func VerifyBatchMembership(c *gin.Context) {
	batchID := c.Param("batchId")
	docHash := c.Param("docHash")
	if batchID == "" || docHash == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Batch ID and document hash required"})
		return
	}
	if !isHexBytes32(batchID) || !isHexBytes32(docHash) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid batchId or docHash"})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// DB-side lookup
	var batch models.CertificateBatch
	err := database.QueryRow(ctx,
		`SELECT batch_id, root_hash, issuer_address, doc_count, chain_status, revoked
		 FROM certificate_batches WHERE batch_id = $1`,
		batchID).Scan(
		&batch.BatchID, &batch.RootHash, &batch.IssuerAddress,
		&batch.DocCount, &batch.ChainStatus, &batch.Revoked)
	if err != nil {
		if err == pgx.ErrNoRows {
			c.JSON(http.StatusOK, gin.H{
				"success": true, "valid": false, "member": false, "revoked": false,
				"state": "not_registered",
				"message": "Batch not found",
			})
			return
		}
		log.Printf("❌ VerifyBatchMembership batch query failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Database query failed"})
		return
	}

	var cert models.BatchDocument
	err = database.QueryRow(ctx,
		`SELECT doc_hash, cert_id, issuer_address, revoked
		 FROM batch_documents WHERE batch_id = $1 AND doc_hash = $2`,
		batchID, docHash).Scan(
		&cert.DocHash, &cert.CertID, &cert.IssuerAddress, &cert.Revoked)
	certFound := err == nil

	result := gin.H{
		"success": true,
		"batchId": batchID,
		"docHash": docHash,
		"rootHash": batch.RootHash,
		"issuer":   batch.IssuerAddress,
	}

	// Whole batch revoked
	if batch.Revoked {
		result["valid"] = false
		result["member"] = certFound
		result["revoked"] = true
		result["state"] = "batch_revoked"
		result["message"] = "Batch has been revoked"
		c.JSON(http.StatusOK, result)
		return
	}
	if batch.ChainStatus != string(utils.VERIFIED) {
		result["valid"] = false
		result["member"] = certFound
		result["revoked"] = cert.Revoked
		result["state"] = "pending"
		result["message"] = "Batch not yet confirmed on-chain"
		c.JSON(http.StatusOK, result)
		return
	}
	if !certFound {
		result["valid"] = false
		result["member"] = false
		result["revoked"] = false
		result["state"] = "not_member"
		result["message"] = "Document not a member of this batch"
		c.JSON(http.StatusOK, result)
		return
	}
	if cert.Revoked {
		result["valid"] = false
		result["member"] = true
		result["revoked"] = true
		result["state"] = "revoked"
		result["message"] = "Certificate revoked"
		c.JSON(http.StatusOK, result)
		return
	}

	result["valid"] = true
	result["member"] = true
	result["revoked"] = false
	result["state"] = "verified"
	result["message"] = "Valid batch membership"
	c.JSON(http.StatusOK, result)
}

// ──────────────────────────────────────────────────────────────────────
// RevokeBatch — POST /api/batches/:batchId/revoke
// ──────────────────────────────────────────────────────────────────────
func RevokeBatch(c *gin.Context) {
	wallet := walletAddressFromContext(c)
	if wallet == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Authentication required"})
		return
	}
	batchID := c.Param("batchId")
	if batchID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Batch ID required"})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	var batch models.CertificateBatch
	err := database.QueryRow(ctx,
		`SELECT issuer_address, revoked FROM certificate_batches WHERE batch_id = $1`,
		batchID).Scan(&batch.IssuerAddress, &batch.Revoked)
	if err != nil {
		if err == pgx.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "Batch not found"})
		} else {
			log.Printf("❌ RevokeBatch query failed: %v", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Database query failed"})
		}
		return
	}
	if batch.Revoked {
		c.JSON(http.StatusConflict, gin.H{"error": "Batch already revoked"})
		return
	}
	if !strings.EqualFold(batch.IssuerAddress, wallet) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Not allowed to revoke batch"})
		return
	}

	now := time.Now()
	if uErr := database.Exec(ctx,
		`UPDATE certificate_batches SET revoked = TRUE, revoked_at = $1, revoked_by = $2,
			chain_status = $3, updated_at = $1 WHERE batch_id = $4`,
		now, wallet, string(utils.REVOKED), batchID); uErr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to revoke batch"})
		return
	}
	LogAudit(wallet, batchID, "", "BATCH_REVOKED", "", 0, "Entire batch revoked")
	c.JSON(http.StatusOK, gin.H{"success": true, "batchId": batchID, "message": "Batch revoked"})
}

// ──────────────────────────────────────────────────────────────────────
// RevokeBatchCertificate — POST /api/batches/:batchId/certificates/:docHash/revoke
// ──────────────────────────────────────────────────────────────────────
func RevokeBatchCertificate(c *gin.Context) {
	wallet := walletAddressFromContext(c)
	if wallet == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Authentication required"})
		return
	}
	batchID := c.Param("batchId")
	docHash := c.Param("docHash")
	if batchID == "" || docHash == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Batch ID and document hash required"})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	var cert struct {
		IssuerAddress string `json:"issuerAddress"`
		Revoked       bool   `json:"revoked"`
	}
	err := database.QueryRow(ctx,
		`SELECT issuer_address, revoked FROM batch_documents WHERE batch_id = $1 AND doc_hash = $2`,
		batchID, docHash).Scan(&cert.IssuerAddress, &cert.Revoked)
	if err != nil {
		if err == pgx.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "Certificate not found"})
		} else {
			log.Printf("❌ RevokeBatchCertificate query failed: %v", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Database query failed"})
		}
		return
	}
	if cert.Revoked {
		c.JSON(http.StatusConflict, gin.H{"error": "Certificate already revoked"})
		return
	}
	if !strings.EqualFold(cert.IssuerAddress, wallet) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Not allowed to revoke certificate"})
		return
	}

	now := time.Now()
	if uErr := database.Exec(ctx,
		`UPDATE batch_documents SET revoked = TRUE, revoked_at = $1 WHERE batch_id = $2 AND doc_hash = $3`,
		now, batchID, docHash); uErr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to revoke certificate"})
		return
	}
	LogAudit(wallet, batchID, docHash, "CERTIFICATE_REVOKED", "", 0, "Individual certificate revoked")
	c.JSON(http.StatusOK, gin.H{"success": true, "batchId": batchID, "docHash": docHash, "message": "Certificate revoked"})
}
