package middleware

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"strings"
	"time"

	"cryptovault/auth"
	"cryptovault/database"
	"github.com/gin-gonic/gin"
)

func tokenHash(token string) string {
	h := sha256.Sum256([]byte(token))
	return fmt.Sprintf("%x", h[:])
}

func sessionExists(ctx context.Context, hash string) (bool, error) {
	if err := database.EnsureConnected(); err != nil {
		return false, err
	}
	var exists bool
	err := database.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM auth_sessions WHERE token_hash = $1 AND expires_at > NOW())`,
		hash).Scan(&exists)
	return exists, err
}

// AuthMiddleware requires a valid JWT session token.
// The token is expected in the Authorization header as "Bearer <token>".
// On success, the wallet address is stored in the context as "walletAddress".
func AuthMiddleware(sm *auth.SessionManager) gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Authorization header required"})
			c.Abort()
			return
		}

		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid authorization format - use Bearer <token>"})
			c.Abort()
			return
		}

		token := parts[1]
		claims, err := sm.ValidateSessionToken(token)
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid or expired token"})
			c.Abort()
			return
		}

		if claims.IsExpired() {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Session expired"})
			c.Abort()
			return
		}

		// Server-side session invalidation check (logout must revoke the token).
		hash := tokenHash(token)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		exists, err := sessionExists(ctx, hash)
		cancel()
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Session validation failed"})
			c.Abort()
			return
		}
		if !exists {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Session invalidated"})
			c.Abort()
			return
		}

		c.Set("walletAddress", claims.Address)
		c.Set("sessionChainID", claims.ChainID)
		c.Set("sessionTokenHash", hash)
		c.Next()
	}
}

// OptionalAuthMiddleware validates a JWT if present but does not require it.
// Used for public endpoints that can optionally associate with a session.
func OptionalAuthMiddleware(sm *auth.SessionManager) gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			c.Next()
			return
		}

		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			c.Next()
			return
		}

		token := parts[1]
		claims, err := sm.ValidateSessionToken(token)
		if err != nil || claims.IsExpired() {
			c.Next()
			return
		}

		hash := tokenHash(token)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		exists, err := sessionExists(ctx, hash)
		cancel()
		if err != nil || !exists {
			c.Next()
			return
		}

		c.Set("walletAddress", claims.Address)
		c.Set("sessionChainID", claims.ChainID)
		c.Set("sessionTokenHash", hash)
		c.Next()
	}
}

// WalletAddressFromContext retrieves the authenticated wallet address from the Gin context.
// Returns empty string if no authenticated user is present.
func WalletAddressFromContext(c *gin.Context) string {
	if addr, exists := c.Get("walletAddress"); exists {
		if addrStr, ok := addr.(string); ok {
			return addrStr
		}
	}
	return ""
}

// RequireWallet ensures an authenticated wallet is present.
func RequireWallet() gin.HandlerFunc {
	return func(c *gin.Context) {
		wallet := WalletAddressFromContext(c)
		if wallet == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Authentication required"})
			c.Abort()
			return
		}
		c.Next()
	}
}
