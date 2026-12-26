package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds all application configuration loaded from environment variables.
type Config struct {
	// Server
	Port       string
	Env        string
	CORSOrigin string

	// Database (PostgreSQL)
	DATABASEURL string
	DBHost      string
	DBPort      string
	DBUser      string
	DBPassword  string
	DBName      string
	DBSSLMode   string

	// Encryption
	EncryptionKey []byte

	// Blockchain
	RPCURL              string
	FileRegistryAddress string
	CryptoVaultAddress  string
	RegistryV2Address   string
	ChainID             uint64

	// IPFS / Pinata
	PinataJWT     string
	PinataGateway string

	// Auth (EIP-4361)
	AuthDomain        string
	AuthScheme        string
	NonceExpiration   time.Duration
	SessionExpiration time.Duration
	JWTSecret         []byte

	// Security
	RateLimitRequests int
	RateLimitWindow   time.Duration
	MaxUploadSize     int64
	AllowedFileTypes  map[string]bool

	// Local dev
	localEnv bool
}

// Load reads configuration from environment variables and validates it.
// Returns an error if any required configuration is missing or invalid.
func Load() (*Config, error) {
	cfg := &Config{}

	// ── Server ──
	cfg.Port = os.Getenv("PORT")
	if cfg.Port == "" {
		cfg.Port = "5001"
	}
	cfg.Env = os.Getenv("ENV")
	if cfg.Env == "" {
		cfg.Env = "development"
	}

	// ── Local dev detection (done early so IsLocal() works during loading) ──
	cfg.localEnv = cfg.detectLocal()

	cfg.CORSOrigin = os.Getenv("CORS_ORIGIN")
	if cfg.CORSOrigin == "" {
		if cfg.localEnv {
			cfg.CORSOrigin = "http://localhost:3000"
		} else {
			return nil, fmt.Errorf("CORS_ORIGIN is required in production")
		}
	}

	// ── Database (PostgreSQL) ──
	cfg.DATABASEURL = os.Getenv("DATABASE_URL")
	if cfg.DATABASEURL == "" {
		cfg.DBHost = os.Getenv("DB_HOST")
		if cfg.DBHost == "" {
			cfg.DBHost = "localhost"
		}
		cfg.DBPort = os.Getenv("DB_PORT")
		if cfg.DBPort == "" {
			cfg.DBPort = "5432"
		}
		cfg.DBUser = os.Getenv("DB_USER")
		if cfg.DBUser == "" {
			cfg.DBUser = "postgres"
		}
		cfg.DBPassword = os.Getenv("DB_PASSWORD")
		cfg.DBName = os.Getenv("DB_NAME")
		if cfg.DBName == "" {
			cfg.DBName = "cryptovault"
		}
		cfg.DBSSLMode = os.Getenv("DB_SSLMODE")
		if cfg.DBSSLMode == "" {
			cfg.DBSSLMode = "disable"
		}
		// Build DATABASE_URL from components
		cfg.DATABASEURL = fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=%s",
			cfg.DBUser, cfg.DBPassword, cfg.DBHost, cfg.DBPort, cfg.DBName, cfg.DBSSLMode)
	}

	// ── Encryption ──
	keyStr := os.Getenv("ENCRYPTION_KEY")
	if keyStr == "" {
		return nil, fmt.Errorf("ENCRYPTION_KEY is required — no hardcoded fallback allowed")
	}
	if len(keyStr) < 32 {
		return nil, fmt.Errorf("ENCRYPTION_KEY must be at least 32 characters")
	}
	cfg.EncryptionKey = []byte(keyStr)[:32]

	// ── Blockchain ──
	cfg.RPCURL = os.Getenv("RPC_URL")
	if cfg.RPCURL == "" && !cfg.IsLocal() {
		return nil, fmt.Errorf("RPC_URL is required in production")
	}
	cfg.FileRegistryAddress = os.Getenv("FILE_REGISTRY_ADDRESS")
	cfg.CryptoVaultAddress = os.Getenv("CRYPTO_VAULT_ADDRESS")
	cfg.RegistryV2Address = os.Getenv("REGISTRY_V2_ADDRESS")
	if cfg.RPCURL != "" {
		if chainIDStr := os.Getenv("CHAIN_ID"); chainIDStr != "" {
			if id, err := strconv.ParseUint(chainIDStr, 10, 64); err == nil {
				cfg.ChainID = id
			}
		}
		if cfg.ChainID == 0 {
			cfg.ChainID = 11155111 // Sepolia default
		}
	}

	// ── IPFS / Pinata ──
	cfg.PinataJWT = os.Getenv("PINATA_JWT")
	if cfg.PinataJWT == "" && !cfg.IsLocal() {
		return nil, fmt.Errorf("PINATA_JWT is required in production")
	}
	cfg.PinataGateway = os.Getenv("PINATA_GATEWAY")
	if cfg.PinataGateway == "" {
		cfg.PinataGateway = "https://gateway.pinata.cloud"
	}

	// ── Auth (EIP-4361) ──
	cfg.AuthDomain = os.Getenv("AUTH_DOMAIN")
	if cfg.AuthDomain == "" {
		if cfg.IsLocal() {
			cfg.AuthDomain = "localhost:3000"
		} else {
			return nil, fmt.Errorf("AUTH_DOMAIN is required")
		}
	}
	cfg.AuthScheme = os.Getenv("AUTH_SCHEME")
	if cfg.AuthScheme == "" {
		cfg.AuthScheme = "https"
	}
	if !cfg.IsLocal() && cfg.AuthScheme != "https" {
		return nil, fmt.Errorf("AUTH_SCHEME must be https in production")
	}

	nonceExpStr := os.Getenv("NONCE_EXPIRATION_MINUTES")
	if nonceExpStr == "" {
		nonceExpStr = "10"
	}
	if d, err := strconv.Atoi(nonceExpStr); err == nil && d > 0 {
		cfg.NonceExpiration = time.Duration(d) * time.Minute
	} else {
		cfg.NonceExpiration = 10 * time.Minute
	}

	sessionExpStr := os.Getenv("SESSION_EXPIRATION_HOURS")
	if sessionExpStr == "" {
		sessionExpStr = "24"
	}
	if d, err := strconv.Atoi(sessionExpStr); err == nil && d > 0 {
		cfg.SessionExpiration = time.Duration(d) * time.Hour
	} else {
		cfg.SessionExpiration = 24 * time.Hour
	}

	jwtSecret := os.Getenv("JWT_SECRET")
	if jwtSecret == "" {
		if cfg.IsLocal() {
			jwtSecret = "dev-secret-do-not-use-in-production"
		} else {
			return nil, fmt.Errorf("JWT_SECRET is required in production")
		}
	}
	if len(jwtSecret) < 32 {
		return nil, fmt.Errorf("JWT_SECRET must be at least 32 characters")
	}
	cfg.JWTSecret = []byte(jwtSecret)

	// ── Security ──
	rlStr := os.Getenv("RATE_LIMIT_REQUESTS")
	if rlStr == "" {
		rlStr = "60"
	}
	if d, err := strconv.Atoi(rlStr); err == nil && d > 0 {
		cfg.RateLimitRequests = d
	} else {
		cfg.RateLimitRequests = 60
	}

	rwStr := os.Getenv("RATE_LIMIT_WINDOW_SECONDS")
	if rwStr == "" {
		rwStr = "60"
	}
	if d, err := strconv.Atoi(rwStr); err == nil && d > 0 {
		cfg.RateLimitWindow = time.Duration(d) * time.Second
	} else {
		cfg.RateLimitWindow = 60 * time.Second
	}

	maxSizeStr := os.Getenv("MAX_UPLOAD_SIZE_MB")
	if maxSizeStr == "" {
		maxSizeStr = "50"
	}
	if d, err := strconv.ParseInt(maxSizeStr, 10, 64); err == nil && d > 0 {
		cfg.MaxUploadSize = d * 1024 * 1024
	} else {
		cfg.MaxUploadSize = 50 * 1024 * 1024
	}

	cfg.AllowedFileTypes = map[string]bool{
		".txt": true, ".pdf": true, ".docx": true, ".doc": true,
		".png": true, ".jpg": true, ".jpeg": true, ".zip": true,
		".csv": true, ".json": true, ".md": true, ".sql": true,
	}

	// ── Local dev detection ──
	// (already performed earlier so IsLocal() works during config loading)

	return cfg, nil
}

// detectLocal determines if the app is running in local development mode.
func (c *Config) detectLocal() bool {
	if os.Getenv("LOCAL_STORAGE") == "true" {
		return true
	}
	env := strings.ToLower(strings.TrimSpace(os.Getenv("ENV")))
	deployEnv := os.Getenv("DEPLOY_ENV")
	nodeEnv := strings.ToLower(strings.TrimSpace(os.Getenv("NODE_ENV")))
	if env == "production" || env == "prod" || deployEnv != "" || nodeEnv == "production" {
		return false
	}
	return true
}

// Validate performs cross-field validation.
func (c *Config) Validate() error {
	var missing []string

	if c.DATABASEURL == "" {
		missing = append(missing, "DATABASE_URL")
	}
	if len(c.EncryptionKey) == 0 {
		missing = append(missing, "ENCRYPTION_KEY")
	}
	if c.JWTSecret == nil || len(c.JWTSecret) < 32 {
		missing = append(missing, "JWT_SECRET (>= 32 chars)")
	}
	if c.CORSOrigin == "" {
		missing = append(missing, "CORS_ORIGIN")
	}

	if len(missing) > 0 {
		return fmt.Errorf("missing required configuration: %s", strings.Join(missing, ", "))
	}

	// Database environment isolation
	lowerDB := strings.ToLower(c.DATABASEURL)
	isLocalDB := strings.Contains(lowerDB, "127.0.0.1") || strings.Contains(lowerDB, "localhost")
	isNeonDB := strings.Contains(lowerDB, "neon.tech")
	if c.IsLocal() && (isNeonDB || !isLocalDB) && os.Getenv("ALLOW_REMOTE_DB_IN_DEV") != "true" {
		return fmt.Errorf("environment isolation error: local development mode cannot connect to remote/production database (%s)", redactURL(c.DATABASEURL))
	}
	if !c.IsLocal() && isLocalDB {
		return fmt.Errorf("environment isolation error: production mode cannot use local database (%s)", redactURL(c.DATABASEURL))
	}

	// Blockchain network consistency validation
	if c.RPCURL != "" {
		lowerRPC := strings.ToLower(c.RPCURL)
		isLocalRPC := strings.Contains(lowerRPC, "localhost") || strings.Contains(lowerRPC, "127.0.0.1")
		if c.ChainID == 11155111 && isLocalRPC {
			return fmt.Errorf("network mismatch: CHAIN_ID=11155111 (Sepolia) cannot use local RPC_URL (%s)", redactURL(c.RPCURL))
		}
		if c.ChainID == 31337 && !isLocalRPC {
			return fmt.Errorf("network mismatch: CHAIN_ID=31337 (Hardhat) requires a local RPC_URL, got %s", redactURL(c.RPCURL))
		}
		if c.ChainID == 11155111 && strings.EqualFold(c.CryptoVaultAddress, "0xe7f1725E7734CE288F8367e1Bb143E90bb3F0512") {
			return fmt.Errorf("network mismatch: CRYPTO_VAULT_ADDRESS is the local Hardhat deployment while CHAIN_ID=11155111 (Sepolia)")
		}
	}
	if c.CryptoVaultAddress != "" && (!strings.HasPrefix(c.CryptoVaultAddress, "0x") || len(c.CryptoVaultAddress) != 42) {
		return fmt.Errorf("invalid CRYPTO_VAULT_ADDRESS format: %s", c.CryptoVaultAddress)
	}
	if c.FileRegistryAddress != "" && (!strings.HasPrefix(c.FileRegistryAddress, "0x") || len(c.FileRegistryAddress) != 42) {
		return fmt.Errorf("invalid FILE_REGISTRY_ADDRESS format: %s", c.FileRegistryAddress)
	}
	if c.RegistryV2Address != "" && (!strings.HasPrefix(c.RegistryV2Address, "0x") || len(c.RegistryV2Address) != 42) {
		return fmt.Errorf("invalid REGISTRY_V2_ADDRESS format: %s", c.RegistryV2Address)
	}

	return nil
}

// IsLocal returns true if running in local development mode.
func (c *Config) IsLocal() bool {
	return c.localEnv
}

// Redacted returns a copy of config with secrets redacted for safe logging.
func (c *Config) Redacted() map[string]string {
	return map[string]string{
		"port":                 c.Port,
		"env":                  c.Env,
		"cors_origin":          c.CORSOrigin,
		"database_url":         redactURL(c.DATABASEURL),
		"db_name":              c.DBName,
		"encryption_key":       "***REDACTED***",
		"rpc_url":              redactURL(c.RPCURL),
		"chain_id":             fmt.Sprintf("%d", c.ChainID),
		"crypto_vault_address": c.CryptoVaultAddress,
		"registry_v2_address":  c.RegistryV2Address,
		"pinata_gateway":       c.PinataGateway,
		"auth_domain":          c.AuthDomain,
		"auth_scheme":          c.AuthScheme,
		"nonce_expiration":     c.NonceExpiration.String(),
		"session_exp":          c.SessionExpiration.String(),
		"max_upload_mb":        fmt.Sprintf("%d", c.MaxUploadSize/(1024*1024)),
		"is_local":             fmt.Sprintf("%v", c.localEnv),
	}
}

func redactURL(u string) string {
	if u == "" {
		return ""
	}
	// Strip userinfo credentials (user:pass@host)
	redacted := u
	if strings.Contains(redacted, "@") {
		parts := strings.SplitN(redacted, "@", 2)
		if len(parts) == 2 {
			redacted = "***@***" + parts[1]
		}
	}
	// Redact common API key path segments (Alchemy/Infura/etc): /v2/<key>, /v3/<key>
	for _, prefix := range []string{"/v2/", "/v3/", "/v1/"} {
		if idx := strings.Index(redacted, prefix); idx >= 0 {
			rest := redacted[idx+len(prefix):]
			// keep nothing after the key segment
			cut := len(rest)
			for i, ch := range rest {
				if ch == '/' || ch == '?' || ch == '#' {
					cut = i
					break
				}
			}
			if cut > 0 {
				redacted = redacted[:idx+len(prefix)] + "***REDACTED***" + rest[cut:]
			}
		}
	}
	// Redact query api keys
	if q := strings.Index(redacted, "?"); q >= 0 {
		// keep base URL, drop query params that may contain keys
		redacted = redacted[:q] + "?***REDACTED***"
	}
	return redacted
}
