package auth

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// JWKS integration: local RSA key served as a Supabase-shaped JWKS document,
// RS256 token signed with it verifies; wrong key and expired token reject.
func TestJWKSRS256Verify(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	eBytes := make([]byte, 8)
	binary.BigEndian.PutUint64(eBytes, uint64(key.PublicKey.E))
	jwks := map[string]any{"keys": []map[string]any{{
		"kty": "RSA", "kid": "test-key-1", "alg": "RS256", "use": "sig",
		"n": base64.RawURLEncoding.EncodeToString(key.PublicKey.N.Bytes()),
		"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.PublicKey.E)).Bytes()),
	}}}
	_ = eBytes
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/auth/v1/.well-known/jwks.json" {
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(jwks)
	}))
	defer srv.Close()

	sign := func(k *rsa.PrivateKey, exp int64) string {
		header, _ := json.Marshal(map[string]any{"alg": "RS256", "kid": "test-key-1", "typ": "JWT"})
		payload, _ := json.Marshal(map[string]any{
			"sub": "user-123", "email": "a@example.com", "aud": "authenticated",
			"iss": srv.URL + "/auth/v1", "exp": exp,
			"app_metadata": map[string]any{"email_verified": true},
		})
		input := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload)
		digest := sha256.Sum256([]byte(input))
		sig, err := rsa.SignPKCS1v15(rand.Reader, k, crypto.SHA256, digest[:])
		if err != nil {
			t.Fatal(err)
		}
		return input + "." + base64.RawURLEncoding.EncodeToString(sig)
	}

	v := &Verifier{SupabaseURL: srv.URL}
	claims, err := v.Verify(sign(key, time.Now().Add(time.Hour).Unix()))
	if err != nil {
		t.Fatalf("valid JWKS token rejected: %v", err)
	}
	if claims.Subject != "user-123" || !claims.EmailVerified {
		t.Fatalf("claims = %+v", claims)
	}
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	if _, err := v.Verify(sign(other, time.Now().Add(time.Hour).Unix())); err == nil {
		t.Fatal("wrong-key token accepted")
	}
	if _, err := v.Verify(sign(key, time.Now().Add(-time.Hour).Unix())); err == nil {
		t.Fatal("expired token accepted")
	}
}
