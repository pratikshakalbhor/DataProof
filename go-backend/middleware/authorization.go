package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"cryptovault/database"
)

// ResourceOwner checks that the authenticated wallet owns the resource identified by fileId.
// It queries PostgreSQL to verify walletAddress matches the record's WalletAddress.
// Public documents (visibility == "public") are accessible to all authenticated users.
func ResourceOwner(resourceType string) gin.HandlerFunc {
	return func(c *gin.Context) {
		fileID := c.Param("id")
		if fileID == "" {
			fileID = c.Param("fileId")
		}
		if fileID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Resource ID required"})
			c.Abort()
			return
		}

		wallet := WalletAddressFromContext(c)
		if wallet == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Authentication required"})
			c.Abort()
			return
		}

		var record struct {
			FileID        string `json:"fileId"`
			WalletAddress string `json:"walletAddress"`
			Visibility    string `json:"visibility"`
		}
		ctx := c.Request.Context()
		err := database.QueryRow(ctx,
			`SELECT file_id, wallet_address, visibility FROM documents WHERE file_id = $1`,
			fileID).Scan(&record.FileID, &record.WalletAddress, &record.Visibility)
		if err != nil {
			if err == pgx.ErrNoRows {
				c.JSON(http.StatusNotFound, gin.H{"error": "Resource not found", "code": "FILE_NOT_FOUND"})
			} else {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify resource ownership", "code": "DB_ERROR"})
			}
			c.Abort()
			return
		}

		// Owner always has access
		if strings.EqualFold(record.WalletAddress, wallet) {
			c.Next()
			return
		}

		// Public documents are readable by all authenticated users
		if record.Visibility == "public" {
			c.Next()
			return
		}

		// Check sharedWith list
		var sharedWith []string
		database.QueryRow(ctx,
			`SELECT shared_with FROM documents WHERE file_id = $1`,
			fileID).Scan(&sharedWith)
		for _, shared := range sharedWith {
			if strings.EqualFold(shared, wallet) {
				c.Next()
				return
			}
		}

		c.JSON(http.StatusForbidden, gin.H{"error": "Access denied — you do not own this resource"})
		c.Abort()
	}
}

// RequireAdmin checks that the authenticated address is the contract admin/owner.
// This is enforced at the contract level for blockchain operations; here we check
// a configurable admin address list from context or environment.
func RequireAdmin(adminAddresses map[string]bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		wallet := WalletAddressFromContext(c)
		if wallet == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Authentication required"})
			c.Abort()
			return
		}
		if !adminAddresses[wallet] {
			c.JSON(http.StatusForbidden, gin.H{"error": "Admin access required"})
			c.Abort()
			return
		}
		c.Next()
	}
}
