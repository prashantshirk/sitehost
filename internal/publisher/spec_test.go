package publisher

// Spec section 11: host-header manipulation, expired/wrong-scope tokens.

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prashantshirk/sitehost/internal/domain"
	"github.com/prashantshirk/sitehost/internal/pubtoken"
)

func TestHostHeaderManipulation(t *testing.T) {
	svc, err := New(t.TempDir(), "localhost", testKey, nil)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	defer srv.Close()
	if code := publish(t, srv, "demo", domain.NewID(), "<h1>demo site</h1>", true); code != 200 {
		t.Fatalf("publish code %d", code)
	}

	// Legitimate host spellings serve the site (DNS is case-insensitive,
	// ports are not part of the hostname).
	for _, host := range []string{"demo.localhost", "DEMO.LOCALHOST", "Demo.Localhost:8090", "demo.localhost:443", "demo.localhost."} {
		if code, body := serve(t, srv, host, "/"); code != 200 || !strings.Contains(body, "demo site") {
			t.Errorf("host %q: code=%d body=%q", host, code, body)
		}
	}
	// Manipulated/unknown hosts never expose the site.
	for _, host := range []string{
		"evil.localhost",            // unknown slug
		"sub.demo.localhost",        // extra label
		"demo.localhost.evil.com",   // suffix attack
		"evildemo.localhost",        // prefix slug
		"demo..localhost",           // empty label
		".demo.localhost",           // leading dot
		"demo.localhost:99999",      // port out of range
		"localhost",                 // apex
		"127.0.0.1",                 // IP literal
		"demo.localhost@evil.com",   // userinfo-style confusion
		"demo%2elocalhost",          // encoded dot
		"../demo.localhost",         // traversal flavour
		"demo.localhost:8090:extra", // malformed port
		"",                          // missing host
	} {
		if code, body := serve(t, srv, host, "/"); code != 404 || strings.Contains(body, "demo site") {
			t.Errorf("host %q leaked site: code=%d body=%q", host, code, body)
		}
	}
}

func TestExpiredAndWrongScopePublishTokens(t *testing.T) {
	root := t.TempDir()
	svc, err := New(root, "localhost", testKey, nil)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	defer srv.Close()

	post := func(token string) int {
		req, _ := http.NewRequest("POST", srv.URL+"/publish", strings.NewReader(""))
		if token != "" {
			req.Header.Set("X-Publish-Token", token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}

	expired, _ := pubtoken.Mint(testKey, pubtoken.Claims{
		Action: "publish", Slug: "demo", DeploymentID: domain.NewID(),
	}, -time.Minute)
	if code := post(expired); code != 401 {
		t.Fatalf("expired token code %d, want 401", code)
	}
	wrongKey, _ := pubtoken.Mint("attacker-key-0123456789", pubtoken.Claims{
		Action: "publish", Slug: "demo", DeploymentID: domain.NewID(),
	}, time.Minute)
	if code := post(wrongKey); code != 401 {
		t.Fatalf("wrong-key token code %d, want 401", code)
	}
	// Wrong scope: pause/rollback/admin tokens cannot publish.
	for _, action := range []string{"pause", "rollback", "admin", "delete", "source"} {
		tok, _ := pubtoken.Mint(testKey, pubtoken.Claims{
			Action: action, Slug: "demo", DeploymentID: domain.NewID(),
		}, time.Minute)
		if code := post(tok); code != 403 {
			t.Fatalf("%s token publishing code %d, want 403", action, code)
		}
	}
	if code := post(""); code != 401 {
		t.Fatalf("missing token code %d, want 401", code)
	}
	if code := post("not-a-token"); code != 401 {
		t.Fatalf("garbage token code %d, want 401", code)
	}
	// None of the rejected attempts created/served a site.
	if code, _ := serve(t, srv, "demo.localhost", "/"); code != 404 {
		t.Fatalf("rejected publishes created a site, serve code %d", code)
	}
}
