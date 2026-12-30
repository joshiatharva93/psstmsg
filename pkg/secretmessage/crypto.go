package secretmessage

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// Stored Slack secrets are "v2:" + hex(nonce || AES-256-GCM ciphertext), with the key
// HKDF-SHA256(secret ID). The random secret ID lives only in the Slack button and is
// never stored.
const secretV2Prefix = "v2:"

var errDecrypt = errors.New("decryption failed")

func hash(s string) string {
	hashBytes := sha256.Sum256([]byte(s))
	return hex.EncodeToString(hashBytes[:])
}

// deriveKeyV2 derives a 256-bit AES key from the secret ID. The stored lookup key is
// SHA-256(secret ID); HKDF with its own label keeps the encryption key independent of it.
func deriveKeyV2(secretID string) ([]byte, error) {
	return hkdf.Key(sha256.New, []byte(secretID), nil, "psst slack secret v2 encrypt", 32)
}

func newGCM(key []byte) (cipher.AEAD, error) {
	c, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(c)
}

func decrypt(input string, secretID string) (string, error) {
	if input == "" {
		return "", fmt.Errorf("cannot decrypt empty string")
	}
	if secretID == "" {
		return "", fmt.Errorf("cannot decrypt with empty passphrase")
	}
	rest, ok := strings.CutPrefix(input, secretV2Prefix)
	if !ok {
		return "", errDecrypt
	}
	key, err := deriveKeyV2(secretID)
	if err != nil {
		return "", err
	}
	data, err := hex.DecodeString(rest)
	if err != nil {
		return "", err
	}
	gcm, err := newGCM(key)
	if err != nil {
		return "", err
	}
	if len(data) < gcm.NonceSize()+gcm.Overhead() {
		return "", errDecrypt
	}
	nonce, ciphertext := data[:gcm.NonceSize()], data[gcm.NonceSize():]
	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", err
	}
	if !utf8.Valid(plaintext) {
		return "", errDecrypt
	}
	return string(plaintext), nil
}

func encrypt(input string, secretID string) (string, error) {
	return encryptWithReader(rand.Reader, input, secretID)
}

// encryptWithReader always writes the v2 format; rr supplies the nonce (tests pass a
// fixed one).
func encryptWithReader(rr io.Reader, input string, secretID string) (string, error) {
	if input == "" {
		return "", fmt.Errorf("cannot encrypt empty string")
	}
	if secretID == "" {
		return "", fmt.Errorf("cannot encrypt with empty passphrase")
	}
	key, err := deriveKeyV2(secretID)
	if err != nil {
		return "", err
	}
	gcm, err := newGCM(key)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err = io.ReadFull(rr, nonce); err != nil {
		return "", err
	}
	return secretV2Prefix + hex.EncodeToString(gcm.Seal(nonce, nonce, []byte(input), nil)), nil
}
