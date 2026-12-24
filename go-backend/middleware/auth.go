package middleware

import (
	"net/http"
	"strings"

	"cryptovault/auth"
	"github.com/gin-gonic/gin"
)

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
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid authorization format — use Bearer <token>"})
			c.Abort()
			return
		}

		claims, err := sm.ValidateSessionToken(parts[1])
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

		c.Set("walletAddress", claims.Address)
		c.Set("sessionChainID", claims.ChainID)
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

		claims, err := sm.ValidateSessionToken(parts[1])
		if err != nil || claims.IsExpired() {
			c.Next()
			return
		}

		c.Set("walletAddress", claims.Address)
		c.Set("sessionChainID", claims.ChainID)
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
