// Package ziputil validates and extracts untrusted ZIP archives.
// Defends against path traversal, absolute/Windows paths, symlinks, hardlinks,
// duplicate entries, excessive nesting, archive bombs and count/size limits.
// Header sizes are never trusted alone: extraction counts actual bytes written.
package ziputil

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/prashantshirk/sitehost/internal/domain"
)

type Limits struct {
	MaxCompressed int64
	MaxExtracted  int64
	MaxFiles      int
	MaxDepth      int
}

func DefaultLimits() Limits {
	return Limits{
		MaxCompressed: domain.MaxZipCompressedBytes,
		MaxExtracted:  domain.MaxZipExtractedBytes,
		MaxFiles:      domain.MaxZipFiles,
		MaxDepth:      domain.MaxZipDepth,
	}
}

type Stats struct {
	Files int
	Bytes int64
}

// cleanEntryName validates one archive entry name and returns a safe slash path.
func cleanEntryName(name string) (string, error) {
	if name == "" {
		return "", fmt.Errorf("empty entry name")
	}
	// Windows separators / drive letters / UNC are rejected outright.
	if strings.Contains(name, "\\") {
		return "", fmt.Errorf("entry %q contains backslash", name)
	}
	if len(name) >= 2 && name[1] == ':' {
		return "", fmt.Errorf("entry %q looks like a Windows drive path", name)
	}
	if strings.HasPrefix(name, "/") {
		return "", fmt.Errorf("entry %q is an absolute path", name)
	}
	clean := path.Clean(name)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("entry %q escapes the destination", name)
	}
	for _, part := range strings.Split(clean, "/") {
		if part == ".." {
			return "", fmt.Errorf("entry %q contains traversal", name)
		}
	}
	return clean, nil
}

// Validate checks archive structure without extracting.
func Validate(zipPath string, lim Limits) (*Stats, error) {
	info, err := os.Stat(zipPath)
	if err != nil {
		return nil, err
	}
	if info.Size() > lim.MaxCompressed {
		return nil, fmt.Errorf("archive is %d bytes, limit is %d", info.Size(), lim.MaxCompressed)
	}
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, fmt.Errorf("invalid zip archive: %w", err)
	}
	defer r.Close()
	return validateEntries(r.File, lim)
}

func validateEntries(files []*zip.File, lim Limits) (*Stats, error) {
	if len(files) > lim.MaxFiles {
		return nil, fmt.Errorf("archive has %d entries, limit is %d", len(files), lim.MaxFiles)
	}
	seen := map[string]bool{}
	stats := &Stats{}
	var declaredTotal uint64
	for _, f := range files {
		clean, err := cleanEntryName(f.Name)
		if err != nil {
			return nil, err
		}
		if depth := strings.Count(clean, "/") + 1; depth > lim.MaxDepth {
			return nil, fmt.Errorf("entry %q is nested too deeply", f.Name)
		}
		key := strings.ToLower(clean)
		if seen[key] {
			return nil, fmt.Errorf("duplicate entry %q", f.Name)
		}
		seen[key] = true
		mode := f.Mode()
		if mode&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("entry %q is a symlink", f.Name)
		}
		if !f.FileInfo().IsDir() && !mode.IsRegular() {
			// Devices, fifos, sockets, hardlink-like special files.
			return nil, fmt.Errorf("entry %q is not a regular file", f.Name)
		}
		// Compression-ratio sanity (bomb heuristic) for large entries.
		if f.CompressedSize64 > 0 && f.UncompressedSize64 > 10<<20 {
			if ratio := f.UncompressedSize64 / f.CompressedSize64; ratio > 200 {
				return nil, fmt.Errorf("entry %q has a suspicious compression ratio", f.Name)
			}
		}
		declaredTotal += f.UncompressedSize64
		if declaredTotal > uint64(lim.MaxExtracted) {
			return nil, fmt.Errorf("extracted size exceeds limit of %d bytes", lim.MaxExtracted)
		}
		if !f.FileInfo().IsDir() {
			stats.Files++
			stats.Bytes += int64(f.UncompressedSize64)
		}
	}
	if stats.Files == 0 {
		return nil, fmt.Errorf("archive contains no files")
	}
	return stats, nil
}

// Extract validates then extracts into dest (created if needed), counting
// actual bytes written and aborting past the extracted-size limit.
func Extract(zipPath, dest string, lim Limits) (*Stats, error) {
	if _, err := Validate(zipPath, lim); err != nil {
		return nil, err
	}
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return nil, err
	}
	destAbs, err := filepath.Abs(dest)
	if err != nil {
		return nil, err
	}
	stats := &Stats{}
	var written int64
	for _, f := range r.File {
		clean, err := cleanEntryName(f.Name)
		if err != nil {
			return nil, err
		}
		target := filepath.Join(destAbs, filepath.FromSlash(clean))
		if target != destAbs && !strings.HasPrefix(target, destAbs+string(os.PathSeparator)) {
			return nil, fmt.Errorf("entry %q escapes the destination", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return nil, err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return nil, err
		}
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("open entry %q: %w", f.Name, err)
		}
		// O_EXCL: duplicates were rejected, so an existing file means trouble.
		out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			rc.Close()
			return nil, err
		}
		remaining := lim.MaxExtracted - written
		n, copyErr := io.Copy(out, io.LimitReader(rc, remaining+1))
		closeErr := out.Close()
		rc.Close()
		if copyErr != nil {
			return nil, fmt.Errorf("extract %q: %w", f.Name, copyErr)
		}
		if closeErr != nil {
			return nil, closeErr
		}
		written += n
		if written > lim.MaxExtracted {
			return nil, fmt.Errorf("extracted size exceeds limit of %d bytes", lim.MaxExtracted)
		}
		stats.Files++
		stats.Bytes += n
	}
	return stats, nil
}

// ZipDir archives a directory tree (regular files only, no symlinks) to outPath.
func ZipDir(srcDir, outPath string) (*Stats, error) {
	out, err := os.Create(outPath)
	if err != nil {
		return nil, err
	}
	zw := zip.NewWriter(out)
	stats := &Stats{}
	walkErr := filepath.WalkDir(srcDir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(srcDir, p)
		if err != nil || rel == "." {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to archive symlink %q", rel)
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("refusing to archive non-regular file %q", rel)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		hdr, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(rel)
		hdr.Method = zip.Deflate
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		n, copyErr := io.Copy(w, f)
		f.Close()
		if copyErr != nil {
			return copyErr
		}
		stats.Files++
		stats.Bytes += n
		return nil
	})
	if walkErr != nil {
		zw.Close()
		out.Close()
		os.Remove(outPath)
		return nil, walkErr
	}
	if err := zw.Close(); err != nil {
		out.Close()
		return nil, err
	}
	if err := out.Close(); err != nil {
		return nil, err
	}
	return stats, nil
}

// DirStats returns file count and total bytes of regular files under dir.
// DirStats is strict: symlinks in build output are rejected.
func DirStats(dir string) (*Stats, error) { return dirStats(dir, false) }

// DirStatsLenient is for storage accounting of already-published
// releases: symlinks count their target size instead of zeroing.
func DirStatsLenient(dir string) (*Stats, error) { return dirStats(dir, true) }

func dirStats(dir string, lenient bool) (*Stats, error) {
	stats := &Stats{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			if !lenient {
				return fmt.Errorf("symlink in output: %s", p)
			}
			if info, err := os.Stat(p); err == nil && !info.IsDir() {
				stats.Files++
				stats.Bytes += info.Size()
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		stats.Files++
		stats.Bytes += info.Size()
		return nil
	})
	return stats, err
}
