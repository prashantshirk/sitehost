package secrets

import (
	"strings"
	"testing"
)

func TestEncryptDecrypt(t *testing.T) {
	box, err := NewBox("", "dev-fallback")
	if err != nil {
		t.Fatal(err)
	}
	ct, err := box.Encrypt("super-secret-value")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(ct, "super-secret") {
		t.Fatal("ciphertext leaks plaintext")
	}
	pt, err := box.Decrypt(ct)
	if err != nil || pt != "super-secret-value" {
		t.Fatalf("pt=%q err=%v", pt, err)
	}
}

func TestRedact(t *testing.T) {
	line := "Authorization: Bearer abc.def.ghi token=ghp_1234567890abcdefghij key is hunter2secret"
	out := Redact(line, "hunter2secret")
	for _, leaked := range []string{"abc.def", "ghp_1234", "hunter2secret"} {
		if strings.Contains(out, leaked) {
			t.Errorf("leaked %q in %q", leaked, out)
		}
	}
}
