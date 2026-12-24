// Package api is the SiteHost control plane (VM2 in production):
// dashboard API, deployment FIFO queue, GitHub App integration, builder
// callbacks and SSE logs. Customer builds never run here in production;
// the local builder adapter is gated to PLATFORM_ENV=local.
package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/prashantshirk/sitehost/internal/auth"
	"github.com/prashantshirk/sitehost/internal/config"
	"github.com/prashantshirk/sitehost/internal/domain"
	"github.com/prashantshirk/sitehost/internal/githubapp"
	"github.com/prashantshirk/sitehost/internal/secrets"
	"github.com/prashantshirk/sitehost/internal/store"
)

type Server struct {
	Cfg              *config.Config
	Store            store.Store
	Verifier         *auth.Verifier
	Box              *secrets.Box
	Github           *githubapp.Client
	GithubOIDCIssuer string // empty = production GitHub issuer; tests only
	Logger           *slog.Logger
	logs             *logHub
	pushMu           sync.Mutex
	rateMu           sync.Mutex
	rateHits         map[string][]time.Time
	workerID         string
	verifiedMu       sync.Mutex
	verifiedCache    map[string]verifiedEntry
	jtiMu            sync.Mutex
	jtiSeen          map[string]string
	createMu         sync.Mutex
	deployMu         sync.Mutex
	cancels          sync.Map
}

type verifiedEntry struct {
	verified    bool
	githubLogin string
	at          time.Time
}

func New(cfg *config.Config, st store.Store, logger *slog.Logger) (*Server, error) {
	box, err := secrets.NewBox(cfg.EnvEncryptionKey, cfg.DevAuthSecret)
	if err != nil {
		return nil, err
	}
	for _, d := range []string{cfg.DataDir, filepath.Join(cfg.DataDir, "uploads"), filepath.Join(cfg.DataDir, "logs"), filepath.Join(cfg.DataDir, "tmp")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}
	return &Server{
		Cfg: cfg, Store: st, Box: box, Logger: logger,
		Verifier: &auth.Verifier{
			SupabaseURL: cfg.SupabaseURL, HS256Secret: cfg.SupabaseJWTSecret,
			AllowDev: cfg.IsLocal(), DevSecret: cfg.DevAuthSecret,
		},
		Github:   &githubapp.Client{AppID: cfg.GithubAppID, PrivateKeyPath: cfg.GithubPrivateKeyPath, ClientID: cfg.GithubAppClientID, ClientSecret: cfg.GithubAppClientSecret},
		logs:     newLogHub(filepath.Join(cfg.DataDir, "logs")),
		rateHits: map[string][]time.Time{},
		workerID: "worker-" + domain.NewID()[:8],
	}, nil
}

func (s *Server) log() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.Default()
}

type ctxKey string

const profileKey ctxKey = "profile"

func profileFrom(r *http.Request) *domain.Profile {
	p, _ := r.Context().Value(profileKey).(*domain.Profile)
	return p
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, r *http.Request, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{
		"code": code, "message": msg, "requestId": w.Header().Get("X-Request-Id"),
	}})
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case err == domain.ErrNotFound:
		writeErr(w, r, 404, "not_found", "not found")
	case err == domain.ErrForbidden:
		writeErr(w, r, 403, "forbidden", "forbidden")
	case err == domain.ErrConflict:
		writeErr(w, r, 409, "conflict", "already exists or conflicts with existing state")
	case err == domain.ErrQuota:
		writeErr(w, r, 422, "quota_exceeded", err.Error())
	default:
		if strings.Contains(err.Error(), domain.ErrValidation.Error()) {
			writeErr(w, r, 422, "validation", strings.TrimPrefix(err.Error(), domain.ErrValidation.Error()+": "))
			return
		}
		s.log().Error("request failed", "err", err, "path", r.URL.Path)
		writeErr(w, r, 500, "internal", "internal error")
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeErr(w, r, 400, "bad_request", "invalid JSON body")
		return false
	}
	return true
}

// rateLimit: simple per-IP sliding window for sensitive endpoints.
func (s *Server) rateLimit(limit int, window time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip := r.RemoteAddr
			if host, _, err := net.SplitHostPort(ip); err == nil {
				ip = host
			}
			if s.Cfg.TrustProxy {
				if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
					ip = strings.TrimSpace(strings.Split(fwd, ",")[0])
				}
			}
			key := ip + "|" + r.URL.Path
			now := time.Now()
			s.rateMu.Lock()
			if len(s.rateHits) > 10000 { // bound memory: drop stale keys
				for k, v := range s.rateHits {
					if len(v) == 0 || now.Sub(v[len(v)-1]) > window {
						delete(s.rateHits, k)
					}
				}
			}
			hits := s.rateHits[key][:0]
			for _, t := range s.rateHits[key] {
				if now.Sub(t) < window {
					hits = append(hits, t)
				}
			}
			hits = append(hits, now)
			s.rateHits[key] = hits
			over := len(hits) > limit
			s.rateMu.Unlock()
			if over {
				writeErr(w, r, 429, "rate_limited", "too many requests, slow down")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Request-Id", domain.NewID())
		origin := r.Header.Get("Origin")
		for _, allowed := range s.Cfg.CORSOrigins {
			if origin == allowed {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
				w.Header().Set("Vary", "Origin")
			}
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(204)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// requireAuth verifies the bearer JWT and upserts/loads the profile.
func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if token == "" {
			writeErr(w, r, 401, "unauthorized", "missing bearer token")
			return
		}
		claims, err := s.Verifier.Verify(token)
		if err != nil {
			writeErr(w, r, 401, "unauthorized", "invalid or expired token")
			return
		}
		// Trusted email verification: Supabase server-side lookup, never
		// user-controllable metadata. Dev tokens are local-only.
		verified := claims.EmailVerified
		if s.Cfg.SupabaseURL != "" && claims.Issuer != "sitehost-local-dev" {
			verified = s.supabaseIdentity(token).verified
		}
		role := "user"
		if s.Cfg.IsAdminSubject(claims.Subject) || (verified && s.Cfg.IsAdminEmail(claims.Email)) ||
			(s.Cfg.IsLocal() && claims.Issuer == "sitehost-local-dev" && claims.Email == "admin@localhost") {
			role = "admin"
		}
		profile := &domain.Profile{
			ID: claims.Subject, Email: claims.Email, Name: claims.Name,
			Role: role, EmailVerified: verified,
			CreatedAt: time.Now().UTC(),
		}
		if profile.Name == "" {
			profile.Name = strings.Split(claims.Email, "@")[0]
		}
		if err := s.Store.UpsertProfile(r.Context(), profile); err != nil {
			s.fail(w, r, err)
			return
		}
		stored, err := s.Store.GetProfile(r.Context(), claims.Subject)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if stored.DeletedAt != nil {
			writeErr(w, r, 403, "account_deleted", "this account has been deleted")
			return
		}
		if stored.SuspendedAt != nil {
			writeErr(w, r, 403, "account_suspended", "this account is suspended")
			return
		}
		ctx := context.WithValue(r.Context(), profileKey, stored)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Server) requireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p := profileFrom(r); p == nil || p.Role != "admin" {
			writeErr(w, r, 403, "forbidden", "admin only")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) audit(ctx context.Context, actorID, action, targetType, targetID string) {
	s.Store.CreateAudit(ctx, &domain.AuditLog{
		ID: domain.NewID(), ActorID: actorID, Action: action,
		TargetType: targetType, TargetID: targetID, CreatedAt: time.Now().UTC(),
	})
}

func (s *Server) notify(ctx context.Context, userID, typ, title, body string) {
	s.Store.CreateNotification(ctx, &domain.Notification{
		ID: domain.NewID(), UserID: userID, Type: typ, Title: title, Body: body,
		CreatedAt: time.Now().UTC(),
	})
}

func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()
	r.Use(s.securityHeaders)
	r.Get("/healthz", func(w http.ResponseWriter, req *http.Request) {
		writeJSON(w, 200, map[string]string{"status": "ok", "service": "sitehost-api", "env": s.Cfg.Env})
	})

	r.Route("/api", func(r chi.Router) {
		// Public / provider callbacks (own auth inside handlers).
		r.With(s.rateLimit(20, time.Minute)).Post("/dev/login", s.handleDevLogin)
		r.With(s.rateLimit(120, time.Minute)).Post("/github/webhook", s.handleGithubWebhook)
		r.With(s.rateLimit(60, time.Minute)).Post("/builder/prepare", s.handleBuilderPrepare)
		r.With(s.rateLimit(60, time.Minute)).Post("/builder/publish-token", s.handleBuilderPublishToken)
		r.With(s.rateLimit(60, time.Minute)).Post("/builder/complete", s.handleBuilderComplete)
		r.With(s.rateLimit(60, time.Minute)).Post("/builder/failed", s.handleBuilderFailed)
		r.Get("/builder/source/{id}", s.handleBuilderSource)

		r.Group(func(r chi.Router) {
			r.Use(s.requireAuth)
			r.Get("/me", s.handleMe)
			r.Patch("/me", s.handleUpdateMe)
			r.Delete("/me", s.handleDeleteMe)
			r.Get("/usage", s.handleUsage)
			r.Get("/notifications", s.handleNotifications)
			r.Post("/notifications/{id}/read", s.handleNotificationRead)

			r.Get("/projects", s.handleListProjects)
			r.With(s.rateLimit(30, time.Minute)).Post("/projects", s.handleCreateProject)
			r.Get("/projects/{id}", s.handleGetProject)
			r.Patch("/projects/{id}", s.handleUpdateProject)
			r.Delete("/projects/{id}", s.handleDeleteProject)
			r.Post("/projects/{id}/pause", s.handlePauseResume(true))
			r.Post("/projects/{id}/resume", s.handlePauseResume(false))
			r.Post("/projects/{id}/restore", s.handleRestoreProject)
			r.Get("/projects/{id}/deployments", s.handleListDeployments)
			r.With(s.rateLimit(20, time.Minute)).Post("/projects/{id}/deployments", s.handleCreateDeployment)
			r.Get("/projects/{id}/env", s.handleListEnv)
			r.Put("/projects/{id}/env", s.handlePutEnv)
			r.Delete("/projects/{id}/env/{key}", s.handleDeleteEnv)
			r.Delete("/projects/{id}/env", s.handleDeleteEnv)

			r.Get("/deployments", s.handleListMyDeployments)
			r.Get("/deployments/{id}", s.handleGetDeployment)
			r.Get("/deployments/{id}/logs", s.handleDeploymentLogs)
			r.Get("/deployments/{id}/logs/stream", s.handleDeploymentLogStream)
			r.Post("/deployments/{id}/redeploy", s.handleRedeploy)
			r.Post("/deployments/{id}/rollback", s.handleRollback)
			r.Post("/deployments/{id}/cancel", s.handleCancelDeployment)
			r.With(s.rateLimit(20, time.Minute)).Post("/deployments/{id}/promote", s.handlePromote)

			r.Get("/github/status", s.handleGithubStatus)
			r.Post("/github/installations", s.handleCreateInstallation)
			r.Post("/github/installations/oauth", s.handleClaimInstallationsOAuth)
			r.Get("/github/repositories", s.handleListRepositories)
			r.Get("/github/repositories/{id}/detect", s.handleDetectRepository)
			r.Get("/github/repositories/{id}/branches", s.handleListRepositoryBranches)
			r.Post("/github/repositories", s.handleCreateRepository)

			r.Group(func(r chi.Router) {
				r.Use(s.requireAdmin)
				r.Get("/admin/overview", s.handleAdminOverview)
				r.Get("/admin/users", s.handleAdminUsers)
				r.Get("/admin/projects", s.handleAdminProjects)
				r.Get("/admin/deployments", s.handleAdminDeployments)
				r.Get("/admin/audit", s.handleAdminAudit)
				r.Post("/admin/projects/{id}/suspend", s.handleAdminSuspend(true))
				r.Post("/admin/projects/{id}/quota", s.handleAdminQuota)
				r.Post("/admin/deployments/{id}/cancel", s.handleAdminCancelDeployment)
				r.Post("/admin/projects/{id}/unsuspend", s.handleAdminSuspend(false))
			})
		})
	})

	// Dashboard SPA (built assets) with fallback; API 404s stay JSON.
	r.NotFound(s.serveWeb)
	return r
}

func (s *Server) serveWeb(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeErr(w, r, 404, "not_found", "not found")
		return
	}
	dist := s.Cfg.WebDistDir
	index := filepath.Join(dist, "index.html")
	if _, err := os.Stat(index); err != nil {
		writeJSON(w, 200, map[string]string{
			"service": "sitehost-api",
			"note":    "dashboard not built; run: cd apps/web && npm install && npm run build (or npm run dev)",
		})
		return
	}
	distAbs, _ := filepath.Abs(dist)
	target := filepath.Join(distAbs, filepath.FromSlash(path.Clean("/"+r.URL.Path)))
	if info, err := os.Stat(target); err == nil && !info.IsDir() && (target == distAbs || strings.HasPrefix(target, distAbs+string(os.PathSeparator))) {
		http.ServeFile(w, r, target)
		return
	}
	http.ServeFile(w, r, index)
}

var _ = fmt.Sprintf

// supabaseEmailVerified asks Supabase Auth (server-side) whether the token's
// user has a confirmed email. Cached 5 minutes per subject.
func (s *Server) supabaseIdentity(token string) verifiedEntry {
	// Cache key is a hash-free prefix of the token subject segment is unsafe;
	// use the full token's last segment as an opaque cache key.
	key := token
	if len(key) > 64 {
		key = key[len(key)-64:]
	}
	s.verifiedMu.Lock()
	if s.verifiedCache == nil {
		s.verifiedCache = map[string]verifiedEntry{}
	}
	if len(s.verifiedCache) > 10000 {
		for k, e := range s.verifiedCache {
			if time.Since(e.at) > 5*time.Minute {
				delete(s.verifiedCache, k)
			}
		}
	}
	if e, ok := s.verifiedCache[key]; ok && time.Since(e.at) < 5*time.Minute {
		s.verifiedMu.Unlock()
		return e
	}
	s.verifiedMu.Unlock()
	verified := false
	githubLogin := ""
	req, err := http.NewRequest(http.MethodGet, s.Cfg.SupabaseURL+"/auth/v1/user", nil)
	if err == nil {
		req.Header.Set("Authorization", "Bearer "+token)
		if s.Cfg.SupabaseAnonKey != "" {
			req.Header.Set("apikey", s.Cfg.SupabaseAnonKey)
		}
		resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
		if err == nil {
			defer resp.Body.Close()
			var user struct {
				EmailConfirmedAt *string `json:"email_confirmed_at"`
				ConfirmedAt      *string `json:"confirmed_at"`
				Identities       []struct {
					Provider     string `json:"provider"`
					IdentityData struct {
						UserName string `json:"user_name"`
					} `json:"identity_data"`
				} `json:"identities"`
			}
			if resp.StatusCode == 200 && json.NewDecoder(resp.Body).Decode(&user) == nil {
				verified = user.EmailConfirmedAt != nil || user.ConfirmedAt != nil
				for _, id := range user.Identities {
					if id.Provider == "github" {
						githubLogin = id.IdentityData.UserName
					}
				}
			}
		}
	}
	s.verifiedMu.Lock()
	entry := verifiedEntry{verified: verified, githubLogin: githubLogin, at: time.Now()}
	s.verifiedCache[key] = entry
	s.verifiedMu.Unlock()
	return entry
}
