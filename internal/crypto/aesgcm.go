package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/pandanrain/chartrun/internal/contract"
)

const cipherPrefix = "v1:"

// AESGCMCipher implements contract.SecretCipher using AES-256-GCM.
type AESGCMCipher struct {
	aead cipher.AEAD
}

var _ contract.SecretCipher = (*AESGCMCipher)(nil)

// NewAESGCMCipher constructs a cipher from a 32-byte raw master key.
func NewAESGCMCipher(key []byte) (*AESGCMCipher, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("aes-256-gcm requires a 32-byte key, got %d bytes", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create aes cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create gcm: %w", err)
	}
	return &AESGCMCipher{aead: aead}, nil
}

// NewAESGCMCipherFromPassphrase derives a 32-byte key from a non-empty passphrase or hex/base64 key string.
func NewAESGCMCipherFromPassphrase(passphrase string) (*AESGCMCipher, error) {
	if strings.TrimSpace(passphrase) == "" {
		return nil, errors.New("master key passphrase must not be empty")
	}
	sum := sha256.Sum256([]byte(passphrase))
	return NewAESGCMCipher(sum[:])
}

// Encrypt encrypts plaintext and returns a versioned base64 string ("v1:<b64(nonce||ciphertext)>").
func (c *AESGCMCipher) Encrypt(plaintext []byte) (string, error) {
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("generate nonce: %w", err)
	}
	sealed := c.aead.Seal(nonce, nonce, plaintext, nil)
	return cipherPrefix + base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt decodes and decrypts a versioned AES-256-GCM ciphertext string.
func (c *AESGCMCipher) Decrypt(ciphertext string) ([]byte, error) {
	if ciphertext == "" {
		return nil, nil
	}
	if !strings.HasPrefix(ciphertext, cipherPrefix) {
		return nil, errors.New("unsupported ciphertext format: missing v1 prefix")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(ciphertext, cipherPrefix))
	if err != nil {
		return nil, fmt.Errorf("decode base64 ciphertext: %w", err)
	}
	nonceSize := c.aead.NonceSize()
	if len(raw) < nonceSize {
		return nil, errors.New("ciphertext too short")
	}
	nonce, payload := raw[:nonceSize], raw[nonceSize:]
	plaintext, err := c.aead.Open(nil, nonce, payload, nil)
	if err != nil {
		return nil, fmt.Errorf("decrypt ciphertext: %w", err)
	}
	return plaintext, nil
}

// EncryptMap serializes a secret key-value map as JSON and encrypts it.
func (c *AESGCMCipher) EncryptMap(secrets map[string]string) (string, error) {
	if len(secrets) == 0 {
		return "", nil
	}
	data, err := json.Marshal(secrets)
	if err != nil {
		return "", fmt.Errorf("marshal secrets map: %w", err)
	}
	return c.Encrypt(data)
}

// DecryptMap decrypts and deserializes an encrypted secret key-value map.
func (c *AESGCMCipher) DecryptMap(ciphertext string) (map[string]string, error) {
	if ciphertext == "" {
		return map[string]string{}, nil
	}
	plain, err := c.Decrypt(ciphertext)
	if err != nil {
		return nil, err
	}
	var out map[string]string
	if err := json.Unmarshal(plain, &out); err != nil {
		return nil, fmt.Errorf("unmarshal secrets map: %w", err)
	}
	if out == nil {
		out = map[string]string{}
	}
	return out, nil
}
