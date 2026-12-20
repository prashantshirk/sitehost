// Package pubtoken mints/verifies short-lived HMAC deployment tokens.
// A token binds one action to one deployment + project slug and expires quickly,
// so a leaked build log cannot publish to another project or replay later.
package pubtoken

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

type Claims struct {
	Action       string `json:"act"` // publish|rollback|pause|resume|delete|artifact|source|complete|admin
	DeploymentID string `json:"dep,omitempty"`
	Slug         string `json:"slug,omitempty"`
	OutputSHA256 string `json:"sha,omitempty"`
	Nonce        string `json:"nonce"`
	ExpiresAt    int64  `json:"exp"`
	IssuedAt     int64  `json:"iat"`
}

var ErrInvalid = errors.New("invalid token")

func Mint(key string, c Claims, ttl time.Duration) (string, error) {
	now := time.Now()
	c.IssuedAt = now.Unix()
	c.ExpiresAt = now.Add(ttl).Unix()
	if c.Nonce == "" {
		b := make([]byte, 12)
		if _, err := rand.Read(b); err != nil {
			return "", err
		}
		c.Nonce = hex.EncodeToString(b)
	}
	payload, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	enc := base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(enc))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return enc + "." + sig, nil
}

func Verify(key, token string) (*Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return nil, ErrInvalid
	}
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(parts[0]))
	expected := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(expected), []byte(parts[1])) {
		return nil, ErrInvalid
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, ErrInvalid
	}
	var c Claims
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, ErrInvalid
	}
	if time.Now().Unix() > c.ExpiresAt {
		return nil, ErrInvalid
	}
	return &c, nil
}
