package utils

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"io"
	"os"
)

// encryptionKey is loaded once at startup from ENCRYPTION_KEY env var.
// No hardcoded fallback — the app fails to start if the key is missing.
var encryptionKey []byte

// InitEncryptionKey loads the encryption key from the environment.
// Must be called before any EncryptAES/DecryptAES operation.
func InitEncryptionKey() error {
	keyStr := os.Getenv("ENCRYPTION_KEY")
	if keyStr == "" {
		return errors.New("ENCRYPTION_KEY environment variable is required — no hardcoded fallback allowed")
	}
	if len(keyStr) < 32 {
		return errors.New("ENCRYPTION_KEY must be at least 32 characters")
	}
	encryptionKey = []byte(keyStr)[:32]
	return nil
}

// getKey returns the initialized encryption key.
func getKey() ([]byte, error) {
	if len(encryptionKey) == 0 {
		return nil, errors.New("encryption key not initialized — call InitEncryptionKey first")
	}
	return encryptionKey, nil
}

// EncryptAES encrypts data using AES-256-GCM with a random nonce.
// The nonce is prepended to the ciphertext for storage/transmission.
// Authentication tag is automatically appended by GCM.
func EncryptAES(data []byte) ([]byte, error) {
	key, err := getKey()
	if err != nil {
		return nil, err
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err = io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}

	return gcm.Seal(nonce, nonce, data, nil), nil
}

func DecryptAES(data []byte) ([]byte, error) {
	key, err := getKey()
	if err != nil {
		return nil, err
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	nonceSize := gcm.NonceSize()
	if len(data) < nonceSize {
		return nil, errors.New("ciphertext too short")
	}

	nonce, ciphertext := data[:nonceSize], data[nonceSize:]
	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, errors.New("decryption failed — authentication tag mismatch or wrong key")
	}
	return plaintext, nil
}
