package githubapp

// GH-01: installation tokens are scoped to named repositories with
// read-only permissions. Verified against a mock GitHub API capture.

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallationTokenScopedToReposReadOnly(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(t.TempDir(), "app.pem")
	pemBytes := pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(key),
	})
	if err := os.WriteFile(keyPath, pemBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	var gotPath, gotAuth string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		json.Unmarshal(raw, &gotBody)
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(map[string]any{
			"token": "ghs_scoped_token", "expires_at": "2026-12-19T22:00:00Z",
		})
	}))
	defer srv.Close()

	client := &Client{AppID: "12345", PrivateKeyPath: keyPath, BaseURL: srv.URL}
	token, _, err := client.InstallationToken(context.Background(), 42, []int64{1001, 1002})
	if err != nil {
		t.Fatal(err)
	}
	if token != "ghs_scoped_token" {
		t.Fatalf("token = %q", token)
	}
	if gotPath != "/app/installations/42/access_tokens" {
		t.Fatalf("path = %s", gotPath)
	}
	if !strings.HasPrefix(gotAuth, "Bearer ") || len(strings.Split(gotAuth, ".")) != 3 {
		t.Fatalf("auth is not an App JWT: %q", gotAuth)
	}
	repoIDs, ok := gotBody["repository_ids"].([]any)
	if !ok || len(repoIDs) != 2 || repoIDs[0] != float64(1001) || repoIDs[1] != float64(1002) {
		t.Fatalf("repository_ids = %v", gotBody["repository_ids"])
	}
	perms, ok := gotBody["permissions"].(map[string]any)
	if !ok {
		t.Fatalf("permissions = %v", gotBody["permissions"])
	}
	if perms["contents"] != "read" {
		t.Fatalf("contents permission = %v, want read", perms["contents"])
	}
	for name, level := range perms {
		if level != "read" {
			t.Fatalf("permission %s = %v, want read-only", name, level)
		}
	}
	if len(gotBody) != 2 {
		t.Fatalf("unexpected token request fields: %v", gotBody)
	}
}
