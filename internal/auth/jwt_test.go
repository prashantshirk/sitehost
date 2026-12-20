package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestDevTokenVerify(t *testing.T) {
	v := &Verifier{DevSecret: "dev-secret", AllowDev: true}
	tok, err := MintDevToken("dev-secret", "user-1", "a@example.com", "A", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := v.Verify(tok)
	if err != nil || claims.Subject != "user-1" || !claims.EmailVerified {
		t.Fatalf("claims=%+v err=%v", claims, err)
	}
	// Dev token rejected when AllowDev is false (production).
	prod := &Verifier{DevSecret: "dev-secret", AllowDev: false}
	if _, err := prod.Verify(tok); err == nil {
		t.Fatal("dev token accepted in production verifier")
	}
	// Forged signature rejected.
	parts := strings.Split(tok, ".")
	if _, err := v.Verify(parts[0] + "." + parts[1] + ".invalidsig"); err == nil {
		t.Fatal("forged token accepted")
	}
	// alg=none rejected.
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	if _, err := v.Verify(header + "." + parts[1] + "."); err == nil {
		t.Fatal("alg none accepted")
	}
}

func TestUserMetadataEmailVerifiedNotTrusted(t *testing.T) {
	// Token whose user_metadata claims email_verified=true must not verify.
	header, _ := json.Marshal(map[string]string{"alg": "HS256", "typ": "JWT"})
	payload, _ := json.Marshal(map[string]any{
		"sub": "u2", "email": "b@example.com", "aud": "authenticated",
		"iss": "sitehost-local-dev", "exp": time.Now().Add(time.Hour).Unix(),
		"user_metadata": map[string]any{"email_verified": true},
	})
	enc := base64.RawURLEncoding.EncodeToString
	signing := enc(header) + "." + enc(payload)
	mac := hmac.New(sha256.New, []byte("dev-secret"))
	mac.Write([]byte(signing))
	tok := signing + "." + enc(mac.Sum(nil))
	v := &Verifier{DevSecret: "dev-secret", AllowDev: true}
	claims, err := v.Verify(tok)
	if err != nil {
		t.Fatal(err)
	}
	if claims.EmailVerified {
		t.Fatal("user_metadata email_verified was trusted")
	}
}
