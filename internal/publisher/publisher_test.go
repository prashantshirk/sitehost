package publisher

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/prashantshirk/sitehost/internal/domain"
	"github.com/prashantshirk/sitehost/internal/pubtoken"
)

const testKey = "test-hmac-key-0123456789abcdef"

func publish(t *testing.T, srv *httptest.Server, slug, deploymentID, html string, spa bool) int {
	t.Helper()
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	w, _ := zw.Create("index.html")
	w.Write([]byte(html))
	w, _ = zw.Create("404.html")
	w.Write([]byte("<h1>custom 404</h1>"))
	zw.Close()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, _ := mw.CreateFormFile("file", "site.zip")
	part.Write(zipBuf.Bytes())
	if spa {
		mw.WriteField("spaFallback", "true")
	}
	mw.Close()
	token, _ := pubtoken.Mint(testKey, pubtoken.Claims{Action: "publish", Slug: slug, DeploymentID: deploymentID}, 5*time.Minute)
	req, _ := http.NewRequest("POST", srv.URL+"/publish", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-Publish-Token", token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

func serve(t *testing.T, srv *httptest.Server, host, path string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest("GET", srv.URL+path, nil)
	req.Host = host
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

func TestRetentionSPAAndCustom404(t *testing.T) {
	root := t.TempDir()
	svc, err := New(root, "localhost", testKey, nil)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	defer srv.Close()

	ids := []string{}
	for i := 0; i < 5; i++ {
		id := domain.NewID()
		ids = append(ids, id)
		if code := publish(t, srv, "demo", id, fmt.Sprintf("<h1>v%d</h1>", i), true); code != 200 {
			t.Fatalf("publish %d code %d", i, code)
		}
	}
	// Retention: at most 3 releases retained (active is newest here).
	entries, _ := os.ReadDir(filepath.Join(root, "sites", "demo", "releases"))
	if len(entries) > 3 {
		t.Fatalf("retained %d releases, want <=3", len(entries))
	}
	// Replay of an already-published deployment is rejected.
	if code := publish(t, srv, "demo", ids[4], "<h1>replay</h1>", true); code != 409 {
		t.Fatalf("replay code %d, want 409", code)
	}
	// SPA fallback for extensionless route, custom 404 for missing file.
	if code, body := serve(t, srv, "demo.localhost", "/app/route"); code != 200 || !strings.Contains(body, "v4") {
		t.Fatalf("spa fallback code=%d body=%q", code, body)
	}
	if code, body := serve(t, srv, "demo.localhost", "/missing.png"); code != 404 || !strings.Contains(body, "custom 404") {
		t.Fatalf("custom 404 code=%d body=%q", code, body)
	}
	// Unknown host never exposes the site.
	if code, _ := serve(t, srv, "other.localhost", "/"); code != 404 {
		t.Fatalf("unknown host code %d", code)
	}
	// Wrong-action token cannot publish.
	token, _ := pubtoken.Mint(testKey, pubtoken.Claims{Action: "pause", Slug: "demo", DeploymentID: domain.NewID()}, time.Minute)
	req, _ := http.NewRequest("POST", srv.URL+"/publish", strings.NewReader(""))
	req.Header.Set("X-Publish-Token", token)
	resp, _ := http.DefaultClient.Do(req)
	resp.Body.Close()
	if resp.StatusCode != 403 {
		t.Fatalf("wrong action code %d, want 403", resp.StatusCode)
	}
}

func TestBandwidthMeasuredAndAdminOnly(t *testing.T) {
	root := t.TempDir()
	svc, err := New(root, "localhost", testKey, nil)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	defer srv.Close()
	if code := publish(t, srv, "demo", domain.NewID(), "<h1>hello bandwidth</h1>", true); code != 200 {
		t.Fatalf("publish = %d", code)
	}
	for i := 0; i < 3; i++ {
		if code, _ := serve(t, srv, "demo.localhost", "/"); code != 200 {
			t.Fatalf("serve = %d", code)
		}
	}
	resp, err := http.Get(srv.URL + "/bandwidth")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatalf("unauth bandwidth = %d", resp.StatusCode)
	}
	token, _ := pubtoken.Mint(testKey, pubtoken.Claims{Action: "admin"}, time.Minute)
	req, _ := http.NewRequest("GET", srv.URL+"/bandwidth", nil)
	req.Header.Set("X-Publish-Token", token)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		BandwidthBytesBySlug map[string]int64 `json:"bandwidthBytesBySlug"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out.BandwidthBytesBySlug["demo"] < int64(3*len("<h1>hello bandwidth</h1>")) {
		t.Fatalf("bandwidth = %v", out.BandwidthBytesBySlug)
	}
}
