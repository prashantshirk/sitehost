package config

import "testing"

func TestProductionFailClosed(t *testing.T) {
	t.Setenv("PLATFORM_ENV", "production")
	t.Setenv("DATABASE_URL", "")
	if _, err := Load(); err == nil {
		t.Fatal("production without DATABASE_URL accepted")
	}
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("GITHUB_BUILDER_REPO", "")
	if _, err := Load(); err == nil {
		t.Fatal("production without builder repo accepted")
	}
}

func TestDefaultsFailClosed(t *testing.T) {
	t.Setenv("PLATFORM_ENV", "")
	t.Setenv("DATABASE_URL", "")
	// Default env is production, so Load must fail without prod config.
	if _, err := Load(); err == nil {
		t.Fatal("default config should fail closed")
	}
}

func TestLocalLoads(t *testing.T) {
	t.Setenv("PLATFORM_ENV", "local")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.IsLocal() {
		t.Fatal("expected local")
	}
	if got := cfg.ProjectURL("demo"); got != "http://demo.localhost:8090" {
		t.Fatalf("ProjectURL=%s", got)
	}
}
