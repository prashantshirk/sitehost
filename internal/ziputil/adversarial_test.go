package ziputil

// Spec section 11 adversarial ZIP cases beyond traversal/symlink/duplicate:
// special files (hardlink-like), excessive nesting at default limits,
// malformed/corrupt archives.

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeRawZip(t *testing.T, build func(zw *zip.Writer)) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	build(zw)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "adv.zip")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// ZIP has no hardlink entry type; hardlink/device/fifo/socket tricks arrive
// as non-regular unix modes and must all be rejected.
func TestRejectsSpecialFileModes(t *testing.T) {
	modes := map[string]os.FileMode{
		"device":     os.ModeDevice | 0o644,
		"charDevice": os.ModeDevice | os.ModeCharDevice | 0o644,
		"fifo":       os.ModeNamedPipe | 0o644,
		"socket":     os.ModeSocket | 0o644,
		"setuid":     os.ModeSetuid | 0o755, // regular but setuid bit must not survive
	}
	for name, mode := range modes {
		t.Run(name, func(t *testing.T) {
			path := writeRawZip(t, func(zw *zip.Writer) {
				hdr := &zip.FileHeader{Name: "evil", Method: zip.Deflate}
				hdr.SetMode(mode)
				w, _ := zw.CreateHeader(hdr)
				w.Write([]byte("x"))
				w2, _ := zw.Create("index.html")
				w2.Write([]byte("ok"))
			})
			dest := filepath.Join(t.TempDir(), "out")
			stats, err := Extract(path, dest, DefaultLimits())
			if name == "setuid" {
				// Either rejected outright, or extracted as a plain 0644 file.
				if err == nil {
					info, statErr := os.Stat(filepath.Join(dest, "evil"))
					if statErr != nil {
						t.Fatal(statErr)
					}
					if info.Mode()&os.ModeSetuid != 0 || info.Mode().Perm()&0o111 != 0 {
						t.Fatalf("setuid/exec bits survived extraction: %v", info.Mode())
					}
					_ = stats
				}
				return
			}
			if err == nil {
				t.Fatalf("mode %s (%v) accepted", name, mode)
			}
			if _, statErr := os.Stat(filepath.Join(dest, "evil")); !os.IsNotExist(statErr) {
				t.Fatal("special file was extracted")
			}
		})
	}
}

func TestRejectsExcessiveNestingDefaultLimits(t *testing.T) {
	deep := strings.Repeat("a/", 40) + "index.html" // depth 41 > MaxZipDepth 32
	path := makeZip(t, map[string]string{deep: "x"})
	if _, err := Validate(path, DefaultLimits()); err == nil ||
		!strings.Contains(err.Error(), "nested") {
		t.Fatalf("expected nesting rejection, got %v", err)
	}
	// Boundary: exactly at the limit is accepted.
	ok := strings.Repeat("a/", 31) + "index.html" // depth 32
	path = makeZip(t, map[string]string{ok: "x"})
	if _, err := Validate(path, DefaultLimits()); err != nil {
		t.Fatalf("depth-at-limit rejected: %v", err)
	}
}

func TestRejectsMalformedArchives(t *testing.T) {
	cases := map[string][]byte{
		"garbage":      []byte("this is not a zip file at all, just text padding......"),
		"empty":        {},
		"zipMagicOnly": []byte{'P', 'K', 3, 4, 0, 0, 0, 0},
	}
	// Truncated real archive.
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("index.html")
	w.Write([]byte(strings.Repeat("<h1>hello</h1>", 100)))
	zw.Close()
	full := buf.Bytes()
	cases["truncatedHalf"] = full[:len(full)/2]
	cases["truncatedTail"] = full[:len(full)-10]

	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "bad.zip")
			os.WriteFile(path, data, 0o644)
			if _, err := Validate(path, DefaultLimits()); err == nil {
				t.Fatal("malformed archive validated")
			}
			dest := filepath.Join(t.TempDir(), "out")
			if _, err := Extract(path, dest, DefaultLimits()); err == nil {
				t.Fatal("malformed archive extracted")
			}
		})
	}
}

// Corrupted compressed payload: header parses, extraction must fail on
// CRC/decompress rather than writing corrupt output silently.
func TestRejectsCorruptEntryData(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	hdr := &zip.FileHeader{Name: "index.html", Method: zip.Store}
	w, _ := zw.CreateHeader(hdr)
	w.Write([]byte("<h1>integrity matters</h1>"))
	zw.Close()
	data := buf.Bytes()
	// Flip a byte inside the stored payload (after local header + name).
	idx := bytes.Index(data, []byte("integrity"))
	if idx < 0 {
		t.Fatal("payload not found")
	}
	data[idx] ^= 0xFF
	path := filepath.Join(t.TempDir(), "corrupt.zip")
	os.WriteFile(path, data, 0o644)
	dest := filepath.Join(t.TempDir(), "out")
	if _, err := Extract(path, dest, DefaultLimits()); err == nil {
		t.Fatal("corrupt entry extracted without error")
	}
}
