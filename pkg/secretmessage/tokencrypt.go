package secretmessage

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

// Workspace bot tokens are encrypted at rest with AES-256-GCM under a server key
// (TOKEN_ENCRYPTION_KEY). Stored form: "v1:" + base64(nonce || ciphertext). The team
// ID is bound as additional data, so a ciphertext can't be moved to another team.
const tokenCipherPrefix = "v1:"

// ParseTokenKey decodes a base64 TOKEN_ENCRYPTION_KEY, which must be 32 bytes.
func ParseTokenKey(s string) ([]byte, error) {
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil {
		return nil, fmt.Errorf("token key is not valid base64: %w", err)
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("token key must be 32 bytes, got %d", len(key))
	}
	return key, nil
}

func newTokenAEAD(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("token key must be 32 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func sealToken(aead cipher.AEAD, teamID, token string) (string, error) {
	if token == "" {
		return "", errors.New("cannot encrypt empty token")
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	out := aead.Seal(nonce, nonce, []byte(token), []byte(teamID))
	return tokenCipherPrefix + base64.StdEncoding.EncodeToString(out), nil
}

// openToken decrypts a stored token. legacy is true when the stored value predates
// encryption (plaintext), in which case it is returned as is.
func openToken(aead cipher.AEAD, teamID, stored string) (token string, legacy bool, err error) {
	if !strings.HasPrefix(stored, tokenCipherPrefix) {
		return stored, stored != "", nil
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, tokenCipherPrefix))
	if err != nil {
		return "", false, fmt.Errorf("decoding stored token: %w", err)
	}
	ns := aead.NonceSize()
	if len(raw) < ns {
		return "", false, errors.New("stored token too short")
	}
	pt, err := aead.Open(nil, raw[:ns], raw[ns:], []byte(teamID))
	if err != nil {
		return "", false, fmt.Errorf("decrypting stored token: %w", err)
	}
	return string(pt), false, nil
}
