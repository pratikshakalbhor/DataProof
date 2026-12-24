package utils

import (
	"os"
	"testing"
)

func TestEncryptDecryptRoundTrip(t *testing.T) {
	// Set a test encryption key
	os.Setenv("ENCRYPTION_KEY", "01234567890123456789012345678901")
	_ = InitEncryptionKey()

	original := []byte("This is a secret document content for testing AES-256-GCM encryption.")

	encrypted, err := EncryptAES(original)
	if err != nil {
		t.Fatalf("EncryptAES failed: %v", err)
	}

	if len(encrypted) == 0 {
		t.Error("Encrypted data should not be empty")
	}

	// Encrypted data should include nonce prefix (12 bytes for GCM)
	if len(encrypted) <= 12 {
		t.Error("Encrypted data should include nonce prefix")
	}

	decrypted, err := DecryptAES(encrypted)
	if err != nil {
		t.Fatalf("DecryptAES failed: %v", err)
	}

	if string(decrypted) != string(original) {
		t.Error("Decrypted data does not match original")
	}
}

func TestEncryptSameDataDifferentCiphertext(t *testing.T) {
	os.Setenv("ENCRYPTION_KEY", "01234567890123456789012345678901")
	_ = InitEncryptionKey()

	original := []byte("Same plaintext")

	enc1, err := EncryptAES(original)
	if err != nil {
		t.Fatalf("EncryptAES failed: %v", err)
	}

	enc2, err := EncryptAES(original)
	if err != nil {
		t.Fatalf("EncryptAES failed: %v", err)
	}

	if string(enc1) == string(enc2) {
		t.Error("Same plaintext should produce different ciphertext due to random nonce")
	}
}

func TestDecryptTamperedData(t *testing.T) {
	os.Setenv("ENCRYPTION_KEY", "01234567890123456789012345678901")
	_ = InitEncryptionKey()

	original := []byte("Tamper me if you can")

	encrypted, err := EncryptAES(original)
	if err != nil {
		t.Fatalf("EncryptAES failed: %v", err)
	}

	// Tamper with the last byte (authentication tag area)
	encrypted[len(encrypted)-1] ^= 0xFF

	_, err = DecryptAES(encrypted)
	if err == nil {
		t.Error("Expected decryption to fail on tampered data")
	}
}

func TestDecryptWrongKey(t *testing.T) {
	os.Setenv("ENCRYPTION_KEY", "01234567890123456789012345678901")
	_ = InitEncryptionKey()

	original := []byte("Secret data")
	encrypted, err := EncryptAES(original)
	if err != nil {
		t.Fatalf("EncryptAES failed: %v", err)
	}

	// Try decrypting with a different key
	os.Setenv("ENCRYPTION_KEY", "abcdefghijklmnopqrstuvwxyz012345")
	_ = InitEncryptionKey()

	_, err = DecryptAES(encrypted)
	if err == nil {
		t.Error("Expected decryption to fail with wrong key")
	}
}

func TestEncryptionKeyNotInitialized(t *testing.T) {
	// Reset the key
	encryptionKey = nil

	_, err := EncryptAES([]byte("test"))
	if err == nil {
		t.Error("Expected error when encryption key not initialized")
	}

	_, err = DecryptAES([]byte("test"))
	if err == nil {
		t.Error("Expected error when encryption key not initialized")
	}
}
