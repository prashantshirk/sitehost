#!/usr/bin/env python3
"""Safe extraction of untrusted source archives (ZIP or tar.gz).

Used by the builder workflow's prepare job for both ZIP uploads (relayed by
the platform API) and GitHub tarballs. Python stdlib only.

Usage: safe-extract.py <archive> <dest-dir> [--strip-components N]

Rejects (exit 1): absolute paths, Windows drive/UNC paths, ".." traversal,
symlinks, hardlinks, device/fifo entries, duplicate paths, >2000 files,
>100 MiB extracted, path depth > 32. Sizes are accounted while streaming,
never trusted from archive headers alone. Exit 2 = usage/IO error.
"""
import os
import sys
import tarfile
import zipfile

MAX_FILES = 2000
MAX_BYTES = 100 * 1024 * 1024
MAX_DEPTH = 32


def fail(msg):
    print(f"INVALID: {msg}", file=sys.stderr)
    sys.exit(1)


def check_name(name, strip):
    """Return the safe relative path, or fail()."""
    if not name or name.endswith("/"):
        return None  # directory entry; created implicitly
    if "\\" in name:
        fail(f"backslash path not allowed: {name!r}")
    if name.startswith("/") or name.startswith("~"):
        fail(f"absolute path not allowed: {name!r}")
    if len(name) >= 2 and name[1] == ":":
        fail(f"windows drive path not allowed: {name!r}")
    parts = [p for p in name.split("/") if p not in ("", ".")]
    if any(p == ".." for p in parts):
        fail(f"path traversal not allowed: {name!r}")
    parts = parts[strip:]
    if not parts:
        return None
    if len(parts) > MAX_DEPTH:
        fail(f"path too deep: {name!r}")
    return os.path.join(*parts)


def write_stream(src, dest, budget):
    """Copy src->dest counting bytes; returns bytes written."""
    written = 0
    with open(dest, "wb") as out:
        while True:
            chunk = src.read(65536)
            if not chunk:
                break
            written += len(chunk)
            if written > budget:
                fail("extracted size exceeds limit")
            out.write(chunk)
    return written


def extract(archive, dest, strip):
    os.makedirs(dest, exist_ok=True)
    dest_real = os.path.realpath(dest)
    seen = set()
    count = 0
    total = 0

    def target_for(rel):
        target = os.path.realpath(os.path.join(dest_real, rel))
        if target != dest_real and not target.startswith(dest_real + os.sep):
            fail(f"path escapes destination: {rel!r}")
        return target

    def account(rel):
        nonlocal count
        if rel in seen:
            fail(f"duplicate path in archive: {rel!r}")
        seen.add(rel)
        count += 1
        if count > MAX_FILES:
            fail(f"too many files: more than {MAX_FILES}")

    if zipfile.is_zipfile(archive):
        with zipfile.ZipFile(archive) as zf:
            # Pass 1: validate every entry before writing anything, so a
            # malicious archive leaves no partial extraction behind.
            for info in zf.infolist():
                rel = check_name(info.filename, strip)
                if rel is None:
                    continue
                mode = (info.external_attr >> 16) & 0o170000
                if mode == 0o120000:
                    fail(f"symlink not allowed: {info.filename!r}")
                if mode not in (0, 0o100000, 0o040000):
                    fail(f"special file not allowed: {info.filename!r}")
            for info in zf.infolist():
                rel = check_name(info.filename, strip)
                if rel is None:
                    continue
                # Unix symlink: file type bits in external_attr.
                mode = (info.external_attr >> 16) & 0o170000
                if mode == 0o120000:
                    fail(f"symlink not allowed: {info.filename!r}")
                if mode not in (0, 0o100000, 0o040000):
                    fail(f"special file not allowed: {info.filename!r}")
                account(rel)
                target = target_for(rel)
                os.makedirs(os.path.dirname(target), exist_ok=True)
                with zf.open(info) as src:
                    total += write_stream(src, target, MAX_BYTES - total)
    elif tarfile.is_tarfile(archive):
        with tarfile.open(archive, "r:*") as tf:
            members = tf.getmembers()  # pass 1: validate before writing
            for member in members:
                if check_name(member.name, strip) is None:
                    continue
                if member.issym() or member.islnk():
                    fail(f"link not allowed: {member.name!r}")
                if not member.isfile() and not member.isdir():
                    fail(f"special file not allowed: {member.name!r}")
            for member in members:
                rel = check_name(member.name, strip)
                if rel is None:
                    continue
                if member.issym() or member.islnk():
                    fail(f"link not allowed: {member.name!r}")
                if not member.isfile():
                    if member.isdir():
                        continue
                    fail(f"special file not allowed: {member.name!r}")
                account(rel)
                target = target_for(rel)
                os.makedirs(os.path.dirname(target), exist_ok=True)
                src = tf.extractfile(member)
                if src is None:
                    fail(f"cannot read member: {member.name!r}")
                with src:
                    total += write_stream(src, target, MAX_BYTES - total)
    else:
        print("error: unsupported archive format (expected .zip or .tar.gz)", file=sys.stderr)
        sys.exit(2)

    if count == 0:
        fail("archive contains no files")
    print(f"OK: extracted {count} files, {total} bytes to {dest}")


def main(argv):
    strip = 0
    positional = []
    i = 0
    while i < len(argv):
        if argv[i] == "--strip-components":
            i += 1
            if i >= len(argv):
                print("usage error: --strip-components needs a value", file=sys.stderr)
                return 2
            strip = int(argv[i])
        elif argv[i].startswith("--"):
            print(f"usage error: unknown flag {argv[i]}", file=sys.stderr)
            return 2
        else:
            positional.append(argv[i])
        i += 1
    if len(positional) != 2:
        print("usage: safe-extract.py <archive> <dest-dir> [--strip-components N]", file=sys.stderr)
        return 2
    try:
        extract(positional[0], positional[1], strip)
    except (OSError, zipfile.BadZipFile, tarfile.TarError) as e:
        print(f"error: {e}", file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
