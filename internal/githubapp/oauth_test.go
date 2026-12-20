package githubapp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOAuthExchangeAndOrgInstallations(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login/oauth/access_token":
			json.NewEncoder(w).Encode(map[string]string{"access_token": "user-token"})
		case "/user/installations":
			if r.Header.Get("Authorization") != "Bearer user-token" {
				w.WriteHeader(401)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"installations": []map[string]any{
				{"id": 11, "account": map[string]string{"login": "prashant", "type": "User"}},
				{"id": 22, "account": map[string]string{"login": "acme-org", "type": "Organization"}},
			}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &Client{ClientID: "cid", ClientSecret: "secret", BaseURL: srv.URL, OAuthBaseURL: srv.URL}
	token, err := c.ExchangeOAuthCode(context.Background(), "code123")
	if err != nil || token != "user-token" {
		t.Fatalf("exchange = %q %v", token, err)
	}
	list, err := c.ListUserInstallations(context.Background(), token)
	if err != nil || len(list) != 2 || list[1].AccountType != "Organization" {
		t.Fatalf("installations = %+v %v", list, err)
	}
}

func TestOrgAdminProof(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/user":
			json.NewEncoder(w).Encode(map[string]string{"login": "prashant"})
		case "/user/memberships/orgs/acme-org":
			json.NewEncoder(w).Encode(map[string]string{"role": "member", "state": "active"})
		case "/user/memberships/orgs/my-org":
			json.NewEncoder(w).Encode(map[string]string{"role": "admin", "state": "active"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL}
	if login, err := c.UserLogin(context.Background(), "tok"); err != nil || login != "prashant" {
		t.Fatalf("login %q %v", login, err)
	}
	if ok, _ := c.IsOrgAdmin(context.Background(), "tok", "acme-org"); ok {
		t.Fatal("read-only member counted as org admin")
	}
	if ok, _ := c.IsOrgAdmin(context.Background(), "tok", "my-org"); !ok {
		t.Fatal("org admin not recognized")
	}
}
