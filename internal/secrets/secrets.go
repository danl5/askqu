// Package secrets encrypts per-source credentials at rest. The key comes
// from the KB_SECRET_KEY environment variable (base64, 32 bytes); when it is
// unset the cipher is disabled and storing source secrets is unavailable.
package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// Cipher is an AES-256-GCM envelope for source credential values.
type Cipher struct {
	key []byte
}

// FromEnv reads KB_SECRET_KEY. It returns (nil, nil) when the variable is
// unset or empty so callers can disable the feature cleanly, and an error
// when the value is present but not valid base64 of 32 bytes.
func FromEnv() (*Cipher, error) {
	raw := strings.TrimSpace(os.Getenv("KB_SECRET_KEY"))
	if raw == "" {
		return nil, nil
	}
	key, err := base64.StdEncoding.DecodeString(raw)
	if err != nil || len(key) != 32 {
		return nil, fmt.Errorf("KB_SECRET_KEY must be base64 of 32 bytes (openssl rand -base64 32)")
	}
	return &Cipher{key: key}, nil
}

// Encrypt returns nonce||ciphertext.
func (c *Cipher) Encrypt(plaintext string) ([]byte, error) {
	if c == nil {
		return nil, errors.New("source secrets are disabled: set KB_SECRET_KEY")
	}
	if strings.TrimSpace(plaintext) == "" {
		return nil, errors.New("secret value must not be empty")
	}
	gcm, err := cipher.NewGCM(mustAES(c.key))
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, []byte(plaintext), nil), nil
}

// Decrypt reverses Encrypt.
func (c *Cipher) Decrypt(blob []byte) (string, error) {
	if c == nil {
		return "", errors.New("source secrets are disabled: set KB_SECRET_KEY")
	}
	gcm, err := cipher.NewGCM(mustAES(c.key))
	if err != nil {
		return "", err
	}
	if len(blob) < gcm.NonceSize() {
		return "", errors.New("corrupt secret ciphertext")
	}
	plain, err := gcm.Open(nil, blob[:gcm.NonceSize()], blob[gcm.NonceSize():], nil)
	if err != nil {
		return "", fmt.Errorf("decrypt source secret: %w", err)
	}
	return string(plain), nil
}

func mustAES(key []byte) cipher.Block {
	block, err := aes.NewCipher(key)
	if err != nil {
		panic(err) // key length is validated in FromEnv
	}
	return block
}
