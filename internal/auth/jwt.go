// Package auth verifies Supabase Auth JWTs (asymmetric JWKS RS256/ES256, the
// default for new Supabase projects, plus legacy HS256) and local dev tokens.
// Dev tokens are only minted/accepted when PLATFORM_ENV=local.
package auth

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"
)

type Claims struct {
	Subject       string
	Email         string
	Name          string
	Role          string // platform role hint; profile row is authoritative
	EmailVerified bool
	Issuer        string
	Audience      string
	Raw           map[string]any
}

var ErrInvalidToken = errors.New("invalid token")

type Verifier struct {
	SupabaseURL   string
	HS256Secret   string // legacy Supabase JWT secret and/or dev secret
	AllowDev      bool
	DevSecret     string
	HTTPClient    *http.Client
	mu            sync.Mutex
	jwksCache     map[string]crypto.PublicKey
	jwksFetchedAt time.Time
}

func b64decode(s string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(s)
}

func parseParts(token string) (header, payload map[string]any, signingInput string, sig []byte, err error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, nil, "", nil, ErrInvalidToken
	}
	hb, err := b64decode(parts[0])
	if err != nil {
		return nil, nil, "", nil, ErrInvalidToken
	}
	pb, err := b64decode(parts[1])
	if err != nil {
		return nil, nil, "", nil, ErrInvalidToken
	}
	sig, err = b64decode(parts[2])
	if err != nil {
		return nil, nil, "", nil, ErrInvalidToken
	}
	if json.Unmarshal(hb, &header) != nil || json.Unmarshal(pb, &payload) != nil {
		return nil, nil, "", nil, ErrInvalidToken
	}
	return header, payload, parts[0] + "." + parts[1], sig, nil
}

func (v *Verifier) Verify(token string) (*Claims, error) {
	header, payload, input, sig, err := parseParts(token)
	if err != nil {
		return nil, err
	}
	alg, _ := header["alg"].(string)
	switch alg {
	case "HS256":
		// Try dev secret first (local only), then legacy Supabase secret.
		secrets := []string{}
		if v.AllowDev && v.DevSecret != "" {
			secrets = append(secrets, v.DevSecret)
		}
		if v.HS256Secret != "" {
			secrets = append(secrets, v.HS256Secret)
		}
		ok := false
		for _, s := range secrets {
			mac := hmac.New(sha256.New, []byte(s))
			mac.Write([]byte(input))
			if hmac.Equal(mac.Sum(nil), sig) {
				ok = true
				break
			}
		}
		if !ok {
			return nil, ErrInvalidToken
		}
	case "RS256", "ES256":
		if v.SupabaseURL == "" {
			return nil, ErrInvalidToken
		}
		kid, _ := header["kid"].(string)
		key, err := v.jwksKey(kid)
		if err != nil {
			return nil, err
		}
		digest := sha256.Sum256([]byte(input))
		switch k := key.(type) {
		case *rsa.PublicKey:
			if alg != "RS256" || rsa.VerifyPKCS1v15(k, crypto.SHA256, digest[:], sig) != nil {
				return nil, ErrInvalidToken
			}
		case *ecdsa.PublicKey:
			if alg != "ES256" || len(sig) != 64 {
				return nil, ErrInvalidToken
			}
			r := new(big.Int).SetBytes(sig[:32])
			s := new(big.Int).SetBytes(sig[32:])
			if !ecdsa.Verify(k, digest[:], r, s) {
				return nil, ErrInvalidToken
			}
		default:
			return nil, ErrInvalidToken
		}
	default:
		return nil, ErrInvalidToken
	}

	now := time.Now().Unix()
	exp, hasExp := payload["exp"].(float64)
	if !hasExp || now > int64(exp) {
		return nil, ErrInvalidToken
	}
	if aud, _ := payload["aud"].(string); aud != "" && aud != "authenticated" {
		return nil, ErrInvalidToken
	}
	if nbf, ok := payload["nbf"].(float64); ok && now < int64(nbf)-60 {
		return nil, ErrInvalidToken
	}
	iss, _ := payload["iss"].(string)
	if v.SupabaseURL != "" && alg != "HS256" {
		if iss != v.SupabaseURL+"/auth/v1" {
			return nil, ErrInvalidToken
		}
	}
	c := &Claims{Issuer: iss, Raw: payload}
	c.Subject, _ = payload["sub"].(string)
	c.Email, _ = payload["email"].(string)
	if aud, ok := payload["aud"].(string); ok {
		c.Audience = aud
	}
	if um, ok := payload["user_metadata"].(map[string]any); ok {
		c.Name, _ = um["full_name"].(string)
		if c.Name == "" {
			c.Name, _ = um["name"].(string)
		}
		// NOTE: user_metadata is user-controllable; never trust
		// email_verified from it. Trusted sources only below.
	}
	if am, ok := payload["app_metadata"].(map[string]any); ok {
		if ev, ok := am["email_verified"].(bool); ok && ev {
			c.EmailVerified = true
		}
	}
	if _, ok := payload["email_confirmed_at"]; ok {
		c.EmailVerified = true
	}
	if c.Subject == "" {
		return nil, ErrInvalidToken
	}
	return c, nil
}

type jwk struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	N   string `json:"n"`
	E   string `json:"e"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

func (v *Verifier) jwksKey(kid string) (crypto.PublicKey, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.jwksCache != nil && time.Since(v.jwksFetchedAt) < 10*time.Minute {
		if k, ok := v.jwksCache[kid]; ok {
			return k, nil
		}
		// Unknown kid: throttle refetch to once a minute (DoS guard).
		if time.Since(v.jwksFetchedAt) < time.Minute {
			return nil, ErrInvalidToken
		}
	}
	client := v.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	url := v.SupabaseURL + "/auth/v1/.well-known/jwks.json"
	resp, err := client.Get(url)
	if err != nil {
		return nil, fmt.Errorf("fetch JWKS: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch JWKS: status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var set struct {
		Keys []jwk `json:"keys"`
	}
	if err := json.Unmarshal(body, &set); err != nil {
		return nil, err
	}
	cache := map[string]crypto.PublicKey{}
	for _, k := range set.Keys {
		switch k.Kty {
		case "RSA":
			nb, err1 := b64decode(k.N)
			eb, err2 := b64decode(k.E)
			if err1 != nil || err2 != nil {
				continue
			}
			e := 0
			for _, b := range eb {
				e = e<<8 | int(b)
			}
			cache[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(nb), E: e}
		case "EC":
			xb, err1 := b64decode(k.X)
			yb, err2 := b64decode(k.Y)
			if err1 != nil || err2 != nil || k.Crv != "P-256" {
				continue
			}
			cache[k.Kid] = &ecdsa.PublicKey{Curve: elliptic.P256(), X: new(big.Int).SetBytes(xb), Y: new(big.Int).SetBytes(yb)}
		}
	}
	v.jwksCache = cache
	v.jwksFetchedAt = time.Now()
	key, ok := cache[kid]
	if !ok {
		return nil, ErrInvalidToken
	}
	return key, nil
}

// MintDevToken issues a local-only HS256 token. Callers must gate on PLATFORM_ENV=local.
func MintDevToken(secret, subject, email, name string, ttl time.Duration) (string, error) {
	header := map[string]any{"alg": "HS256", "typ": "JWT"}
	payload := map[string]any{
		"sub": subject, "email": email, "aud": "authenticated",
		"iss": "sitehost-local-dev",
		"exp": time.Now().Add(ttl).Unix(), "iat": time.Now().Unix(),
		"user_metadata": map[string]any{"full_name": name},
		"app_metadata":  map[string]any{"email_verified": true},
	}
	hb, _ := json.Marshal(header)
	pb, _ := json.Marshal(payload)
	input := base64.RawURLEncoding.EncodeToString(hb) + "." + base64.RawURLEncoding.EncodeToString(pb)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(input))
	return input + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}

const DefaultGithubOIDCIssuer = "https://token.actions.githubusercontent.com"

// VerifyOIDC verifies a GitHub Actions OIDC token against GitHub's JWKS and
// returns its claims. Used so the builder workflow needs no stored platform secret.
func VerifyOIDC(token, audience, expectedRepo, issuer string, client *http.Client) (map[string]any, error) {
	if issuer == "" {
		issuer = DefaultGithubOIDCIssuer
	}
	// Reuse JWKS machinery with a different issuer shape: fetch directly.
	header, payload, input, sig, err := parseParts(token)
	if err != nil {
		return nil, err
	}
	if header["alg"] != "RS256" {
		return nil, ErrInvalidToken
	}
	kid, _ := header["kid"].(string)
	// GitHub JWKS lives at /.well-known/jwks (not /auth/v1/...), so fetch manually.
	key, err := fetchGithubKey(kid, issuer, client)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256([]byte(input))
	rsaKey, ok := key.(*rsa.PublicKey)
	if !ok || rsa.VerifyPKCS1v15(rsaKey, crypto.SHA256, digest[:], sig) != nil {
		return nil, ErrInvalidToken
	}
	if payload["iss"] != issuer {
		return nil, ErrInvalidToken
	}
	if aud, _ := payload["aud"].(string); audience != "" && aud != audience {
		return nil, ErrInvalidToken
	}
	if expectedRepo != "" && payload["repository"] != expectedRepo {
		return nil, ErrInvalidToken
	}
	if exp, ok := payload["exp"].(float64); ok && time.Now().Unix() > int64(exp) {
		return nil, ErrInvalidToken
	}
	return payload, nil
}

var (
	ghMu     sync.Mutex
	ghCache  map[string]crypto.PublicKey
	ghAt     time.Time
	ghIssuer string
)

func fetchGithubKey(kid, issuer string, client *http.Client) (crypto.PublicKey, error) {
	ghMu.Lock()
	defer ghMu.Unlock()
	if ghCache != nil && ghIssuer == issuer && time.Since(ghAt) < 10*time.Minute {
		if k, ok := ghCache[kid]; ok {
			return k, nil
		}
		if time.Since(ghAt) < time.Minute {
			return nil, ErrInvalidToken // unknown kid: throttle refetch
		}
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := client.Get(issuer + "/.well-known/jwks")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var set struct {
		Keys []jwk `json:"keys"`
	}
	if err := json.Unmarshal(body, &set); err != nil {
		return nil, err
	}
	cache := map[string]crypto.PublicKey{}
	for _, k := range set.Keys {
		if k.Kty != "RSA" {
			continue
		}
		nb, e1 := b64decode(k.N)
		eb, e2 := b64decode(k.E)
		if e1 != nil || e2 != nil {
			continue
		}
		e := 0
		for _, b := range eb {
			e = e<<8 | int(b)
		}
		cache[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(nb), E: e}
	}
	ghCache, ghAt, ghIssuer = cache, time.Now(), issuer
	key, ok := cache[kid]
	if !ok {
		return nil, ErrInvalidToken
	}
	return key, nil
}

var _ = rand.Reader
