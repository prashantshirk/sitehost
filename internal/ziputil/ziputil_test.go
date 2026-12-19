package ziputil

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func makeZip(t *testing.T, entries map[string]string) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(content))
	}
	zw.Close()
	path := filepath.Join(t.TempDir(), "test.zip")
	os.WriteFile(path, buf.Bytes(), 0o644)
	return path
}

func TestExtractValid(t *testing.T) {
	path := makeZip(t, map[string]string{"index.html": "<h1>hi</h1>", "assets/app.js": "console.log(1)"})
	dest := filepath.Join(t.TempDir(), "out")
	stats, err := Extract(path, dest, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if stats.Files != 2 {
		t.Fatalf("files=%d", stats.Files)
	}
	if _, err := os.Stat(filepath.Join(dest, "index.html")); err != nil {
		t.Fatal(err)
	}
}

func TestRejectsTraversalAndAbsoluteAndWindows(t *testing.T) {
	for _, name := range []string{"../evil.txt", "a/../../evil.txt", "/etc/passwd", `C:\evil.txt`, `a\b.txt`} {
		path := makeZip(t, map[string]string{name: "x", "index.html": "ok"})
		if _, err := Validate(path, DefaultLimits()); err == nil {
			t.Errorf("expected rejection for %q", name)
		}
	}
}

func TestRejectsSymlinkAndDuplicate(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	hdr := &zip.FileHeader{Name: "link", Method: zip.Deflate}
	hdr.SetMode(os.ModeSymlink | 0o777)
	w, _ := zw.CreateHeader(hdr)
	w.Write([]byte("/etc/passwd"))
	zw.Close()
	path := filepath.Join(t.TempDir(), "link.zip")
	os.WriteFile(path, buf.Bytes(), 0o644)
	if _, err := Validate(path, DefaultLimits()); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("expected symlink rejection, got %v", err)
	}

	// Duplicate entries (case-insensitive).
	buf.Reset()
	zw = zip.NewWriter(&buf)
	for _, name := range []string{"Index.html", "index.html"} {
		w, _ := zw.Create(name)
		w.Write([]byte("x"))
	}
	zw.Close()
	os.WriteFile(path, buf.Bytes(), 0o644)
	if _, err := Validate(path, DefaultLimits()); err == nil {
		t.Fatal("expected duplicate rejection")
	}
}

func TestLimits(t *testing.T) {
	path := makeZip(t, map[string]string{"index.html": strings.Repeat("a", 5000)})
	lim := DefaultLimits()
	lim.MaxExtracted = 1000
	if _, err := Extract(path, filepath.Join(t.TempDir(), "out"), lim); err == nil {
		t.Fatal("expected extracted size rejection")
	}
	lim = DefaultLimits()
	lim.MaxFiles = 0
	if _, err := Validate(path, lim); err == nil {
		t.Fatal("expected file count rejection")
	}
	lim = DefaultLimits()
	lim.MaxDepth = 1
	deep := makeZip(t, map[string]string{"a/b/c/index.html": "x"})
	if _, err := Validate(deep, lim); err == nil {
		t.Fatal("expected depth rejection")
	}
}

func TestZipDirRoundTrip(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "index.html"), []byte("hi"), 0o644)
	os.MkdirAll(filepath.Join(dir, "assets"), 0o755)
	os.WriteFile(filepath.Join(dir, "assets", "a.css"), []byte("body{}"), 0o644)
	out := filepath.Join(t.TempDir(), "out.zip")
	stats, err := ZipDir(dir, out)
	if err != nil || stats.Files != 2 {
		t.Fatalf("stats=%v err=%v", stats, err)
	}
}
