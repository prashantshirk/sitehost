// Package githubapp implements GitHub App authentication, webhook verification,
// installation tokens and central builder workflow dispatch.
// Nothing here runs a workflow by itself; Dispatch is only called by the API
// worker in production mode when a deployment is queued.
package githubapp

import (
	"bytes"
	"context"
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const APIBase = "https://api.github.com"

var ErrInstallationNotFound = errors.New("github installation not found")

// VerifyWebhook checks X-Hub-Signature-256 over the raw body, constant-time.
func VerifyWebhook(secret string, body []byte, signatureHeader string) bool {
	if secret == "" || !strings.HasPrefix(signatureHeader, "sha256=") {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	expected := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(expected), []byte(signatureHeader))
}

type Client struct {
	AppID          string
	PrivateKeyPath string
	ClientID       string // GitHub App OAuth client id (org claiming)
	ClientSecret   string
	HTTPClient     *http.Client
	BaseURL        string // overridable for tests
	OAuthBaseURL   string // overridable for tests
}

func (c *Client) base() string {
	if c.BaseURL != "" {
		return strings.TrimRight(c.BaseURL, "/")
	}
	return APIBase
}
func (c *Client) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: 30 * time.Second}
}
func (c *Client) Configured() bool {
	return c.AppID != "" && c.PrivateKeyPath != ""
}

// AppJWT signs a short-lived RS256 JWT as the GitHub App (max 10 min per GitHub docs).
func (c *Client) AppJWT() (string, error) {
	pemBytes, err := os.ReadFile(c.PrivateKeyPath)
	if err != nil {
		return "", fmt.Errorf("read GitHub App private key: %w", err)
	}
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return "", errors.New("GitHub App private key is not valid PEM")
	}
	var key *rsa.PrivateKey
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		key = k
	} else if parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		var ok bool
		key, ok = parsed.(*rsa.PrivateKey)
		if !ok {
			return "", errors.New("GitHub App private key is not RSA")
		}
	} else {
		return "", errors.New("could not parse GitHub App private key")
	}
	now := time.Now()
	header := map[string]any{"alg": "RS256", "typ": "JWT"}
	payload := map[string]any{"iat": now.Add(-60 * time.Second).Unix(), "exp": now.Add(9 * time.Minute).Unix(), "iss": c.AppID}
	hb, _ := json.Marshal(header)
	pb, _ := json.Marshal(payload)
	input := base64.RawURLEncoding.EncodeToString(hb) + "." + base64.RawURLEncoding.EncodeToString(pb)
	digest := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

func (c *Client) do(ctx context.Context, method, url, bearer string, body any) (int, []byte, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, reader)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return resp.StatusCode, raw, err
}

// InstallationToken mints a 1-hour token scoped to one installation and,
// when repoIDs are given, to those repositories only with contents:read.
func (c *Client) InstallationToken(ctx context.Context, installationID int64, repoIDs []int64) (string, time.Time, error) {
	jwt, err := c.AppJWT()
	if err != nil {
		return "", time.Time{}, err
	}
	body := map[string]any{"permissions": map[string]string{"contents": "read", "metadata": "read"}}
	if len(repoIDs) > 0 {
		body["repository_ids"] = repoIDs
	}
	url := fmt.Sprintf("%s/app/installations/%d/access_tokens", c.base(), installationID)
	status, raw, err := c.do(ctx, http.MethodPost, url, jwt, body)
	if err != nil {
		return "", time.Time{}, err
	}
	if status == http.StatusNotFound || status == http.StatusForbidden {
		return "", time.Time{}, fmt.Errorf("%w (status %d)", ErrInstallationNotFound, status)
	}
	if status != http.StatusCreated {
		return "", time.Time{}, fmt.Errorf("installation token request failed with status %d", status)
	}
	var out struct {
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", time.Time{}, err
	}
	return out.Token, out.ExpiresAt, nil
}

type Repo struct {
	ID            int64  `json:"id"`
	FullName      string `json:"full_name"`
	DefaultBranch string `json:"default_branch"`
	Private       bool   `json:"private"`
}

// ListInstallationRepos lists all repositories the installation can access (public & private).
func (c *Client) ListInstallationRepos(ctx context.Context, installationID int64) ([]Repo, error) {
	token, _, err := c.InstallationToken(ctx, installationID, nil)
	if err != nil {
		return nil, err
	}
	var all []Repo
	for page := 1; ; page++ {
		url := fmt.Sprintf("%s/installation/repositories?per_page=100&page=%d", c.base(), page)
		status, raw, err := c.do(ctx, http.MethodGet, url, token, nil)
		if err != nil {
			return nil, err
		}
		if status == http.StatusNotFound || status == http.StatusForbidden {
			return nil, fmt.Errorf("%w (status %d)", ErrInstallationNotFound, status)
		}
		if status != http.StatusOK {
			return nil, fmt.Errorf("list repositories failed with status %d", status)
		}
		var out struct {
			TotalCount   int    `json:"total_count"`
			Repositories []Repo `json:"repositories"`
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			return nil, err
		}
		all = append(all, out.Repositories...)
		if len(out.Repositories) < 100 || (out.TotalCount > 0 && len(all) >= out.TotalCount) {
			break
		}
	}
	return all, nil
}

// DispatchRequest is the workflow_dispatch call, built separately from sending
// so it can be unit-tested without dispatching anything.
type DispatchRequest struct {
	URL    string
	Body   map[string]any
	Inputs map[string]string
}

func BuildDispatch(builderRepo, workflow, ref string, inputs map[string]string) DispatchRequest {
	return DispatchRequest{
		URL:    fmt.Sprintf("%s/repos/%s/actions/workflows/%s/dispatches", APIBase, builderRepo, workflow),
		Body:   map[string]any{"ref": ref, "inputs": inputs},
		Inputs: inputs,
	}
}

// Dispatch sends the workflow_dispatch request with a token that has
// actions:write on the builder repo only. Production worker use only.
func (c *Client) Dispatch(ctx context.Context, token string, req DispatchRequest) error {
	url := req.URL
	if c.BaseURL != "" {
		url = strings.Replace(url, APIBase, c.base(), 1)
	}
	status, _, err := c.do(ctx, http.MethodPost, url, token, req.Body)
	if err != nil {
		return err
	}
	if status != http.StatusNoContent && status != http.StatusOK {
		return fmt.Errorf("workflow dispatch failed with status %d", status)
	}
	return nil
}

// PushEvent is the subset of a GitHub push webhook we act on.
type PushEvent struct {
	Ref        string `json:"ref"`
	After      string `json:"after"`
	Repository struct {
		ID       int64  `json:"id"`
		FullName string `json:"full_name"`
	} `json:"repository"`
	Installation struct {
		ID int64 `json:"id"`
	} `json:"installation"`
	Deleted    bool `json:"deleted"`
	HeadCommit *struct {
		Message string `json:"message"`
		Author  struct {
			Name string `json:"name"`
		} `json:"author"`
	} `json:"head_commit"`
}

func (e *PushEvent) Branch() string {
	return strings.TrimPrefix(e.Ref, "refs/heads/")
}

// GetInstallation verifies an installation exists and returns its account login.
func (c *Client) GetInstallation(ctx context.Context, installationID int64) (string, error) {
	jwt, err := c.AppJWT()
	if err != nil {
		return "", err
	}
	url := fmt.Sprintf("%s/app/installations/%d", c.base(), installationID)
	status, raw, err := c.do(ctx, http.MethodGet, url, jwt, nil)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("get installation failed with status %d", status)
	}
	var out struct {
		Account struct {
			Login string `json:"login"`
		} `json:"account"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", err
	}
	return out.Account.Login, nil
}

// ExchangeOAuthCode swaps a GitHub OAuth code for a user access token.
// Used to claim organization installations: GitHub itself proves the user
// can access those installations via ListUserInstallations.
func (c *Client) ExchangeOAuthCode(ctx context.Context, code string) (string, error) {
	base := c.OAuthBaseURL
	if base == "" {
		base = "https://github.com"
	}
	body, _ := json.Marshal(map[string]string{
		"client_id": c.ClientID, "client_secret": c.ClientSecret, "code": code,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		strings.TrimRight(base, "/")+"/login/oauth/access_token", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var out struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out.AccessToken == "" {
		return "", fmt.Errorf("oauth exchange failed: %s", out.Error)
	}
	return out.AccessToken, nil
}

type UserInstallation struct {
	ID           int64
	AccountLogin string
	AccountType  string // User | Organization
}

// ListUserInstallations returns installations the OAuth user can access,
// including organizations they administer.
func (c *Client) ListUserInstallations(ctx context.Context, userToken string) ([]UserInstallation, error) {
	var list []UserInstallation
	for page := 1; ; page++ {
		url := fmt.Sprintf("%s/user/installations?per_page=100&page=%d", c.base(), page)
		status, raw, err := c.do(ctx, http.MethodGet, url, userToken, nil)
		if err != nil {
			return nil, err
		}
		if status != http.StatusOK {
			return nil, fmt.Errorf("list user installations failed with status %d", status)
		}
		var out struct {
			TotalCount    int `json:"total_count"`
			Installations []struct {
				ID      int64 `json:"id"`
				Account struct {
					Login string `json:"login"`
					Type  string `json:"type"`
				} `json:"account"`
			} `json:"installations"`
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			return nil, err
		}
		for _, in := range out.Installations {
			list = append(list, UserInstallation{ID: in.ID, AccountLogin: in.Account.Login, AccountType: in.Account.Type})
		}
		if len(out.Installations) < 100 || (out.TotalCount > 0 && len(list) >= out.TotalCount) {
			break
		}
	}
	return list, nil
}

// UserLogin returns the OAuth user's GitHub login.
func (c *Client) UserLogin(ctx context.Context, userToken string) (string, error) {
	status, raw, err := c.do(ctx, http.MethodGet, c.base()+"/user", userToken, nil)
	if err != nil || status != http.StatusOK {
		return "", fmt.Errorf("get user failed with status %d", status)
	}
	var out struct {
		Login string `json:"login"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", err
	}
	return out.Login, nil
}

// IsOrgAdmin reports whether the OAuth user is an admin of the org.
// Read-only org members must never claim the org installation.
func (c *Client) IsOrgAdmin(ctx context.Context, userToken, org string) (bool, error) {
	status, raw, err := c.do(ctx, http.MethodGet, c.base()+"/user/memberships/orgs/"+org, userToken, nil)
	if err != nil {
		return false, err
	}
	if status != http.StatusOK {
		return false, nil
	}
	var out struct {
		Role  string `json:"role"`
		State string `json:"state"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return false, err
	}
	return out.Role == "admin" && out.State == "active", nil
}

// ListUserInstallationRepos returns only repos the OAuth user can access
// under an installation, never the full installation repo list.
func (c *Client) ListUserInstallationRepos(ctx context.Context, userToken string, installationID int64) ([]Repo, error) {
	url := fmt.Sprintf("%s/user/installations/%d/repositories?per_page=100", c.base(), installationID)
	status, raw, err := c.do(ctx, http.MethodGet, url, userToken, nil)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("list user installation repos failed with status %d", status)
	}
	var out struct {
		Repositories []struct {
			ID            int64  `json:"id"`
			FullName      string `json:"full_name"`
			DefaultBranch string `json:"default_branch"`
		} `json:"repositories"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	repos := make([]Repo, 0, len(out.Repositories))
	for _, r := range out.Repositories {
		repos = append(repos, Repo{ID: r.ID, FullName: r.FullName, DefaultBranch: r.DefaultBranch})
	}
	return repos, nil
}

// DetectedConfig is the framework/build preset auto-detected from a repository.
type DetectedConfig struct {
	Framework      string `json:"framework"`
	PackageManager string `json:"packageManager"`
	RootDir        string `json:"rootDir"`
	SPAFallback    bool   `json:"spaFallback"`
	Detected       bool   `json:"detected"`
}

// DetectProject inspects the repository's rootDir (lockfiles + package.json)
// using a short-lived repo-scoped contents:read installation token.
func (c *Client) DetectProject(ctx context.Context, installationID, repoID int64, fullName, branch, rootDir string) (*DetectedConfig, error) {
	token, _, err := c.InstallationToken(ctx, installationID, []int64{repoID})
	if err != nil {
		return nil, err
	}
	cleanRoot := strings.Trim(strings.TrimPrefix(strings.TrimSpace(rootDir), "./"), "/")
	if cleanRoot == "." {
		cleanRoot = ""
	}
	cfg := &DetectedConfig{Framework: "plain", PackageManager: "npm", RootDir: cleanRoot, SPAFallback: false}
	if cfg.RootDir == "" {
		cfg.RootDir = "."
	}
	refQ := ""
	if branch != "" {
		refQ = "?ref=" + branch
	}
	dirPath := fmt.Sprintf("%s/repos/%s/contents", c.base(), fullName)
	if cleanRoot != "" {
		dirPath += "/" + cleanRoot
	}
	type contentEntry struct {
		Name string `json:"name"`
		Type string `json:"type"`
	}
	listDir := func(path string) ([]contentEntry, bool) {
		status, raw, err := c.do(ctx, http.MethodGet, path+refQ, token, nil)
		if err != nil || status != http.StatusOK {
			return nil, false
		}
		var out []contentEntry
		if err := json.Unmarshal(raw, &out); err != nil {
			return nil, false
		}
		return out, true
	}
	entries, ok := listDir(dirPath)
	if !ok {
		return cfg, nil
	}
	scanEntries := func(list []contentEntry) (hasPkg, hasHTML bool, pm string) {
		pm = "npm"
		for _, e := range list {
			switch e.Name {
			case "pnpm-lock.yaml":
				pm = "pnpm"
			case "yarn.lock":
				if pm == "npm" {
					pm = "yarn"
				}
			case "package.json":
				hasPkg = true
			case "index.html":
				hasHTML = true
			}
		}
		return hasPkg, hasHTML, pm
	}
	hasPkg, hasHTML, pm := scanEntries(entries)
	cfg.PackageManager = pm

	// If repo root has neither package.json nor index.html, check immediate subdirectories (monorepo / nested folder).
	if !hasPkg && !hasHTML && cleanRoot == "" {
		var htmlSub string
		for _, e := range entries {
			if e.Type != "dir" || strings.HasPrefix(e.Name, ".") {
				continue
			}
			subPath := fmt.Sprintf("%s/repos/%s/contents/%s", c.base(), fullName, e.Name)
			subEntries, subOK := listDir(subPath)
			if !subOK {
				continue
			}
			subPkg, subHTML, subPM := scanEntries(subEntries)
			if subPkg {
				dirPath = subPath
				cfg.RootDir = e.Name
				cfg.PackageManager = subPM
				hasPkg = true
				break
			}
			if subHTML && htmlSub == "" {
				htmlSub = e.Name
			}
		}
		if !hasPkg && htmlSub != "" {
			cfg.RootDir = htmlSub
		}
	}
	if !hasPkg {
		cfg.Detected = true
		return cfg, nil
	}
	pkgURL := dirPath + "/package.json" + refQ
	status, raw, err := c.do(ctx, http.MethodGet, pkgURL, token, nil)
	if err != nil || status != http.StatusOK {
		return cfg, nil
	}
	var fileResp struct {
		Content  string `json:"content"`
		Encoding string `json:"encoding"`
	}
	if err := json.Unmarshal(raw, &fileResp); err != nil {
		return cfg, nil
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(fileResp.Content, "\n", ""))
	if err != nil {
		return cfg, nil
	}
	var pkg struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
	}
	if err := json.Unmarshal(decoded, &pkg); err != nil {
		return cfg, nil
	}
	has := func(name string) bool {
		_, ok1 := pkg.Dependencies[name]
		_, ok2 := pkg.DevDependencies[name]
		return ok1 || ok2
	}
	switch {
	case has("@angular/core"):
		cfg.Framework = "angular"
		cfg.SPAFallback = true
	case has("astro"):
		cfg.Framework = "astro"
		cfg.SPAFallback = false
	case has("svelte") || has("@sveltejs/vite-plugin-svelte"):
		cfg.Framework = "svelte-vite"
		cfg.SPAFallback = true
	case has("vue") || has("@vitejs/plugin-vue"):
		cfg.Framework = "vue-vite"
		cfg.SPAFallback = true
	case has("react") || has("@vitejs/plugin-react"):
		cfg.Framework = "react-vite"
		cfg.SPAFallback = true
	default:
		cfg.Framework = "plain"
		cfg.SPAFallback = false
	}
	cfg.Detected = true
	return cfg, nil
}

// LatestCommitSHA resolves the HEAD commit SHA of branch using a repo-scoped
// contents:read installation token. Returns a 40-char lowercase hex SHA.
func (c *Client) LatestCommitSHA(ctx context.Context, installationID, repoID int64, fullName, branch string) (string, error) {
	if strings.TrimSpace(fullName) == "" {
		return "", errors.New("repository full name is required")
	}
	if strings.TrimSpace(branch) == "" {
		return "", errors.New("branch is required")
	}
	token, _, err := c.InstallationToken(ctx, installationID, []int64{repoID})
	if err != nil {
		return "", err
	}
	endpoint := fmt.Sprintf("%s/repos/%s/commits/%s", c.base(), fullName, url.PathEscape(branch))
	status, raw, err := c.do(ctx, http.MethodGet, endpoint, token, nil)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("resolve branch %q commit failed with status %d", branch, status)
	}
	var out struct {
		SHA string `json:"sha"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", err
	}
	sha := strings.ToLower(strings.TrimSpace(out.SHA))
	if len(sha) != 40 {
		return "", fmt.Errorf("invalid commit sha length %d", len(sha))
	}
	for i := 0; i < len(sha); i++ {
		ch := sha[i]
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
			return "", errors.New("commit sha is not valid hex")
		}
	}
	return sha, nil
}

// ListBranches returns branch names for a repository using a repo-scoped
// contents:read installation token.
func (c *Client) ListBranches(ctx context.Context, installationID, repoID int64, fullName string) ([]string, error) {
	if strings.TrimSpace(fullName) == "" {
		return nil, errors.New("repository full name is required")
	}
	token, _, err := c.InstallationToken(ctx, installationID, []int64{repoID})
	if err != nil {
		return nil, err
	}
	endpoint := fmt.Sprintf("%s/repos/%s/branches?per_page=100", c.base(), fullName)
	status, raw, err := c.do(ctx, http.MethodGet, endpoint, token, nil)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("list branches failed with status %d", status)
	}
	var out []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	branches := make([]string, 0, len(out))
	for _, b := range out {
		if b.Name != "" {
			branches = append(branches, b.Name)
		}
	}
	return branches, nil
}
