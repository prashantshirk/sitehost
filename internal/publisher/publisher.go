// Package publisher is the VM1 static-hosting service: it receives built
// artifacts with deployment-scoped HMAC tokens, validates them, stores
// immutable releases, atomically activates via symlink, and (locally / as a
// fallback) serves sites by explicit hostname mapping. In production nginx
// serves the same directory layout; the publisher maintains sites.map for it.
package publisher

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/prashantshirk/sitehost/internal/domain"
	"github.com/prashantshirk/sitehost/internal/pubtoken"
	"github.com/prashantshirk/sitehost/internal/ziputil"
)

type Service struct {
	Root        string // e.g. /srv/sitehost or ./data/publisher
	Domain      string // e.g. example.com or localhost
	HMACKey     string
	MapDir      string // where nginx maps are written; defaults to Root
	ReloadCmd   string // optional, exec'd (no shell) after map changes
	Logger      *slog.Logger
	mu          sync.Mutex      // serialises publish/rollback/pause per process
	published   map[string]bool // deployment IDs already published (replay guard)
	bwMu        sync.Mutex
	bwFlushedAt time.Time
	bandwidth   map[string]int64 // slug -> measured bytes served
}

type siteConfig struct {
	Slug        string `json:"slug"`
	SPAFallback bool   `json:"spaFallback"`
	Paused      bool   `json:"paused"`
}

func New(root, domainName, hmacKey string, logger *slog.Logger) (*Service, error) {
	s := &Service{Root: root, Domain: domainName, HMACKey: hmacKey, Logger: logger, published: map[string]bool{}}
	for _, d := range []string{s.sitesDir(), filepath.Join(root, "temporary")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}
	// Rebuild replay guard from existing releases on disk (restart-safe).
	entries, _ := os.ReadDir(s.sitesDir())
	for _, e := range entries {
		releases, _ := os.ReadDir(filepath.Join(s.sitesDir(), e.Name(), "releases"))
		for _, r := range releases {
			s.published[r.Name()] = true
		}
	}
	return s, nil
}

func (s *Service) sitesDir() string { return filepath.Join(s.Root, "sites") }
func (s *Service) siteDir(slug string) string {
	return filepath.Join(s.sitesDir(), slug)
}

func (s *Service) log() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.Default()
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"message": msg}})
}

func (s *Service) authorize(w http.ResponseWriter, r *http.Request, action string) *pubtoken.Claims {
	token := r.Header.Get("X-Publish-Token")
	if token == "" {
		token = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	}
	claims, err := pubtoken.Verify(s.HMACKey, token)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "invalid or expired token")
		return nil
	}
	if claims.Action != action {
		writeErr(w, http.StatusForbidden, "token is not valid for this action")
		return nil
	}
	return claims
}

func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]string{"status": "ok", "service": "sitehost-publisher"})
	})
	mux.HandleFunc("POST /publish", s.handlePublish)
	mux.HandleFunc("POST /rollback", s.handleRollback)
	mux.HandleFunc("POST /pause", s.handlePauseResume(true))
	mux.HandleFunc("POST /resume", s.handlePauseResume(false))
	mux.HandleFunc("POST /delete", s.handleDelete)
	mux.HandleFunc("GET /sites", s.handleListSites)
	mux.HandleFunc("GET /bandwidth", s.handleBandwidth)
	mux.HandleFunc("/", s.handleServe)
	return mux
}

func (s *Service) readSiteConfig(slug string) siteConfig {
	cfg := siteConfig{Slug: slug, SPAFallback: true}
	raw, err := os.ReadFile(filepath.Join(s.siteDir(slug), "site.json"))
	if err == nil {
		json.Unmarshal(raw, &cfg)
	}
	if _, err := os.Stat(filepath.Join(s.siteDir(slug), "paused")); err == nil {
		cfg.Paused = true
	}
	return cfg
}

func (s *Service) writeSiteConfig(cfg siteConfig) error {
	dir := s.siteDir(cfg.Slug)
	if err := os.MkdirAll(filepath.Join(dir, "releases"), 0o755); err != nil {
		return err
	}
	raw, _ := json.MarshalIndent(cfg, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "site.json"), raw, 0o644); err != nil {
		return err
	}
	pausedPath := filepath.Join(dir, "paused")
	if cfg.Paused {
		if err := os.WriteFile(pausedPath, []byte("paused\n"), 0o644); err != nil {
			return err
		}
	} else {
		os.Remove(pausedPath)
	}
	return s.writeSitesMap()
}

// writeSitesMap regenerates the explicit hostname->slug map nginx includes.
// Hostnames are never turned into paths; only slugs already on disk appear.
func (s *Service) writeSitesMap() error {
	entries, err := os.ReadDir(s.sitesDir())
	if err != nil {
		return err
	}
	var lines, spaLines []string
	for _, e := range entries {
		if !e.IsDir() || domain.ValidateSiteSlug(e.Name()) != nil {
			continue
		}
		host := e.Name() + "." + s.Domain
		lines = append(lines, fmt.Sprintf("%s %s;", host, e.Name()))
		cfg := s.readSiteConfig(e.Name())
		spa := "0"
		if cfg.SPAFallback {
			spa = "1"
		}
		spaLines = append(spaLines, fmt.Sprintf("%s %s;", e.Name(), spa))
	}
	sort.Strings(lines)
	sort.Strings(spaLines)
	header := "# Generated by sitehost-publisher. Do not edit.\n"
	mapDir := s.MapDir
	if mapDir == "" {
		mapDir = s.Root
	}
	if err := os.MkdirAll(mapDir, 0o755); err != nil {
		return err
	}
	if err := atomicWrite(filepath.Join(mapDir, "sites.map"), header+strings.Join(lines, "\n")+"\n"); err != nil {
		return err
	}
	if err := atomicWrite(filepath.Join(mapDir, "spa.map"), header+strings.Join(spaLines, "\n")+"\n"); err != nil {
		return err
	}
	if s.ReloadCmd != "" {
		parts := strings.Fields(s.ReloadCmd)
		if out, err := exec.Command(parts[0], parts[1:]...).CombinedOutput(); err != nil {
			s.log().Warn("nginx reload failed", "err", err, "out", string(out))
		}
	}
	return nil
}

func atomicWrite(path, content string) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(content), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// activate atomically points current -> releases/<deploymentID>.
func (s *Service) activate(slug, deploymentID string) error {
	dir := s.siteDir(slug)
	tmpLink := filepath.Join(dir, ".current.tmp")
	os.Remove(tmpLink)
	target := filepath.Join("releases", deploymentID)
	if err := os.Symlink(target, tmpLink); err != nil {
		if runtime.GOOS == "windows" {
			// Unprivileged Windows environments lack SeCreateSymbolicLinkPrivilege;
			// fall back to an atomic release pointer file for local dev/test only.
			return atomicWrite(filepath.Join(dir, ".current-release"), deploymentID)
		}
		return err
	}
	return os.Rename(tmpLink, filepath.Join(dir, "current"))
}

func (s *Service) currentRelease(slug string) string {
	target, err := os.Readlink(filepath.Join(s.siteDir(slug), "current"))
	if err == nil {
		return filepath.Base(target)
	}
	if runtime.GOOS == "windows" {
		if raw, err := os.ReadFile(filepath.Join(s.siteDir(slug), ".current-release")); err == nil {
			return strings.TrimSpace(string(raw))
		}
	}
	return ""
}

// pruneReleases keeps the newest ReleasesRetained releases, never the active one.
func (s *Service) pruneReleases(slug string) {
	releasesDir := filepath.Join(s.siteDir(slug), "releases")
	entries, err := os.ReadDir(releasesDir)
	if err != nil {
		return
	}
	type rel struct {
		name string
		mod  time.Time
	}
	var rels []rel
	for _, e := range entries {
		info, err := e.Info()
		if err == nil && e.IsDir() {
			rels = append(rels, rel{e.Name(), info.ModTime()})
		}
	}
	sort.Slice(rels, func(i, j int) bool { return rels[i].mod.After(rels[j].mod) })
	active := s.currentRelease(slug)
	// Exactly ReleasesRetained total, active always kept when present.
	kept := 0
	for _, r := range rels {
		if r.name == active {
			kept = 1
		}
	}
	for _, r := range rels {
		if r.name == active {
			continue
		}
		if kept < domain.ReleasesRetained {
			kept++
			continue
		}
		os.RemoveAll(filepath.Join(releasesDir, r.name))
	}
}

func (s *Service) handlePublish(w http.ResponseWriter, r *http.Request) {
	claims := s.authorize(w, r, "publish")
	if claims == nil {
		return
	}
	if err := domain.ValidateSiteSlug(claims.Slug); err != nil || !validUUID(claims.DeploymentID) {
		writeErr(w, 400, "token missing slug/deployment")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, domain.MaxOutputBytes+(10<<20))
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, 400, "expected multipart upload")
		return
	}
	defer r.MultipartForm.RemoveAll()
	file, _, err := r.FormFile("file")
	if err != nil {
		writeErr(w, 400, "missing file field")
		return
	}
	defer file.Close()
	spa := r.FormValue("spaFallback") != "false"

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.published[claims.DeploymentID] {
		writeErr(w, http.StatusConflict, "deployment already published (replay rejected)")
		return
	}
	tmpDir, err := os.MkdirTemp(filepath.Join(s.Root, "temporary"), "publish-*")
	if err != nil {
		writeErr(w, 500, "temporary storage unavailable")
		return
	}
	defer os.RemoveAll(tmpDir)
	zipPath := filepath.Join(tmpDir, "artifact.zip")
	out, err := os.Create(zipPath)
	if err != nil {
		writeErr(w, 500, "temporary storage unavailable")
		return
	}
	if _, err := io.Copy(out, io.LimitReader(file, domain.MaxOutputBytes+(10<<20))); err != nil {
		out.Close()
		writeErr(w, 400, "upload failed")
		return
	}
	out.Close()
	if claims.OutputSHA256 != "" {
		raw, err := os.ReadFile(zipPath)
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(raw)) != claims.OutputSHA256 {
			writeErr(w, 422, "artifact checksum does not match publish token")
			return
		}
	}

	extractDir := filepath.Join(tmpDir, "extracted")
	lim := ziputil.DefaultLimits()
	lim.MaxCompressed = domain.MaxOutputBytes + (10 << 20)
	stats, err := ziputil.Extract(zipPath, extractDir, lim)
	if err != nil {
		writeErr(w, 422, "invalid artifact: "+err.Error())
		return
	}
	if stats.Bytes > domain.MaxOutputBytes {
		writeErr(w, 422, "output exceeds 100 MB project limit")
		return
	}
	stripDotfiles(extractDir)
	// Every release gets a 404.html (tenant's own, else branded) so nginx
	// error_page can serve it with a real 404 status.
	if _, err := os.Stat(filepath.Join(extractDir, "404.html")); err != nil {
		os.WriteFile(filepath.Join(extractDir, "404.html"), []byte(notFoundPage), 0o644)
	}
	if _, err := os.Stat(filepath.Join(extractDir, "index.html")); err != nil {
		writeErr(w, 422, "output must contain index.html at the root")
		return
	}
	// Move into an immutable release directory, then atomically activate.
	// Any failure before activation leaves the previous release serving.
	cfg := s.readSiteConfig(claims.Slug)
	cfg.Slug = claims.Slug
	cfg.SPAFallback = spa
	if err := s.writeSiteConfig(cfg); err != nil {
		writeErr(w, 500, "could not prepare site")
		return
	}
	releaseDir := filepath.Join(s.siteDir(claims.Slug), "releases", claims.DeploymentID)
	if _, err := os.Stat(releaseDir); err == nil {
		writeErr(w, http.StatusConflict, "release already exists")
		return
	}
	if err := os.Rename(extractDir, releaseDir); err != nil {
		// Cross-device fallback: copy.
		if err := copyDir(extractDir, releaseDir); err != nil {
			writeErr(w, 500, "could not store release")
			return
		}
	}
	if err := s.activate(claims.Slug, claims.DeploymentID); err != nil {
		writeErr(w, 500, "activation failed; previous release unchanged")
		return
	}
	s.published[claims.DeploymentID] = true
	s.pruneReleases(claims.Slug)
	s.writeSitesMap()
	s.log().Info("published", "slug", claims.Slug, "deployment", claims.DeploymentID, "bytes", stats.Bytes, "files", stats.Files)
	var storageBytes int64
	if total, err := ziputil.DirStats(filepath.Join(s.siteDir(claims.Slug), "releases")); err == nil {
		storageBytes = total.Bytes
	}
	writeJSON(w, 200, map[string]any{
		"releaseId": claims.DeploymentID, "slug": claims.Slug,
		"bytes": stats.Bytes, "files": stats.Files, "storageBytes": storageBytes,
	})
}

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		out, err := os.Create(target)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, in)
		out.Close()
		return err
	})
}

type slugRequest struct {
	Slug         string `json:"slug"`
	DeploymentID string `json:"deploymentId"`
	Permanent    bool   `json:"permanent"`
}

func (s *Service) decodeSlugRequest(w http.ResponseWriter, r *http.Request, claims *pubtoken.Claims) *slugRequest {
	var req slugRequest
	json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req)
	if req.Slug == "" {
		req.Slug = claims.Slug
	}
	if claims.Slug != "" && req.Slug != claims.Slug {
		writeErr(w, 403, "token slug does not match request")
		return nil
	}
	if err := domain.ValidateSiteSlug(req.Slug); err != nil {
		writeErr(w, 400, err.Error())
		return nil
	}
	return &req
}

func (s *Service) handleRollback(w http.ResponseWriter, r *http.Request) {
	claims := s.authorize(w, r, "rollback")
	if claims == nil {
		return
	}
	req := s.decodeSlugRequest(w, r, claims)
	if req == nil {
		return
	}
	target := req.DeploymentID
	if claims.DeploymentID != "" {
		if target != "" && target != claims.DeploymentID {
			writeErr(w, 403, "token deployment does not match request")
			return
		}
		target = claims.DeploymentID
	}
	if !validUUID(target) {
		writeErr(w, 400, "invalid deployment id")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	releaseDir := filepath.Join(s.siteDir(req.Slug), "releases", filepath.Base(target))
	if _, err := os.Stat(filepath.Join(releaseDir, "index.html")); err != nil {
		writeErr(w, 404, "release not retained")
		return
	}
	if err := s.activate(req.Slug, filepath.Base(target)); err != nil {
		writeErr(w, 500, "rollback failed")
		return
	}
	writeJSON(w, 200, map[string]any{"slug": req.Slug, "releaseId": filepath.Base(target)})
}

func (s *Service) handlePauseResume(pause bool) http.HandlerFunc {
	action := "resume"
	if pause {
		action = "pause"
	}
	return func(w http.ResponseWriter, r *http.Request) {
		claims := s.authorize(w, r, action)
		if claims == nil {
			return
		}
		req := s.decodeSlugRequest(w, r, claims)
		if req == nil {
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		cfg := s.readSiteConfig(req.Slug)
		cfg.Slug = req.Slug
		cfg.Paused = pause
		if err := s.writeSiteConfig(cfg); err != nil {
			writeErr(w, 500, "could not update site")
			return
		}
		writeJSON(w, 200, map[string]any{"slug": req.Slug, "paused": pause})
	}
}

func (s *Service) handleDelete(w http.ResponseWriter, r *http.Request) {
	claims := s.authorize(w, r, "delete")
	if claims == nil {
		return
	}
	req := s.decodeSlugRequest(w, r, claims)
	if req == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if req.Permanent {
		os.RemoveAll(s.siteDir(req.Slug))
		s.bwMu.Lock()
		if s.bandwidth != nil {
			delete(s.bandwidth, req.Slug)
			if raw, err := json.Marshal(s.bandwidth); err == nil {
				tmp := filepath.Join(s.Root, "bandwidth.json.tmp")
				if os.WriteFile(tmp, raw, 0o644) == nil {
					os.Rename(tmp, filepath.Join(s.Root, "bandwidth.json"))
				}
			}
		}
		s.bwMu.Unlock()
		s.writeSitesMap()
	} else {
		cfg := s.readSiteConfig(req.Slug)
		cfg.Slug = req.Slug
		cfg.Paused = true
		s.writeSiteConfig(cfg)
	}
	writeJSON(w, 200, map[string]any{"slug": req.Slug, "permanent": req.Permanent})
}

func (s *Service) handleListSites(w http.ResponseWriter, r *http.Request) {
	if s.authorize(w, r, "admin") == nil {
		return
	}
	entries, _ := os.ReadDir(s.sitesDir())
	sites := []map[string]any{}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		cfg := s.readSiteConfig(e.Name())
		var bytes int64
		if stats, err := ziputil.DirStatsLenient(filepath.Join(s.siteDir(e.Name()), "releases")); err == nil {
			bytes = stats.Bytes
		}
		sites = append(sites, map[string]any{
			"slug": e.Name(), "paused": cfg.Paused, "spaFallback": cfg.SPAFallback,
			"currentRelease": s.currentRelease(e.Name()), "storageBytes": bytes,
		})
	}
	writeJSON(w, 200, map[string]any{"sites": sites})
}

// slugForHost maps an explicit hostname to a slug. Unknown hosts get "".
func (s *Service) slugForHost(host string) string {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	// Reject anything that is not a plain hostname with an optional
	// numeric port: userinfo, encoded dots, traversal, malformed ports.
	if strings.ContainsAny(host, "@/\\%_ ") {
		return ""
	}
	if strings.Count(host, ":") > 1 {
		return ""
	}
	if i := strings.LastIndex(host, ":"); i >= 0 {
		port := host[i+1:]
		if port == "" {
			return ""
		}
		portNum := 0
		for _, c := range port {
			if c < '0' || c > '9' {
				return ""
			}
			portNum = portNum*10 + int(c-'0')
		}
		if portNum < 1 || portNum > 65535 {
			return ""
		}
		host = host[:i]
	}
	suffix := "." + strings.ToLower(s.Domain)
	if !strings.HasSuffix(host, suffix) {
		return ""
	}
	slug := strings.TrimSuffix(host, suffix)
	if strings.Contains(slug, ".") || domain.ValidateSiteSlug(slug) != nil {
		return ""
	}
	if _, err := os.Stat(s.siteDir(slug)); err != nil {
		return ""
	}
	return slug
}

const pausedPage = `<!doctype html><html><head><title>Site paused — SiteHost</title><meta charset="utf-8"></head><body style="font-family:system-ui;display:grid;place-items:center;height:100vh;margin:0"><div style="text-align:center"><h1>This site is paused</h1><p>The owner has paused this SiteHost project.</p></div></body></html>`
const notFoundPage = `<!doctype html><html><head><title>Not found — SiteHost</title><meta charset="utf-8"></head><body style="font-family:system-ui;display:grid;place-items:center;height:100vh;margin:0"><div style="text-align:center"><h1>404</h1><p>No site here.</p></div></body></html>`

func (s *Service) handleServe(w http.ResponseWriter, r *http.Request) {
	slug := s.slugForHost(r.Host)
	if slug == "" {
		// Also allow /sites/<slug>/... for local testing without wildcard DNS.
		if s.Domain == "localhost" && strings.HasPrefix(r.URL.Path, "/sites/") {
			parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/sites/"), "/", 2)
			if domain.ValidateSiteSlug(parts[0]) == nil {
				if _, err := os.Stat(s.siteDir(parts[0])); err == nil {
					slug = parts[0]
					rest := "/"
					if len(parts) == 2 {
						rest = "/" + parts[1]
					}
					r.URL.Path = rest
				}
			}
		}
	}
	if slug == "" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(404)
		io.WriteString(w, notFoundPage)
		return
	}
	if domain.ValidateSlug(slug) != nil {
		w.Header().Set("X-Robots-Tag", "noindex")
	}
	cw := &countingWriter{ResponseWriter: w}
	w = cw
	defer func() { s.recordBandwidth(slug, cw.bytes) }()
	cfg := s.readSiteConfig(slug)
	if cfg.Paused {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Retry-After", "3600")
		w.WriteHeader(503)
		io.WriteString(w, pausedPage)
		return
	}
	currentDir := filepath.Join(s.siteDir(slug), "current")
	// Resolve symlink once; serve only inside the release directory.
	realDir, err := filepath.EvalSymlinks(currentDir)
	if err != nil && runtime.GOOS == "windows" {
		if rel := s.currentRelease(slug); rel != "" {
			realDir, err = filepath.Abs(filepath.Join(s.siteDir(slug), "releases", rel))
		}
	}
	if err != nil {
		w.WriteHeader(404)
		io.WriteString(w, notFoundPage)
		return
	}
	reqPath := path.Clean("/" + r.URL.Path)
	// Never serve dotfiles (.env, .git, ...) except .well-known.
	for _, part := range strings.Split(reqPath, "/") {
		if strings.HasPrefix(part, ".") && part != ".well-known" && part != "." {
			w.WriteHeader(404)
			io.WriteString(w, notFoundPage)
			return
		}
	}
	target := filepath.Join(realDir, filepath.FromSlash(reqPath))
	if target != realDir && !strings.HasPrefix(target, realDir+string(os.PathSeparator)) {
		w.WriteHeader(404)
		io.WriteString(w, notFoundPage)
		return
	}
	info, err := os.Stat(target)
	if err == nil && info.IsDir() {
		target = filepath.Join(target, "index.html")
		info, err = os.Stat(target)
	}
	if err != nil {
		// Custom 404, else SPA fallback for extensionless routes.
		if cfg.SPAFallback && filepath.Ext(reqPath) == "" {
			target = filepath.Join(realDir, "index.html")
		} else if raw, err := os.ReadFile(filepath.Join(realDir, "404.html")); err == nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(404)
			w.Write(raw)
			return
		} else {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(404)
			io.WriteString(w, notFoundPage)
			return
		}
	}
	// Cache policy: immutable hashed assets, revalidate HTML.
	if strings.Contains(r.URL.Path, "/assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else if strings.HasSuffix(target, ".html") {
		w.Header().Set("Cache-Control", "no-cache")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=3600")
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, target)
}

func validUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
				return false
			}
		}
	}
	return true
}

// stripDotfiles removes dotfiles/dot-dirs (except .well-known) from a release
// so a ZIP of a project folder cannot publish .env/.git/.npmrc secrets.
func stripDotfiles(root string) {
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || p == root {
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") && name != ".well-known" {
			os.RemoveAll(p)
			if d.IsDir() {
				return filepath.SkipDir
			}
		}
		return nil
	})
}

type countingWriter struct {
	http.ResponseWriter
	bytes  int64
	status int
}

func (c *countingWriter) WriteHeader(code int) {
	c.status = code
	c.ResponseWriter.WriteHeader(code)
}

func (c *countingWriter) Write(b []byte) (int, error) {
	n, err := c.ResponseWriter.Write(b)
	if c.status == 0 || (c.status >= 200 && c.status < 400) {
		c.bytes += int64(n)
	}
	return n, err
}

func (s *Service) recordBandwidth(slug string, n int64) {
	if n <= 0 {
		return
	}
	s.bwMu.Lock()
	defer s.bwMu.Unlock()
	if s.bandwidth == nil {
		s.bandwidth = map[string]int64{}
		if raw, err := os.ReadFile(filepath.Join(s.Root, "bandwidth.json")); err == nil {
			var loaded map[string]int64
			if json.Unmarshal(raw, &loaded) == nil && loaded != nil {
				s.bandwidth = loaded
			}
		}
	}
	s.bandwidth[slug] += n
	// Batched persistence: flush at most every 10s, never per request.
	if time.Since(s.bwFlushedAt) < 10*time.Second {
		return
	}
	s.bwFlushedAt = time.Now()
	if raw, err := json.Marshal(s.bandwidth); err == nil {
		tmp := filepath.Join(s.Root, "bandwidth.json.tmp")
		if os.WriteFile(tmp, raw, 0o644) == nil {
			os.Rename(tmp, filepath.Join(s.Root, "bandwidth.json"))
		}
	}
}

func (s *Service) handleBandwidth(w http.ResponseWriter, r *http.Request) {
	if s.authorize(w, r, "admin") == nil {
		return
	}
	s.bwMu.Lock()
	defer s.bwMu.Unlock()
	if s.bandwidth == nil {
		s.bandwidth = map[string]int64{}
		if raw, err := os.ReadFile(filepath.Join(s.Root, "bandwidth.json")); err == nil {
			var loaded map[string]int64
			if json.Unmarshal(raw, &loaded) == nil && loaded != nil {
				s.bandwidth = loaded
			}
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"bandwidthBytesBySlug": s.bandwidth})
}
