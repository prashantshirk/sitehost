package api

import (
	"net/http"
	"strings"
	"testing"
)

// C1: an installation claimed by one user cannot be re-claimed by another.
func TestInstallationCannotBeStolen(t *testing.T) {
	env := setup(t)
	alice := env.login(t, "alice2@example.com")
	bob := env.login(t, "bob2@example.com")
	status, _ := env.do(t, "POST", "/api/github/installations", alice,
		map[string]any{"installationId": 12345, "accountLogin": "alice"})
	if status != 201 {
		t.Fatalf("alice claim status %d", status)
	}
	status, out := env.do(t, "POST", "/api/github/installations", bob,
		map[string]any{"installationId": 12345, "accountLogin": "alice"})
	if status == 201 {
		t.Fatalf("bob stole installation: %v", out)
	}
}

// C4: builder callbacks fail closed when no builder repo is configured.
func TestBuilderFailsClosedWithoutRepo(t *testing.T) {
	env := setup(t)
	status, _ := env.do(t, "POST", "/api/builder/prepare", "",
		map[string]any{"deployment_id": "x", "project_slug": "y"})
	if status != http.StatusServiceUnavailable {
		t.Fatalf("builder prepare status %d, want 503", status)
	}
}

// H7: dotfiles in a ZIP are stripped before publishing and never served.
func TestDotfilesNotPublished(t *testing.T) {
	env := setup(t)
	token := env.login(t, "dots@example.com")
	_, project := env.do(t, "POST", "/api/projects", token,
		map[string]any{"name": "Dots", "slug": "dots-site", "framework": "plain"})
	projectID := project["id"].(string)
	_, dep := env.uploadZip(t, token, projectID, zipBytes(t, map[string]string{
		"index.html":  "<h1>ok</h1>",
		".env":        "SECRET=hunter2",
		".git/config": "[core]",
	}))
	done := env.waitDeployment(t, token, dep["id"].(string))
	if done["status"] != "success" {
		t.Fatalf("deploy: %v", done)
	}
	if code := env.serveStatus(t, "dots-site.localhost", "/.env"); code != 404 {
		t.Fatalf(".env served with status %d", code)
	}
	if body := env.serve(t, "dots-site.localhost", "/.git/config"); strings.Contains(body, "[core]") {
		t.Fatal(".git/config leaked")
	}
}

// M6: dangerous env keys are rejected.
func TestDangerousEnvKeysRejected(t *testing.T) {
	env := setup(t)
	token := env.login(t, "env2@example.com")
	_, project := env.do(t, "POST", "/api/projects", token,
		map[string]any{"name": "E2", "slug": "env2-site"})
	projectID := project["id"].(string)
	for _, key := range []string{"PATH", "LD_PRELOAD", "NODE_OPTIONS"} {
		status, _ := env.do(t, "PUT", "/api/projects/"+projectID+"/env", token,
			map[string]string{"key": key, "value": "x"})
		if status != 422 {
			t.Fatalf("env key %s status %d", key, status)
		}
	}
}
