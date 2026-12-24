package auth

import (
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// SessionClaims represents JWT claims for an authenticated session.
type SessionClaims struct {
	Address string `json:"address"`
	ChainID uint64 `json:"chainId"`
	jwt.RegisteredClaims
}

// SessionManager handles JWT creation and validation.
type SessionManager struct {
	secret []byte
}

// NewSessionManager creates a new session manager.
func NewSessionManager(secret []byte) *SessionManager {
	return &SessionManager{secret: secret}
}

// CreateSessionToken creates a signed JWT for an authenticated session.
func (m *SessionManager) CreateSessionToken(session *Session) (string, error) {
	claims := SessionClaims{
		Address: session.Address,
		ChainID: session.ChainID,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   session.Address,
			ExpiresAt: jwt.NewNumericDate(session.ExpiresAt),
			IssuedAt:  jwt.NewNumericDate(session.IssuedAt),
			NotBefore: jwt.NewNumericDate(session.IssuedAt),
			Issuer:    "dataproof",
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(m.secret)
}

// ValidateSessionToken parses and validates a JWT session token.
func (m *SessionManager) ValidateSessionToken(tokenStr string) (*SessionClaims, error) {
	token, err := jwt.ParseWithClaims(tokenStr, &SessionClaims{}, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return m.secret, nil
	})
	if err != nil {
		return nil, fmt.Errorf("token parse failed: %w", err)
	}

	claims, ok := token.Claims.(*SessionClaims)
	if !ok || !token.Valid {
		return nil, fmt.Errorf("invalid token claims")
	}

	return claims, nil
}

// IsExpired checks if the session has expired.
func (c *SessionClaims) IsExpired() bool {
	if c.ExpiresAt == nil {
		return true
	}
	return time.Now().After(c.ExpiresAt.Time)
}
