// Package secrets: AES-256-GCM encryption for stored env vars and log redaction.
package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"regexp"
	"strings"
)

type Box struct{ gcm cipher.AEAD }

// NewBox takes a base64-encoded 32-byte key. In local dev, if empty, a key is
// derived from fallback (never acceptable in production; config enforces that).
func NewBox(base64Key, fallback string) (*Box, error) {
	var key []byte
	if base64Key != "" {
		k, err := base64.StdEncoding.DecodeString(base64Key)
		if err != nil || len(k) != 32 {
			return nil, fmt.Errorf("ENV_ENCRYPTION_KEY must be base64-encoded 32 bytes")
		}
		key = k
	} else {
		h := sha256.Sum256([]byte("local-dev-env-key:" + fallback))
		key = h[:]
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Box{gcm: gcm}, nil
}

func (b *Box) Encrypt(plaintext string) (string, error) {
	nonce := make([]byte, b.gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	ct := b.gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(ct), nil
}

func (b *Box) Decrypt(encoded string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	if len(raw) < b.gcm.NonceSize() {
		return "", fmt.Errorf("ciphertext too short")
	}
	pt, err := b.gcm.Open(nil, raw[:b.gcm.NonceSize()], raw[b.gcm.NonceSize():], nil)
	if err != nil {
		return "", err
	}
	return string(pt), nil
}

var tokenPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(authorization:\s*bearer\s+)[A-Za-z0-9._\-]+`),
	regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{20,}\b`),
	regexp.MustCompile(`\beyJ[A-Za-z0-9_\-]+\.[A-Za-z0-9_\-]+\.[A-Za-z0-9_\-]+\b`),
	regexp.MustCompile(`(?i)((?:api[_-]?key|secret|password|token)\s*[:=]\s*)[^\s"']+`),
}

// Redact removes known secret values and token-shaped strings from log lines.
func Redact(s string, known ...string) string {
	for _, k := range known {
		if len(k) >= 12 {
			s = strings.ReplaceAll(s, k, "[REDACTED]")
		} else if len(k) >= 4 {
			// Short values: redact standalone occurrences only, so a value
			// like "production" does not mangle ordinary log prose, while
			// an echoed PIN still gets redacted.
			re := regexp.MustCompile(`(?<![A-Za-z0-9])` + regexp.QuoteMeta(k) + `(?![A-Za-z0-9])`)
			s = re.ReplaceAllString(s, "[REDACTED]")
		}
	}
	for _, re := range tokenPatterns {
		s = re.ReplaceAllString(s, "${1}[REDACTED]")
	}
	return s
}
