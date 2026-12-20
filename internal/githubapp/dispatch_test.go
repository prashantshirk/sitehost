package githubapp

// Spec section 11: workflow dispatch request construction, verified against
// a mock server only — nothing is ever dispatched to real GitHub.

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDispatchRequestConstructionFull(t *testing.T) {
	inputs := map[string]string{
		"deployment_id":        "dep-123",
		"project_slug":         "my-site",
		"source_type":          "github",
		"framework":            "react-vite",
		"root_dir":             "apps/web",
		"package_manager":      "pnpm",
		"node_version":         "22",
		"repository_full_name": "owner/repo",
		"commit_sha":           "abc123",
		"installation_id":      "42",
	}
	req := BuildDispatch("owner/sitehost-builder", "build-and-publish.yml", "main", inputs)
	wantURL := "https://api.github.com/repos/owner/sitehost-builder/actions/workflows/build-and-publish.yml/dispatches"
	if req.URL != wantURL {
		t.Fatalf("url = %s, want %s", req.URL, wantURL)
	}
	if req.Body["ref"] != "main" {
		t.Fatalf("ref = %v", req.Body["ref"])
	}
	gotInputs, ok := req.Body["inputs"].(map[string]string)
	if !ok {
		t.Fatalf("inputs type %T", req.Body["inputs"])
	}
	for k, v := range inputs {
		if gotInputs[k] != v {
			t.Errorf("input %s = %q, want %q", k, gotInputs[k], v)
		}
	}
	if len(gotInputs) != len(inputs) {
		t.Errorf("inputs count %d, want %d", len(gotInputs), len(inputs))
	}
	// No secret-shaped inputs are ever put in workflow inputs (they would be
	// visible in the Actions UI/logs).
	for k := range gotInputs {
		lk := strings.ToLower(k)
		for _, bad := range []string{"token", "secret", "password", "key"} {
			if strings.Contains(lk, bad) {
				t.Errorf("dispatch input %q looks secret-bearing", k)
			}
		}
	}
}

func TestDispatchSendsExactRequestToMock(t *testing.T) {
	var gotMethod, gotPath, gotAuth, gotAccept, gotVersion, gotCT string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotAccept = r.Header.Get("Accept")
		gotVersion = r.Header.Get("X-GitHub-Api-Version")
		gotCT = r.Header.Get("Content-Type")
		raw, _ := io.ReadAll(r.Body)
		json.Unmarshal(raw, &gotBody)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	client := &Client{BaseURL: srv.URL}
	req := BuildDispatch("owner/sitehost-builder", "build-and-publish.yml", "main",
		map[string]string{"deployment_id": "dep-9", "project_slug": "demo"})
	if err := client.Dispatch(context.Background(), "builder-token", req); err != nil {
		t.Fatal(err)
	}
	if gotMethod != "POST" {
		t.Errorf("method %s", gotMethod)
	}
	if gotPath != "/repos/owner/sitehost-builder/actions/workflows/build-and-publish.yml/dispatches" {
		t.Errorf("path %s", gotPath)
	}
	if gotAuth != "Bearer builder-token" {
		t.Errorf("auth %q", gotAuth)
	}
	if gotAccept != "application/vnd.github+json" || gotVersion != "2022-11-28" {
		t.Errorf("github headers accept=%q version=%q", gotAccept, gotVersion)
	}
	if !strings.HasPrefix(gotCT, "application/json") {
		t.Errorf("content-type %q", gotCT)
	}
	if gotBody["ref"] != "main" {
		t.Errorf("body ref %v", gotBody["ref"])
	}
	inputs, _ := gotBody["inputs"].(map[string]any)
	if inputs["deployment_id"] != "dep-9" || inputs["project_slug"] != "demo" {
		t.Errorf("body inputs %v", inputs)
	}
}

func TestDispatchErrorStatusPropagates(t *testing.T) {
	for _, status := range []int{401, 403, 404, 422, 500} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			w.Write([]byte(`{"message":"nope"}`))
		}))
		client := &Client{BaseURL: srv.URL}
		req := BuildDispatch("o/b", "build-and-publish.yml", "main", map[string]string{"deployment_id": "x"})
		err := client.Dispatch(context.Background(), "tok", req)
		srv.Close()
		if err == nil {
			t.Errorf("status %d: expected error", status)
		} else if !strings.Contains(err.Error(), "dispatch") {
			t.Errorf("status %d: unhelpful error %v", status, err)
		}
	}
}
