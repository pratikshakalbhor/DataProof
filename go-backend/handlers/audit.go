package handlers

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"cryptovault/database"
	"cryptovault/models"
)

// LogAudit — Internal helper to save blockchain forensic events
func LogAudit(wallet, fileId, fileName, eventType, txHash string, block uint64, details string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	logID := fmt.Sprintf("LOG-%d", time.Now().UnixNano())

	err := database.Exec(ctx,
		`INSERT INTO audit_logs (log_id, file_id, file_name, wallet_address, event_type, tx_hash, block_number, timestamp, details)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, NOW(), $8)`,
		logID, fileId, fileName, wallet, eventType, txHash, block, details)
	if err != nil {
		fmt.Printf("[AUDIT ERROR] Failed to log event %s: %v\n", eventType, err)
	}
}

// GetAuditLogs — GET /api/audit-logs
func GetAuditLogs(c *gin.Context) {
	wallet := c.Query("wallet")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var query string
	var args []interface{}
	if wallet != "" {
		query = `SELECT id, log_id, file_id, file_name, wallet_address, event_type, COALESCE(tx_hash, ''), block_number, timestamp, details
		 FROM audit_logs WHERE wallet_address = $1 ORDER BY timestamp DESC`
		args = append(args, wallet)
	} else {
		query = `SELECT id, log_id, file_id, file_name, wallet_address, event_type, COALESCE(tx_hash, ''), block_number, timestamp, details
		 FROM audit_logs ORDER BY timestamp DESC`
	}

	rows, err := database.Query(ctx, query, args...)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch logs"})
		return
	}
	defer rows.Close()

	var logs []models.AuditLog
	for rows.Next() {
		var l models.AuditLog
		if err := rows.Scan(&l.ID, &l.LogID, &l.FileID, &l.FileName, &l.WalletAddress,
			&l.EventType, &l.TxHash, &l.BlockNumber, &l.Timestamp, &l.Details); err != nil {
			continue
		}
		logs = append(logs, l)
	}

	if logs == nil {
		logs = []models.AuditLog{}
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "logs": logs})
}

// GetTamperLogs — GET /api/tamper-logs
func GetTamperLogs(c *gin.Context) {
	wallet := c.Query("wallet")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var query string
	var args []interface{}
	if wallet != "" {
		query = `SELECT id, document_id, file_id, filename, wallet_address, original_hash, tampered_hash,
			original_size, tampered_size, detected_at, chain_state, diff_data, is_tampered
		 FROM verification_history WHERE wallet_address = $1 ORDER BY detected_at DESC`
		args = append(args, strings.ToLower(wallet))
	} else {
		query = `SELECT id, document_id, file_id, filename, wallet_address, original_hash, tampered_hash,
			original_size, tampered_size, detected_at, chain_state, diff_data, is_tampered
		 FROM verification_history ORDER BY detected_at DESC`
	}

	rows, err := database.Query(ctx, query, args...)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch tamper logs"})
		return
	}
	defer rows.Close()

	type tamperLog struct {
		ID            int       `json:"id"`
		DocumentID    *int      `json:"documentId"`
		FileID        string    `json:"fileId"`
		Filename      string    `json:"filename"`
		WalletAddress string    `json:"walletAddress"`
		OriginalHash  string    `json:"originalHash"`
		TamperedHash  string    `json:"tamperedHash"`
		OriginalSize  int64     `json:"originalSize"`
		TamperedSize  int64     `json:"tamperedSize"`
		DetectedAt    time.Time `json:"detectedAt"`
		ChainState    string    `json:"chainState"`
		DiffData      string    `json:"diffData"`
		IsTampered    bool      `json:"isTampered"`
	}

	var logs []tamperLog
	for rows.Next() {
		var l tamperLog
		if err := rows.Scan(&l.ID, &l.DocumentID, &l.FileID, &l.Filename, &l.WalletAddress,
			&l.OriginalHash, &l.TamperedHash, &l.OriginalSize, &l.TamperedSize, &l.DetectedAt,
			&l.ChainState, &l.DiffData, &l.IsTampered); err != nil {
			continue
		}
		logs = append(logs, l)
	}

	if logs == nil {
		logs = []tamperLog{}
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "logs": logs})
}
