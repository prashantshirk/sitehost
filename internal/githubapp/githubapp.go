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
	"os"
	"strings"
	"time"
)

const APIBase = "https://api.github.com"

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
	HTTPClient     *http.Client
	BaseURL        string // overridable for tests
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

// ListInstallationRepos lists repositories the installation can access.
func (c *Client) ListInstallationRepos(ctx context.Context, installationID int64) ([]Repo, error) {
	token, _, err := c.InstallationToken(ctx, installationID, nil)
	if err != nil {
		return nil, err
	}
	status, raw, err := c.do(ctx, http.MethodGet, c.base()+"/installation/repositories?per_page=100", token, nil)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("list repositories failed with status %d", status)
	}
	var out struct {
		Repositories []Repo `json:"repositories"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out.Repositories, nil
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
	Deleted bool `json:"deleted"`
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
