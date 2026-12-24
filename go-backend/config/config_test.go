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
