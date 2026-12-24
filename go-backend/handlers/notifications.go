package handlers

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"cryptovault/database"
)

// ── GET NOTIFICATIONS ──────────────────────────
func GetNotifications(c *gin.Context) {
	wallet := c.Query("wallet")
	if wallet == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "wallet required"})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	rows, err := database.Query(ctx,
		`SELECT id, user_wallet, message, notif_type, file_id, read, created_at
		 FROM notifications WHERE user_wallet = $1
		 ORDER BY created_at DESC LIMIT 50`,
		wallet)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": true, "notifications": []interface{}{}, "unread": 0,
		})
		return
	}
	defer rows.Close()

	type notification struct {
		ID         int       `json:"id"`
		UserWallet string    `json:"userWallet"`
		Message    string    `json:"message"`
		Type       string    `json:"type"`
		FileID     string    `json:"fileId"`
		Read       bool      `json:"read"`
		CreatedAt  time.Time `json:"createdAt"`
	}

	var notifications []notification
	for rows.Next() {
		var n notification
		if err := rows.Scan(&n.ID, &n.UserWallet, &n.Message, &n.Type, &n.FileID, &n.Read, &n.CreatedAt); err != nil {
			continue
		}
		notifications = append(notifications, n)
	}

	if notifications == nil {
		notifications = []notification{}
	}

	unreadRow := database.QueryRow(ctx,
		`SELECT COUNT(*) FROM notifications WHERE user_wallet = $1 AND read = FALSE`, wallet)
	var unread int64
	unreadRow.Scan(&unread)

	c.JSON(http.StatusOK, gin.H{
		"success":       true,
		"notifications": notifications,
		"unread":        unread,
		"total":         len(notifications),
	})
}

// ── MARK ALL READ ──────────────────────────────
func MarkNotificationsRead(c *gin.Context) {
	wallet := c.Query("wallet")
	if wallet == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "wallet required"})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	err := database.Exec(ctx,
		`UPDATE notifications SET read = TRUE WHERE user_wallet = $1 AND read = FALSE`,
		wallet)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to mark notifications read"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"updated": 0,
	})
}

// ── CREATE NOTIFICATION API ────────────────────
func CreateNotificationAPI(c *gin.Context) {
	var body struct {
		Wallet  string `json:"wallet"`
		Message string `json:"message"`
		Type    string `json:"type"`
		FileId  string `json:"fileId"`
	}

	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request"})
		return
	}

	CreateNotification(body.Wallet, body.Message, body.Type, body.FileId)
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// ── INTERNAL HELPER ────────────────────────────
func CreateNotification(wallet, message, notifType, fileId string) {
	if wallet == "" || wallet == "unknown" {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	err := database.Exec(ctx,
		`INSERT INTO notifications (user_wallet, message, notif_type, file_id, read, created_at)
		 VALUES ($1, $2, $3, $4, FALSE, NOW())`,
		wallet, message, notifType, fileId)
	if err != nil {
		fmt.Printf("[NOTIFICATION ERROR] Failed to insert: %v\n", err)
	}
}

// ── SMART NOTIFICATION MESSAGES ───────────────
func NotifyUpload(wallet, filename, fileId string) {
	msg := fmt.Sprintf("📁 File '%s' uploaded & saved to blockchain registry", filename)
	CreateNotification(wallet, msg, "success", fileId)
}

func NotifyBlockchainSealed(wallet, filename, txHash, fileId string) {
	short := txHash
	if len(txHash) > 16 {
		short = txHash[:10] + "..." + txHash[len(txHash)-6:]
	}
	msg := fmt.Sprintf("⛓️ '%s' sealed on Ethereum Sepolia! TX: %s", filename, short)
	CreateNotification(wallet, msg, "success", fileId)
}

func NotifyVerifyValid(wallet, filename, fileId string) {
	msg := fmt.Sprintf("✅ File '%s' verified — integrity confirmed, no tampering detected", filename)
	CreateNotification(wallet, msg, "success", fileId)
}

func NotifyTamperDetected(wallet, filename, fileId string) {
	msg := fmt.Sprintf("🚨 SECURITY ALERT: '%s' has been TAMPERED! File hash mismatch detected. Restore immediately!", filename)
	CreateNotification(wallet, msg, "error", fileId)
}

func NotifyExpiryWarning(wallet, filename, fileId string, daysLeft int) {
	msg := fmt.Sprintf("⚠️ File '%s' expires in %d day(s). Renew or download before expiry!", filename, daysLeft)
	CreateNotification(wallet, msg, "warning", fileId)
}

func NotifyRestored(wallet, filename, fileId string) {
	msg := fmt.Sprintf("🔄 File '%s' successfully restored to original version", filename)
	CreateNotification(wallet, msg, "success", fileId)
}

func NotifyRevoked(wallet, filename, fileId string) {
	msg := fmt.Sprintf("🔒 File '%s' has been revoked and is no longer accessible", filename)
	CreateNotification(wallet, msg, "warning", fileId)
}

func NotifyChainVerified(wallet, filename, txHash, fileId string) {
	short := txHash
	if len(txHash) > 16 {
		short = txHash[:10] + "..." + txHash[len(txHash)-6:]
	}
	msg := fmt.Sprintf("⛓️ '%s' verified on Ethereum! TX: %s", filename, short)
	CreateNotification(wallet, msg, "success", fileId)
}

func NotifyShared(wallet, filename, fileId string) {
	msg := fmt.Sprintf("🔗 File '%s' verification link has been shared", filename)
	CreateNotification(wallet, msg, "info", fileId)
}
