// Package domain holds the platform's core types, limits and validation.
// It has no dependencies on HTTP, storage or providers.
package domain

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Exact limits from the architecture document. Enforced in API and publisher.
const (
	MaxZipCompressedBytes = 25 << 20  // 25 MB
	MaxZipExtractedBytes  = 100 << 20 // 100 MB
	MaxZipFiles           = 2000
	MaxOutputBytes        = 100 << 20 // per project output
	MaxAccountStorage     = 500 << 20 // per account
	MaxProjectsPerAccount = 5
	ReleasesRetained      = 3
	LogsRetained          = 10
	BuildTimeout          = 15 * time.Minute
	PublishTimeout        = 5 * time.Minute
	MaxZipDepth           = 32
)

var (
	ErrNotFound   = errors.New("not found")
	ErrForbidden  = errors.New("forbidden")
	ErrConflict   = errors.New("conflict")
	ErrValidation = errors.New("validation failed")
	ErrQuota      = errors.New("quota exceeded")
)

func NewID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	// UUIDv4-shaped so it fits Postgres uuid columns.
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	h := hex.EncodeToString(b)
	return fmt.Sprintf("%s-%s-%s-%s-%s", h[0:8], h[8:12], h[12:16], h[16:20], h[20:32])
}

type Framework string

const (
	FrameworkPlain   Framework = "plain"
	FrameworkReact   Framework = "react-vite"
	FrameworkVue     Framework = "vue-vite"
	FrameworkSvelte  Framework = "svelte-vite"
	FrameworkAstro   Framework = "astro"
	FrameworkAngular Framework = "angular"
)

func (f Framework) Valid() bool {
	switch f {
	case FrameworkPlain, FrameworkReact, FrameworkVue, FrameworkSvelte, FrameworkAstro, FrameworkAngular:
		return true
	}
	return false
}

// OutputDir is the platform-defined build output for a preset. No user shell commands.
func (f Framework) OutputDir() string {
	switch f {
	case FrameworkPlain:
		return "."
	case FrameworkAngular:
		return "dist" // Angular builder output; browser subdir handled by builder script
	default:
		return "dist"
	}
}

var slugRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{1,61}[a-z0-9])?$`)

var reservedSlugs = map[string]bool{
	"app": true, "api": true, "www": true, "admin": true, "mail": true,
	"ftp": true, "ns1": true, "ns2": true, "status": true, "docs": true,
	"support": true, "blog": true, "cdn": true, "assets": true, "static": true,
	"platform": true, "dashboard": true, "auth": true, "login": true,
	"publish": true, "builder": true, "webhook": true, "oauth": true, "sites": true,
}

func ValidateSlug(slug string) error {
	if len(slug) < 3 || len(slug) > 63 {
		return fmt.Errorf("%w: slug must be 3-63 characters", ErrValidation)
	}
	if !slugRe.MatchString(slug) {
		return fmt.Errorf("%w: slug must be lowercase letters, digits and hyphens, not starting/ending with a hyphen", ErrValidation)
	}
	if reservedSlugs[slug] {
		return fmt.Errorf("%w: slug %q is reserved", ErrValidation, slug)
	}
	if strings.Contains(slug, "--") {
		return fmt.Errorf("%w: slug must not contain consecutive hyphens", ErrValidation)
	}
	return nil
}

const (
	EnvironmentProduction = "production"
	EnvironmentPreview    = "preview"
)

var previewSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,51}[a-z0-9]--[0-9a-f]{8}$`)

func PreviewSlug(projectSlug, projectID, key string) string {
	prefix := projectSlug
	if len(prefix) > 53 {
		prefix = strings.TrimRight(prefix[:53], "-")
	}
	sum := sha256.Sum256([]byte(projectID + "/" + key))
	return prefix + "--" + hex.EncodeToString(sum[:4])
}

func IsPreviewSlug(slug string) bool { return previewSlugRe.MatchString(slug) }

func ValidateSiteSlug(slug string) error {
	if IsPreviewSlug(slug) {
		return nil
	}
	return ValidateSlug(slug)
}

func Slugify(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	var b strings.Builder
	lastDash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

type Profile struct {
	ID            string     `json:"id"`
	Email         string     `json:"email"`
	Name          string     `json:"name"`
	AvatarURL     string     `json:"avatarUrl,omitempty"`
	Role          string     `json:"role"` // user | admin
	EmailVerified bool       `json:"emailVerified"`
	SuspendedAt   *time.Time `json:"suspendedAt,omitempty"`
	DeletedAt     *time.Time `json:"deletedAt,omitempty"`
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
}

type Project struct {
	ID                   string     `json:"id"`
	OwnerID              string     `json:"ownerId"`
	Name                 string     `json:"name"`
	Slug                 string     `json:"slug"`
	Framework            Framework  `json:"framework"`
	RootDir              string     `json:"rootDir"`
	PackageManager       string     `json:"packageManager"`
	NodeVersion          string     `json:"nodeVersion"`
	SPAFallback          bool       `json:"spaFallback"`
	PreviewDeployments   bool       `json:"previewDeployments"`
	Status               string     `json:"status"` // active|paused|deleted|suspended
	StorageBytes         int64      `json:"storageBytes"`
	QuotaStorageOverride *int64     `json:"quotaStorageBytesOverride,omitempty"`
	CurrentDeploymentID  string     `json:"currentDeploymentId,omitempty"`
	GithubRepoID         string     `json:"githubRepoId,omitempty"`
	GithubRepoFullName   string     `json:"githubRepoFullName,omitempty"`
	ProductionBranch     string     `json:"productionBranch,omitempty"`
	ProductionURL        string     `json:"productionUrl,omitempty"`
	DeletedAt            *time.Time `json:"deletedAt,omitempty"`
	CreatedAt            time.Time  `json:"createdAt"`
	UpdatedAt            time.Time  `json:"updatedAt"`
}

type Deployment struct {
	ID            string    `json:"id"`
	ProjectID     string    `json:"projectId"`
	Source        string    `json:"source"` // zip|github|rollback|redeploy
	Status        string    `json:"status"` // queued|building|publishing|success|failed|cancelled
	CommitSHA     string    `json:"commitSha,omitempty"`
	Branch        string    `json:"branch,omitempty"`
	Environment   string    `json:"environment"`
	CommitMessage string    `json:"commitMessage,omitempty"`
	CommitAuthor  string    `json:"commitAuthor,omitempty"`
	ProjectName   string    `json:"projectName,omitempty"`
	URL           string    `json:"url,omitempty"`
	Rollbackable  bool      `json:"rollbackable"`
	Framework     Framework `json:"framework"`
	OutputBytes   int64     `json:"outputBytes,omitempty"`
	ErrorSummary  string    `json:"errorSummary,omitempty"`
	ReleaseID     string    `json:"releaseId,omitempty"`
	// Internal only, never serialised to API clients.
	SourcePath         string     `json:"-"`
	TargetDeploymentID string     `json:"-"`
	QueuedAt           time.Time  `json:"queuedAt"`
	StartedAt          *time.Time `json:"startedAt,omitempty"`
	FinishedAt         *time.Time `json:"finishedAt,omitempty"`
	CreatedAt          time.Time  `json:"createdAt"`
}

func (d *Deployment) IsPreview() bool { return d.Environment == EnvironmentPreview }

func (d *Deployment) SiteSlug(p *Project) string {
	if !d.IsPreview() {
		return p.Slug
	}
	key := "branch:" + d.Branch
	if d.Branch == "" {
		key = "deployment:" + d.ID
	}
	return PreviewSlug(p.Slug, p.ID, key)
}

func (d *Deployment) Terminal() bool {
	return d.Status == "success" || d.Status == "failed" || d.Status == "cancelled"
}

// ValidTransition guards the deployment state machine.
func ValidTransition(from, to string) bool {
	allowed := map[string][]string{
		"queued":     {"building", "cancelled", "failed"},
		"building":   {"publishing", "failed", "cancelled"},
		"publishing": {"success", "failed"},
		"success":    {},
		"failed":     {},
		"cancelled":  {},
	}
	for _, s := range allowed[from] {
		if s == to {
			return true
		}
	}
	return false
}

type Job struct {
	ID           string     `json:"id"`
	DeploymentID string     `json:"deploymentId"`
	State        string     `json:"state"` // queued|running|done|failed|cancelled
	Attempts     int        `json:"attempts"`
	LockedAt     *time.Time `json:"lockedAt,omitempty"`
	LockedBy     string     `json:"lockedBy,omitempty"`
	CreatedAt    time.Time  `json:"createdAt"`
}

type EnvVar struct {
	ID        string `json:"id"`
	ProjectID string `json:"projectId"`
	Key       string `json:"key"`
	// Ciphertext is base64 AES-256-GCM output; never returned by the API.
	Ciphertext string    `json:"-"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

var envKeyRe = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)

var dangerousEnvKeys = map[string]bool{
	"PATH": true, "HOME": true, "LD_PRELOAD": true, "LD_LIBRARY_PATH": true,
	"NODE_OPTIONS": true, "DYLD_INSERT_LIBRARIES": true, "BASH_ENV": true,
	"ENV": true, "SHELL": true, "IFS": true, "PYTHONPATH": true,
}

func ValidateEnvKey(k string) error {
	if !envKeyRe.MatchString(k) || len(k) > 128 {
		return fmt.Errorf("%w: env key must match [A-Z_][A-Z0-9_]*", ErrValidation)
	}
	if dangerousEnvKeys[k] || strings.HasPrefix(k, "LD_") || strings.HasPrefix(k, "DYLD_") {
		return fmt.Errorf("%w: env key %s is not allowed", ErrValidation, k)
	}
	return nil
}

type Notification struct {
	ID        string     `json:"id"`
	UserID    string     `json:"userId"`
	Type      string     `json:"type"`
	Title     string     `json:"title"`
	Body      string     `json:"body"`
	ReadAt    *time.Time `json:"readAt,omitempty"`
	Read      bool       `json:"read"`
	CreatedAt time.Time  `json:"createdAt"`
}

type AuditLog struct {
	ID         string    `json:"id"`
	ActorID    string    `json:"actorId"`
	Action     string    `json:"action"`
	TargetType string    `json:"targetType"`
	TargetID   string    `json:"targetId"`
	Metadata   string    `json:"metadata,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
}

type GithubInstallation struct {
	ID             string     `json:"id"`
	OwnerID        string     `json:"ownerId"`
	InstallationID int64      `json:"installationId"`
	AccountLogin   string     `json:"accountLogin"`
	SuspendedAt    *time.Time `json:"suspendedAt,omitempty"`
	CreatedAt      time.Time  `json:"createdAt"`
}

type GithubRepository struct {
	ID                   string    `json:"id"`
	InstallationID       string    `json:"installationId"` // platform row id
	GithubInstallationID int64     `json:"githubInstallationId"`
	OwnerID              string    `json:"ownerId"`
	GithubRepoID         int64     `json:"githubRepoId"`
	FullName             string    `json:"fullName"`
	DefaultBranch        string    `json:"defaultBranch"`
	ProductionBranch     string    `json:"productionBranch"`
	ProjectID            string    `json:"projectId,omitempty"`
	CreatedAt            time.Time `json:"createdAt"`
}

type Usage struct {
	Projects          int   `json:"projects"`
	ProjectsLimit     int   `json:"projectsLimit"`
	StorageBytes      int64 `json:"storageBytes"`
	StorageLimitBytes int64 `json:"storageLimitBytes"`
	DeploymentsTotal  int   `json:"deploymentsTotal"`
	QueuedJobs        int   `json:"queuedJobs"`
	// BandwidthBytes is measured bytes served by the publisher for this
	// account's sites (not an estimate). In production nginx serves
	// traffic, so this counts publisher-served bytes only until nginx
	// log aggregation is wired; BandwidthMeasured says whether the
	// publisher answered at all.
	BandwidthBytes    int64 `json:"bandwidthBytes"`
	BandwidthMeasured bool  `json:"bandwidthMeasured"`
}

// OutputLimit is the per-project output cap, honoring admin override.
func (p *Project) OutputLimit() int64 {
	if p.QuotaStorageOverride != nil && *p.QuotaStorageOverride > 0 {
		return *p.QuotaStorageOverride
	}
	return MaxOutputBytes
}
