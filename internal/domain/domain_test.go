package domain

import "testing"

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
