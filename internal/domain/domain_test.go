package domain

import (
	"strings"
	"testing"
)

func TestSlugValidation(t *testing.T) {
	valid := []string{"portfolio", "my-site-1", "abc"}
	invalid := []string{"ab", "-abc", "abc-", "My Site", "app", "api", "a--b", "under_score", ""}
	for _, s := range valid {
		if err := ValidateSlug(s); err != nil {
			t.Errorf("%q should be valid: %v", s, err)
		}
	}
	for _, s := range invalid {
		if err := ValidateSlug(s); err == nil {
			t.Errorf("%q should be invalid", s)
		}
	}
}

func TestTransitions(t *testing.T) {
	if !ValidTransition("queued", "building") || !ValidTransition("publishing", "success") {
		t.Fatal("valid transitions rejected")
	}
	if ValidTransition("success", "building") || ValidTransition("queued", "success") {
		t.Fatal("invalid transitions allowed")
	}
}

func TestSlugify(t *testing.T) {
	if got := Slugify("My Cool Site!"); got != "my-cool-site" {
		t.Fatalf("got %q", got)
	}
}

func TestPreviewSlugIsAValidSiteSlug(t *testing.T) {
	for _, slug := range []string{"abc", strings.Repeat("a", 63), strings.Repeat("a", 52) + "-" + strings.Repeat("b", 10)} {
		if err := ValidateSlug(slug); err != nil {
			t.Fatalf("%q: %v", slug, err)
		}
		preview := PreviewSlug(slug, "id", "branch:x")
		if err := ValidateSiteSlug(preview); err != nil || len(preview) > 63 {
			t.Errorf("%q -> %q: %v", slug, preview, err)
		}
	}
}
