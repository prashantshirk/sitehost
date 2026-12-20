package githubapp

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDetectProjectFrameworksAndLockfiles(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(t.TempDir(), "app.pem")
	os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{
		Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key),
	}), 0o600)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/app/installations/42/access_tokens":
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(map[string]any{
				"token": "ghs_test", "expires_at": time.Now().Add(time.Hour).Format(time.RFC3339),
			})
		case "/repos/u/react-app/contents":
			json.NewEncoder(w).Encode([]map[string]string{
				{"name": "pnpm-lock.yaml", "type": "file"},
				{"name": "package.json", "type": "file"},
			})
		case "/repos/u/react-app/contents/package.json":
			pkg := `{"dependencies":{"react":"^19.0.0"},"devDependencies":{"vite":"^6.0.0"}}`
			json.NewEncoder(w).Encode(map[string]string{
				"encoding": "base64",
				"content":  base64.StdEncoding.EncodeToString([]byte(pkg)),
			})
		case "/repos/u/astro-app/contents":
			json.NewEncoder(w).Encode([]map[string]string{
				{"name": "yarn.lock", "type": "file"},
				{"name": "package.json", "type": "file"},
			})
		case "/repos/u/astro-app/contents/package.json":
			pkg := `{"dependencies":{"astro":"^5.0.0"}}`
			json.NewEncoder(w).Encode(map[string]string{
				"encoding": "base64",
				"content":  base64.StdEncoding.EncodeToString([]byte(pkg)),
			})
		case "/repos/u/plain-app/contents":
			json.NewEncoder(w).Encode([]map[string]string{
				{"name": "index.html", "type": "file"},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := &Client{AppID: "1", PrivateKeyPath: keyPath, BaseURL: srv.URL}

	cfg, err := c.DetectProject(context.Background(), 42, 1, "u/react-app", "main", ".")
	if err != nil || !cfg.Detected || cfg.Framework != "react-vite" || cfg.PackageManager != "pnpm" || !cfg.SPAFallback {
		t.Fatalf("react-app got %+v err=%v", cfg, err)
	}

	cfg, err = c.DetectProject(context.Background(), 42, 2, "u/astro-app", "main", ".")
	if err != nil || !cfg.Detected || cfg.Framework != "astro" || cfg.PackageManager != "yarn" || cfg.SPAFallback {
		t.Fatalf("astro-app got %+v err=%v", cfg, err)
	}

	cfg, err = c.DetectProject(context.Background(), 42, 3, "u/plain-app", "main", ".")
	if err != nil || !cfg.Detected || cfg.Framework != "plain" || cfg.PackageManager != "npm" || cfg.SPAFallback {
		t.Fatalf("plain-app got %+v err=%v", cfg, err)
	}
}

func TestLatestCommitSHA(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(t.TempDir(), "app.pem")
	os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{
		Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key),
	}), 0o600)

	wantSHA := "0123456789abcdef0123456789abcdef01234567"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/app/installations/42/access_tokens":
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(map[string]any{
				"token": "ghs_test", "expires_at": time.Now().Add(time.Hour).Format(time.RFC3339),
			})
		case "/repos/u/app/commits/main":
			json.NewEncoder(w).Encode(map[string]string{
				"sha": "0123456789ABCDEF0123456789ABCDEF01234567",
			})
		case "/repos/u/app/commits/bad-sha":
			json.NewEncoder(w).Encode(map[string]string{"sha": "not-a-sha"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := &Client{AppID: "1", PrivateKeyPath: keyPath, BaseURL: srv.URL}

	got, err := c.LatestCommitSHA(context.Background(), 42, 1, "u/app", "main")
	if err != nil || got != wantSHA {
		t.Fatalf("got %q err=%v, want %q", got, err, wantSHA)
	}
	if _, err := c.LatestCommitSHA(context.Background(), 42, 1, "u/app", "missing"); err == nil {
		t.Fatal("expected error for missing branch")
	}
	if _, err := c.LatestCommitSHA(context.Background(), 42, 1, "u/app", "bad-sha"); err == nil {
		t.Fatal("expected error for invalid SHA")
	}
}
