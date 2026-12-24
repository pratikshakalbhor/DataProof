package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math/big"
	"net/url"
	"strings"
	"time"

	"cryptovault/config"
	"cryptovault/database"
	"github.com/ethereum/go-ethereum/accounts"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/jackc/pgx/v5"
)

// NonceStore is an interface for storing and validating nonces.
// Implementations can use MongoDB, Redis, or in-memory maps.
type NonceStore interface {
	StoreNonce(address, nonce string, expiresAt time.Time) error
	ConsumeNonce(address, nonce string) (bool, error)
	NonceExists(address, nonce string) bool
}

// InMemoryNonceStore is a development-only nonce store.
// Production should use MongoDB or Redis.
type InMemoryNonceStore struct {
	nonces map[string]nonceEntry
}

type nonceEntry struct {
	nonce     string
	expiresAt time.Time
	consumed  bool
}

// NewInMemoryNonceStore creates a new in-memory nonce store (dev only).
func NewInMemoryNonceStore() *InMemoryNonceStore {
	return &InMemoryNonceStore{
		nonces: make(map[string]nonceEntry),
	}
}

// StoreNonce stores a nonce for an address.
func (s *InMemoryNonceStore) StoreNonce(address, nonce string, expiresAt time.Time) error {
	s.nonces[strings.ToLower(address)] = nonceEntry{
		nonce:     nonce,
		expiresAt: expiresAt,
		consumed:  false,
	}
	return nil
}

// ConsumeNonce validates and consumes a nonce. Returns true if valid and unused.
func (s *InMemoryNonceStore) ConsumeNonce(address, nonce string) (bool, error) {
	addr := strings.ToLower(address)
	entry, exists := s.nonces[addr]
	if !exists {
		return false, fmt.Errorf("nonce not found for address: %s", addr)
	}
	if entry.consumed {
		return false, fmt.Errorf("nonce already consumed (replay attack)")
	}
	if time.Now().After(entry.expiresAt) {
		return false, fmt.Errorf("nonce expired")
	}
	if entry.nonce != nonce {
		return false, fmt.Errorf("nonce mismatch")
	}
	// Mark as consumed
	entry.consumed = true
	s.nonces[addr] = entry
	return true, nil
}

// NonceExists checks if a nonce exists for an address.
func (s *InMemoryNonceStore) NonceExists(address, nonce string) bool {
	return false // not used in this implementation
}

// PostgresNonceStore stores nonces in PostgreSQL for persistence across restarts.
// Uses SELECT ... FOR UPDATE SKIP LOCKED to prevent race conditions on concurrent consumption.
type PostgresNonceStore struct{}

// NewPostgresNonceStore creates a PostgreSQL-backed nonce store.
func NewPostgresNonceStore() *PostgresNonceStore {
	return &PostgresNonceStore{}
}

// StoreNonce stores a nonce for an address in PostgreSQL.
func (s *PostgresNonceStore) StoreNonce(address, nonce string, expiresAt time.Time) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Mark existing nonces for this address as consumed
	err := database.Exec(ctx,
		"UPDATE auth_nonces SET consumed = TRUE WHERE address = $1 AND consumed = FALSE",
		strings.ToLower(address))
	if err != nil {
		return err
	}

	err = database.Exec(ctx,
		`INSERT INTO auth_nonces (address, nonce, expires_at, consumed, created_at)
		 VALUES ($1, $2, $3, FALSE, NOW())`,
		strings.ToLower(address), nonce, expiresAt)
	return err
}

// ConsumeNonce validates and consumes a nonce atomically.
// Returns true if valid and unused. Uses SELECT ... FOR UPDATE SKIP LOCKED
// to prevent race conditions under concurrent requests.
func (s *PostgresNonceStore) ConsumeNonce(address, nonce string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var exists bool
	err := database.QueryRow(ctx,
		`SELECT consumed FROM auth_nonces
		 WHERE address = $1 AND nonce = $2 AND consumed = FALSE AND expires_at > NOW()
		 FOR UPDATE SKIP LOCKED`,
		strings.ToLower(address), nonce).Scan(&exists)

	if err != nil {
		if err == pgx.ErrNoRows {
			return false, nil // nonce not found, already consumed, or expired
		}
		return false, err
	}

	// Mark the nonce as consumed
	err = database.Exec(ctx,
		`UPDATE auth_nonces SET consumed = TRUE
		 WHERE address = $1 AND nonce = $2 AND consumed = FALSE`,
		strings.ToLower(address), nonce)
	if err != nil {
		return false, err
	}

	return true, nil
}

// NonceExists checks if a nonce exists for an address.
func (s *PostgresNonceStore) NonceExists(address, nonce string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var count int
	database.QueryRow(ctx,
		`SELECT COUNT(*) FROM auth_nonces
		 WHERE address = $1 AND nonce = $2 AND consumed = FALSE AND expires_at > NOW()`,
		strings.ToLower(address), nonce).Scan(&count)
	return count > 0
}

// Session represents an authenticated user session.
type Session struct {
	Address   string    `json:"address"`
	Nonce     string    `json:"-"`
	IssuedAt  time.Time `json:"issuedAt"`
	ExpiresAt time.Time `json:"expiresAt"`
	ChainID   uint64    `json:"chainId"`
}

// Authenticator handles EIP-4361 Sign-In with Ethereum.
type Authenticator struct {
	cfg        *config.Config
	nonceStore NonceStore
	jwtSecret  []byte
}

// NewAuthenticator creates a new EIP-4361 authenticator.
func NewAuthenticator(cfg *config.Config, store NonceStore) *Authenticator {
	return &Authenticator{
		cfg:        cfg,
		nonceStore: store,
		jwtSecret:  cfg.JWTSecret,
	}
}

// GenerateNonce creates a cryptographically random hex-encoded nonce.
func GenerateNonce() (string, error) {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", fmt.Errorf("failed to generate random nonce: %w", err)
	}
	return hex.EncodeToString(bytes), nil
}

// BuildSIWEMessage constructs an EIP-4361 compliant sign-in message.
func (a *Authenticator) BuildSIWEMessage(address, nonce string) string {
	now := time.Now().UTC()
	issuedAt := now.Format(time.RFC3339)
	expiration := now.Add(a.cfg.NonceExpiration).Format(time.RFC3339)

	message := fmt.Sprintf(`%s wants you to sign in with your Ethereum account:
%s

I accept the %s Terms of Service: %s/tos

URI: %s
Version: 1
Chain ID: %d
Nonce: %s
Issued At: %s
Expiration Time: %s
Resources:
- %s/v1/auth/verify`,
		a.cfg.AuthDomain,
		address,
		a.cfg.AuthDomain,
		a.cfg.AuthScheme+"://"+a.cfg.AuthDomain,
		a.cfg.AuthScheme+"://"+a.cfg.AuthDomain,
		a.cfg.ChainID,
		nonce,
		issuedAt,
		expiration,
		a.cfg.AuthScheme+"://"+a.cfg.AuthDomain,
	)
	return message
}

// CreateNonce generates a nonce, stores it, and returns the SIWE message.
func (a *Authenticator) CreateNonce(address string) (string, string, error) {
	nonce, err := GenerateNonce()
	if err != nil {
		return "", "", err
	}

	expiresAt := time.Now().Add(a.cfg.NonceExpiration)
	if err := a.nonceStore.StoreNonce(address, nonce, expiresAt); err != nil {
		return "", "", err
	}

	message := a.BuildSIWEMessage(address, nonce)
	return message, nonce, nil
}

// VerifySignature validates an Ethereum signature against the SIWE message.
// Returns the recovered address if valid.
func VerifySignature(message, signature string) (string, error) {
	sig := strings.TrimPrefix(signature, "0x")
	sigBytes, err := hex.DecodeString(sig)
	if err != nil {
		return "", fmt.Errorf("failed to decode signature: %w", err)
	}
	if len(sigBytes) != 65 {
		return "", fmt.Errorf("invalid signature length: expected 65, got %d", len(sigBytes))
	}

	// Fix recovery ID (MetaMask returns 27/28, go-ethereum expects 0/1)
	if sigBytes[64] >= 27 {
		sigBytes[64] -= 27
	}

	hash := accounts.TextHash([]byte(message))
	pubKey, err := crypto.SigToPub(hash, sigBytes)
	if err != nil {
		return "", fmt.Errorf("failed to recover public key: %w", err)
	}

	recoveredAddr := crypto.PubkeyToAddress(*pubKey)
	return strings.ToLower(recoveredAddr.Hex()), nil
}

// ValidateSIWEMessage parses and validates an EIP-4361 message structure.
// Returns the address, nonce, and chain ID if valid.
func ValidateSIWEMessage(message string) (address, nonce string, chainID uint64, err error) {
	lines := strings.Split(message, "\n")
	if len(lines) < 8 {
		return "", "", 0, fmt.Errorf("message too short")
	}

	// Parse domain line: "domain wants you to sign in..."
	if !strings.Contains(lines[0], "wants you to sign in with your Ethereum account:") {
		return "", "", 0, fmt.Errorf("invalid SIWE domain line")
	}
	address = strings.TrimSpace(lines[1])

	// Find nonce line
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "Nonce:") {
			nonce = strings.TrimSpace(strings.TrimPrefix(trimmed, "Nonce:"))
			break
		}
	}
	if nonce == "" {
		return "", "", 0, fmt.Errorf("nonce not found in message")
	}

	// Find chain ID line
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "Chain ID:") {
			idStr := strings.TrimSpace(strings.TrimPrefix(trimmed, "Chain ID:"))
			// Parse without big.Int for simplicity
			fmt.Sscanf(idStr, "%d", &chainID)
			break
		}
	}

	return address, nonce, chainID, nil
}

// VerifyConsume validates a signature, checks the nonce, and consumes it.
// Returns a Session if authentication succeeds.
func (a *Authenticator) VerifyConsume(message, signature string) (*Session, error) {
	// 1. Recover signer address from signature
	recoveredAddr, err := VerifySignature(message, signature)
	if err != nil {
		return nil, fmt.Errorf("signature verification failed: %w", err)
	}

	// 2. Parse message to get address, nonce, chain ID
	msgAddr, nonce, chainID, err := ValidateSIWEMessage(message)
	if err != nil {
		return nil, fmt.Errorf("message parsing failed: %w", err)
	}

	// 3. Validate domain matches
	if !strings.Contains(message, a.cfg.AuthDomain) {
		return nil, fmt.Errorf("auth domain mismatch")
	}

	// 4. Validate recovered address matches message address
	if strings.ToLower(recoveredAddr) != strings.ToLower(msgAddr) {
		return nil, fmt.Errorf("signer address does not match message address")
	}

	// 5. Validate chain ID matches configured chain
	if a.cfg.ChainID != 0 && chainID != a.cfg.ChainID {
		return nil, fmt.Errorf("chain ID mismatch: message=%d expected=%d", chainID, a.cfg.ChainID)
	}

	// 6. Validate and consume nonce (single-use, expiration check)
	ok, err := a.nonceStore.ConsumeNonce(msgAddr, nonce)
	if err != nil {
		return nil, fmt.Errorf("nonce validation failed: %w", err)
	}
	if !ok {
		return nil, fmt.Errorf("nonce invalid, expired, or already consumed")
	}

	// 7. Create session
	now := time.Now()
	session := &Session{
		Address:   strings.ToLower(msgAddr),
		Nonce:     nonce,
		IssuedAt:  now,
		ExpiresAt: now.Add(a.cfg.SessionExpiration),
		ChainID:   chainID,
	}

	return session, nil
}

// ParseChainID extracts the chain ID from a hex string (e.g. "0xaa36a7").
func ParseChainID(chainIDHex string) (uint64, error) {
	hexStr := strings.TrimPrefix(chainIDHex, "0x")
	id, ok := new(big.Int).SetString(hexStr, 16)
	if !ok {
		return 0, fmt.Errorf("invalid chain ID: %s", chainIDHex)
	}
	return id.Uint64(), nil
}

// ValidateURI ensures a URI uses the expected scheme and domain.
func ValidateURI(uriStr, expectedDomain string) error {
	u, err := url.Parse(uriStr)
	if err != nil {
		return fmt.Errorf("invalid URI: %w", err)
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return fmt.Errorf("URI scheme must be http or https")
	}
	if u.Host != expectedDomain {
		return fmt.Errorf("URI host mismatch: %s != %s", u.Host, expectedDomain)
	}
	return nil
}
