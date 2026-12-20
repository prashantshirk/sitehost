package config

import (
	"fmt"
	"os"
	"strings"
)

type Config struct {
	Env                   string // local | production
	APIAddr               string
	PublisherAddr         string
	PublisherURL          string
	PublisherRoot         string
	PublisherMapDir       string
	NginxReloadCmd        string
	DataDir               string
	Domain                string // e.g. example.com ; local: localhost
	DatabaseURL           string
	SupabaseURL           string
	SupabaseAnonKey       string
	SupabaseJWTSecret     string // legacy HS256, server-only
	DevAuthSecret         string
	PublisherHMACKey      string
	EnvEncryptionKey      string // base64 32 bytes
	GithubAppID           string
	GithubAppSlug         string
	GithubPrivateKeyPath  string
	GithubWebhookSecret   string
	GithubBuilderRepo     string // owner/repo of private builder repo
	GithubBuilderWorkflow string // build-and-publish.yml
	GithubBuilderToken    string // token with actions:write on builder repo only (server-only)
	GithubAppClientID     string // OAuth client id for org installation claiming
	GithubAppClientSecret string
	OIDCAudience          string
	CORSOrigins           []string
	WebDistDir            string
	AdminEmails           []string
	AdminSubjects         []string
	TrustProxy            bool
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func Load() (*Config, error) {
	c := &Config{
		Env:                   env("PLATFORM_ENV", "production"), // fail closed: local must be explicit
		APIAddr:               env("API_ADDR", "127.0.0.1:8080"),
		PublisherAddr:         env("PUBLISHER_ADDR", "127.0.0.1:8090"),
		PublisherURL:          env("PUBLISHER_URL", "http://localhost:8090"),
		PublisherRoot:         env("PUBLISHER_ROOT", "./data/publisher"),
		PublisherMapDir:       env("PUBLISHER_MAP_DIR", ""), // e.g. /etc/nginx/sitehost on VM1
		NginxReloadCmd:        env("NGINX_RELOAD_CMD", ""),  // e.g. "nginx -s reload" (no shell)
		DataDir:               env("DATA_DIR", "./data/api"),
		Domain:                env("PLATFORM_DOMAIN", "localhost"),
		DatabaseURL:           os.Getenv("DATABASE_URL"),
		SupabaseURL:           strings.TrimRight(os.Getenv("SUPABASE_URL"), "/"),
		SupabaseAnonKey:       os.Getenv("SUPABASE_ANON_KEY"),
		SupabaseJWTSecret:     os.Getenv("SUPABASE_JWT_SECRET"),
		DevAuthSecret:         env("DEV_AUTH_SECRET", "local-dev-secret-change-me"),
		PublisherHMACKey:      env("PUBLISHER_HMAC_KEY", "local-publisher-hmac-change-me"),
		EnvEncryptionKey:      os.Getenv("ENV_ENCRYPTION_KEY"),
		GithubAppID:           os.Getenv("GITHUB_APP_ID"),
		GithubAppSlug:         os.Getenv("GITHUB_APP_SLUG"),
		GithubPrivateKeyPath:  os.Getenv("GITHUB_APP_PRIVATE_KEY_PATH"),
		GithubWebhookSecret:   os.Getenv("GITHUB_WEBHOOK_SECRET"),
		GithubBuilderRepo:     os.Getenv("GITHUB_BUILDER_REPO"),
		GithubBuilderWorkflow: env("GITHUB_BUILDER_WORKFLOW", "build-and-publish.yml"),
		GithubBuilderToken:    os.Getenv("GITHUB_BUILDER_TOKEN"),
		GithubAppClientID:     os.Getenv("GITHUB_APP_CLIENT_ID"),
		GithubAppClientSecret: os.Getenv("GITHUB_APP_CLIENT_SECRET"),
		OIDCAudience:          env("OIDC_AUDIENCE", "sitehost-platform-api"),
		WebDistDir:            env("WEB_DIST_DIR", "apps/web/dist"),
	}
	if v := os.Getenv("CORS_ORIGINS"); v != "" {
		c.CORSOrigins = strings.Split(v, ",")
	} else {
		c.CORSOrigins = []string{"http://localhost:5173", "http://localhost:8080"}
	}
	c.TrustProxy = os.Getenv("TRUST_PROXY") == "true"
	if v := os.Getenv("ADMIN_SUBJECTS"); v != "" {
		for _, e := range strings.Split(v, ",") {
			c.AdminSubjects = append(c.AdminSubjects, strings.TrimSpace(e))
		}
	}
	if v := os.Getenv("ADMIN_EMAILS"); v != "" {
		for _, e := range strings.Split(v, ",") {
			c.AdminEmails = append(c.AdminEmails, strings.ToLower(strings.TrimSpace(e)))
		}
	}
	if c.Env != "local" && c.Env != "production" {
		return nil, fmt.Errorf("PLATFORM_ENV must be local or production")
	}
	if c.Env == "production" && (c.PublisherHMACKey == "local-publisher-hmac-change-me" || len(c.PublisherHMACKey) < 32) {
		return nil, fmt.Errorf("PUBLISHER_HMAC_KEY must be set to a strong value in production")
	}
	if c.Env == "production" && os.Getenv("SITEHOST_ROLE") != "publisher" {
		// Fail closed: no dev defaults in production.
		if c.DatabaseURL == "" {
			return nil, fmt.Errorf("DATABASE_URL is required in production")
		}
		if c.GithubBuilderRepo == "" {
			return nil, fmt.Errorf("GITHUB_BUILDER_REPO is required in production (builder OIDC trust)")
		}
		if os.Getenv("SITEHOST_ROLE") != "publisher" && c.SupabaseURL == "" && c.SupabaseJWTSecret == "" {
			return nil, fmt.Errorf("SUPABASE_URL (JWKS) or SUPABASE_JWT_SECRET is required in production")
		}
		if os.Getenv("SITEHOST_ROLE") != "publisher" && c.EnvEncryptionKey == "" {
			return nil, fmt.Errorf("ENV_ENCRYPTION_KEY is required in production")
		}
	}
	return c, nil
}

func (c *Config) IsLocal() bool { return c.Env == "local" }

func (c *Config) IsAdminEmail(email string) bool {
	email = strings.ToLower(email)
	for _, e := range c.AdminEmails {
		if e == email {
			return true
		}
	}
	return false
}

func (c *Config) ProjectURL(slug string) string {
	if c.Domain == "localhost" {
		return fmt.Sprintf("http://%s.localhost:8090", slug)
	}
	return fmt.Sprintf("https://%s.%s", slug, c.Domain)
}

func (c *Config) IsAdminSubject(sub string) bool {
	for _, s := range c.AdminSubjects {
		if s == sub {
			return true
		}
	}
	return false
}
