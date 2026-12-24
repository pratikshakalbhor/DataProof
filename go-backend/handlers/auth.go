package handlers

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"cryptovault/auth"
	"cryptovault/config"
	"cryptovault/database"
)

// Package-level auth state — initialized by InitAuth in main.go
var (
	authn      *auth.Authenticator
	sessionMgr *auth.SessionManager
	authCfg    *config.Config
)

// InitAuth initializes package-level auth dependencies.
func InitAuth(cfg *config.Config, store auth.NonceStore, sm *auth.SessionManager) {
	authn = auth.NewAuthenticator(cfg, store)
	sessionMgr = sm
	authCfg = cfg
}

// walletAddressFromContext extracts the authenticated wallet address from Gin context.
func walletAddressFromContext(c *gin.Context) string {
	if addr, exists := c.Get("walletAddress"); exists {
		if addrStr, ok := addr.(string); ok {
			return addrStr
		}
	}
	return ""
}

func contextWithTimeout() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 10*time.Second)
}

func sha256Sum(data []byte) []byte {
	h := sha256.Sum256(data)
	return h[:]
}

// AuthNonce — POST /api/auth/nonce
// Returns an EIP-4361 SIWE message for the given wallet address.
// The nonce is single-use and expires after the configured duration.
func AuthNonce(c *gin.Context) {
	var body struct {
		Address string `json:"address" binding:"required"`
		ChainID uint64 `json:"chainId"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request: " + err.Error()})
		return
	}

	address := strings.ToLower(body.Address)

	// Validate Ethereum address format
	if !isValidEthAddress(address) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid Ethereum address"})
		return
	}

	// Create nonce via authenticator (also stores in PostgreSQL via PostgresNonceStore)
	msg, nonce, err := authn.CreateNonce(address)
	if err != nil {
		log.Printf("❌ Nonce creation failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create nonce"})
		return
	}

	expiresAt := time.Now().Add(authCfg.NonceExpiration)

	c.JSON(http.StatusOK, gin.H{
		"success":   true,
		"message":   msg,
		"nonce":     nonce,
		"address":   address,
		"expiresAt": expiresAt,
		"domain":    authCfg.AuthDomain,
		"chainId":   authCfg.ChainID,
		"scheme":    authCfg.AuthScheme,
	})
}

// AuthVerify — POST /api/auth/verify
// Validates the SIWE signature and nonce, returns a JWT session token.
func AuthVerify(c *gin.Context) {
	var body struct {
		Message   string `json:"message" binding:"required"`
		Signature string `json:"signature" binding:"required"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request: " + err.Error()})
		return
	}

	// Verify signature and consume nonce
	session, err := authn.VerifyConsume(body.Message, body.Signature)
	if err != nil {
		log.Printf("❌ Auth verification failed: %v", err)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Authentication failed: " + err.Error()})
		return
	}

	// Create JWT session token
	token, err := sessionMgr.CreateSessionToken(session)
	if err != nil {
		log.Printf("❌ Token creation failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create session"})
		return
	}

	// Store session in PostgreSQL
	ctx, cancel := contextWithTimeout()
	defer cancel()

	tokenHash := hashToken(token)

	err = database.Exec(ctx,
		"INSERT INTO auth_sessions (address, token_hash, expires_at, created_at, chain_id) VALUES ($1, $2, $3, NOW(), $4)",
		session.Address, tokenHash, session.ExpiresAt, session.ChainID)
	if err != nil {
		log.Printf("❌ Failed to store session: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to store session"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success":   true,
		"token":     token,
		"address":   session.Address,
		"expiresAt": session.ExpiresAt,
		"chainId":   session.ChainID,
		"message":   "Authentication successful",
	})
}

// AuthLogout - POST /api/auth/logout
// Invalidates the current session.
func AuthLogout(c *gin.Context) {
	wallet := walletAddressFromContext(c)
	if wallet == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Authentication required"})
		return
	}

	// Delete session(s) from PostgreSQL (prefer the specific token hash).
	ctx, cancel := contextWithTimeout()
	defer cancel()
	if hashVal, ok := c.Get("sessionTokenHash"); ok {
		if hashStr, ok2 := hashVal.(string); ok2 && hashStr != "" {
			_ = database.Exec(ctx, "DELETE FROM auth_sessions WHERE token_hash = $1", hashStr)
		} else {
			_ = database.Exec(ctx, "DELETE FROM auth_sessions WHERE address = $1", wallet)
		}
	} else {
		_ = database.Exec(ctx, "DELETE FROM auth_sessions WHERE address = $1", wallet)
	}

	LogAudit(wallet, "", "", "USER_LOGOUT", "", 0, "User logged out")

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Logged out"})
}

// AuthSession — GET /api/auth/session (authenticated)
// Returns the current session info.
func AuthSession(c *gin.Context) {
	wallet := walletAddressFromContext(c)
	if wallet == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Authentication required"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success":       true,
		"address":       wallet,
		"authenticated": true,
	})
}

// hashToken creates a SHA-256 hash of a token for storage.
func hashToken(token string) string {
	h := sha256Sum([]byte(token))
	return fmt.Sprintf("%x", h)
}

// isValidEthAddress checks if a string is a valid Ethereum address format.
func isValidEthAddress(addr string) bool {
	if len(addr) != 42 {
		return false
	}
	if !strings.HasPrefix(addr, "0x") {
		return false
	}
	for _, c := range addr[2:] {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// EnsureUserExists inserts a user record if one doesn't exist for the given wallet.
func EnsureUserExists(ctx context.Context, walletAddress string) error {
	err := database.Exec(ctx,
		"INSERT INTO users (wallet_address, created_at, updated_at) VALUES ($1, NOW(), NOW()) ON CONFLICT (wallet_address) DO NOTHING",
		walletAddress)
	return err
}

// ConsumeNoncePGX validates and consumes a nonce atomically.
// Returns true if the nonce was valid, unused, and not expired.
// Uses SELECT ... FOR UPDATE SKIP LOCKED to prevent race conditions.
func ConsumeNoncePGX(ctx context.Context, address, nonce string) (bool, error) {
	var exists bool
	err := database.QueryRow(ctx,
		"SELECT consumed FROM auth_nonces WHERE address = $1 AND nonce = $2 AND consumed = FALSE AND expires_at > NOW() FOR UPDATE SKIP LOCKED",
		address, nonce).Scan(&exists)

	if err != nil {
		if err == pgx.ErrNoRows {
			return false, nil // nonce not found, already consumed, or expired
		}
		return false, err
	}

	// Mark the nonce as consumed
	err = database.Exec(ctx,
		"UPDATE auth_nonces SET consumed = TRUE WHERE address = $1 AND nonce = $2 AND consumed = FALSE",
		address, nonce)
	if err != nil {
		return false, err
	}

	return true, nil
}
