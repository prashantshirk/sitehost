package githubapp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestVerifyWebhookOfficialVector(t *testing.T) {
	// GitHub Docs test vector.
	if !VerifyWebhook("It's a Secret to Everybody", []byte("Hello, World!"),
		"sha256=757107ea0eb2509fc211221cce984b8a37570b6d7586c22c46f4379c8b043e17") {
		t.Fatal("official vector rejected")
	}
	if VerifyWebhook("wrong", []byte("Hello, World!"),
		"sha256=757107ea0eb2509fc211221cce984b8a37570b6d7586c22c46f4379c8b043e17") {
		t.Fatal("wrong secret accepted")
	}
	if VerifyWebhook("", []byte("x"), "sha256=abc") {
		t.Fatal("empty secret accepted")
	}
}

func TestBuildDispatchDoesNotSend(t *testing.T) {
	req := BuildDispatch("owner/sitehost-builder", "build-and-publish.yml", "main",
		map[string]string{"deployment_id": "d1"})
	if !strings.Contains(req.URL, "/repos/owner/sitehost-builder/actions/workflows/build-and-publish.yml/dispatches") {
		t.Fatalf("url %s", req.URL)
	}
	if req.Body["ref"] != "main" {
		t.Fatal("ref missing")
	}
}

func TestDispatchAgainstMockServer(t *testing.T) {
	var gotAuth string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(204)
	}))
	defer srv.Close()
	client := &Client{BaseURL: srv.URL}
	req := BuildDispatch("owner/builder", "build-and-publish.yml", "main", map[string]string{"deployment_id": "x"})
	if err := client.Dispatch(context.Background(), "test-token", req); err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer test-token" || gotBody["ref"] != "main" {
		t.Fatalf("auth=%q body=%v", gotAuth, gotBody)
	}
}

func TestPushEventBranch(t *testing.T) {
	var e PushEvent
	json.Unmarshal([]byte(`{"ref":"refs/heads/main","after":"abc","repository":{"id":1,"full_name":"o/r"}}`), &e)
	if e.Branch() != "main" {
		t.Fatal(e.Branch())
	}
}
