package config

import (
	"os"
	"testing"
)

func TestLoadMissingDatabaseURL(t *testing.T) {
	// When DATABASE_URL is missing, defaults from individual components are used.
	// Load() should succeed with default values.
	os.Unsetenv("DATABASE_URL")
	os.Unsetenv("DB_HOST")
	os.Unsetenv("DB_PORT")
	os.Unsetenv("DB_USER")
	os.Unsetenv("DB_PASSWORD")
	os.Unsetenv("DB_NAME")
	os.Unsetenv("DB_SSLMODE")
	os.Setenv("ENCRYPTION_KEY", "01234567890123456789012345678901")
	os.Setenv("JWT_SECRET", "01234567890123456789012345678901")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Expected success when DATABASE_URL is missing (defaults used), got: %v", err)
	}
	if cfg.DATABASEURL == "" {
		t.Error("Expected DATABASEURL to be built from defaults")
	}
}

func TestLoadMissingEncryptionKey(t *testing.T) {
	os.Setenv("DATABASE_URL", "postgres://user:pass@localhost:5432/test")
	os.Unsetenv("ENCRYPTION_KEY")

	_, err := Load()
	if err == nil {
		t.Error("Expected error when ENCRYPTION_KEY is missing")
	}
}

func TestLoadShortEncryptionKey(t *testing.T) {
	os.Setenv("DATABASE_URL", "postgres://user:pass@localhost:5432/test")
	os.Setenv("ENCRYPTION_KEY", "short")

	_, err := Load()
	if err == nil {
		t.Error("Expected error when ENCRYPTION_KEY is too short")
	}
}

func TestLoadSuccess(t *testing.T) {
	os.Setenv("DATABASE_URL", "postgres://user:pass@localhost:5432/test")
	os.Setenv("ENCRYPTION_KEY", "01234567890123456789012345678901")
	os.Setenv("JWT_SECRET", "01234567890123456789012345678901")
	os.Setenv("PORT", "5000")
	os.Setenv("ENV", "development")
	os.Setenv("CORS_ORIGIN", "http://localhost:3000")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}

	if cfg.Port != "5000" {
		t.Errorf("Expected port 5000, got %s", cfg.Port)
	}
	if len(cfg.EncryptionKey) != 32 {
		t.Errorf("Expected 32-byte encryption key, got %d", len(cfg.EncryptionKey))
	}
	if !cfg.IsLocal() {
		t.Error("Expected IsLocal() to be true in development")
	}
	if cfg.DATABASEURL != "postgres://user:pass@localhost:5432/test" {
		t.Errorf("Expected DATABASE_URL, got %s", cfg.DATABASEURL)
	}
}

func TestValidateMissingDatabase(t *testing.T) {
	cfg := &Config{
		EncryptionKey: []byte("01234567890123456789012345678901"),
		CORSOrigin:    "http://localhost:3000",
	}
	err := cfg.Validate()
	if err == nil {
		t.Error("Expected error when DATABASE_URL is missing")
	}
}

func TestRedactedConfig(t *testing.T) {
	cfg := &Config{
		Port:          "5000",
		EncryptionKey: []byte("secret-key-01234567890123456789012345"),
		JWTSecret:     []byte("secret-jwt-01234567890123456789012345"),
	}
	redacted := cfg.Redacted()
	if redacted["encryption_key"] != "***REDACTED***" {
		t.Error("Expected encryption key to be redacted")
	}
}

func TestValidateBlockchainNetworkMismatch(t *testing.T) {
	base := func() *Config {
		return &Config{
			DATABASEURL:   "postgres://user:pass@localhost:5432/test",
			EncryptionKey: []byte("01234567890123456789012345678901"),
			JWTSecret:     []byte("01234567890123456789012345678901"),
			CORSOrigin:    "http://localhost:3000",
			localEnv:      true,
		}
	}

	c1 := base()
	c1.ChainID = 11155111
	c1.RPCURL = "http://localhost:8545"
	if err := c1.Validate(); err == nil {
		t.Error("Expected error when Sepolia ChainID uses localhost RPC")
	}

	c2 := base()
	c2.ChainID = 11155111
	c2.RPCURL = "https://ethereum-sepolia-rpc.publicnode.com"
	c2.CryptoVaultAddress = "0xe7f1725E7734CE288F8367e1Bb143E90bb3F0512"
	if err := c2.Validate(); err == nil {
		t.Error("Expected error when Sepolia ChainID uses Hardhat CryptoVault address")
	}

	c3 := base()
	c3.ChainID = 11155111
	c3.RPCURL = "https://ethereum-sepolia-rpc.publicnode.com"
	c3.CryptoVaultAddress = "0xB2882DB1A3eDe3342D277A6E3399afDE83150075"
	if err := c3.Validate(); err != nil {
		t.Fatalf("Expected valid Sepolia config to pass, got: %v", err)
	}
}

func TestValidateDatabaseEnvironmentIsolation(t *testing.T) {
	cLocalNeon := &Config{
		DATABASEURL:   "postgres://user:pass@ep-test.neon.tech/neondb?sslmode=require",
		EncryptionKey: []byte("01234567890123456789012345678901"),
		JWTSecret:     []byte("01234567890123456789012345678901"),
		CORSOrigin:    "http://localhost:3000",
		localEnv:      true,
	}
	if err := cLocalNeon.Validate(); err == nil {
		t.Error("Expected error when local dev connects to Neon database")
	}

	cProdLocal := &Config{
		DATABASEURL:   "postgres://dataproof:pass@127.0.0.1:5433/dataproof_dev?sslmode=disable",
		EncryptionKey: []byte("01234567890123456789012345678901"),
		JWTSecret:     []byte("01234567890123456789012345678901"),
		CORSOrigin:    "https://dataproof.example.com",
		localEnv:      false,
	}
	if err := cProdLocal.Validate(); err == nil {
		t.Error("Expected error when production mode uses local database")
	}
}
