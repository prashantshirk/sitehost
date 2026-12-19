#!/usr/bin/env node
// validate-output.mjs — dependency-free validation of a built static site.
//
// Usage:
//   node validate-output.mjs <dir> [--max-files N] [--max-bytes N]
//                                  [--no-require-index] [--json]
//
// Exit codes: 0 = valid, 1 = validation failed, 2 = usage / IO error.
// Rejects: symlinks (files and directories), special files (fifo/socket/
// device), >max-files files, >max-bytes total bytes, missing root
// index.html, and any entry whose real path escapes the output directory.
// The same checks run in the build job (before upload) and again in the
// publish job (after download), and the publisher re-validates on receipt;
// never trust an earlier stage's verdict alone.

import { lstatSync, readdirSync, realpathSync } from "node:fs";
import { join, resolve, sep } from "node:path";
import { fileURLToPath } from "node:url";

export const DEFAULT_MAX_FILES = 2000;
export const DEFAULT_MAX_BYTES = 100 * 1024 * 1024; // 100 MiB

export function validateOutput(dir, opts = {}) {
  const maxFiles = opts.maxFiles ?? DEFAULT_MAX_FILES;
  const maxBytes = opts.maxBytes ?? DEFAULT_MAX_BYTES;
  const requireIndex = opts.requireIndex ?? true;
  const errors = [];
  let fileCount = 0;
  let totalBytes = 0;
  let hasIndex = false;

  let rootStat;
  try {
    rootStat = lstatSync(dir);
  } catch {
    return { ok: false, fileCount: 0, totalBytes: 0, errors: [`output directory does not exist: ${dir}`] };
  }
  if (rootStat.isSymbolicLink()) {
    return { ok: false, fileCount: 0, totalBytes: 0, errors: [`output directory is a symlink: ${dir}`] };
  }
  if (!rootStat.isDirectory()) {
    return { ok: false, fileCount: 0, totalBytes: 0, errors: [`output path is not a directory: ${dir}`] };
  }
  const rootReal = realpathSync(dir);

  const walk = (abs, rel) => {
    let entries;
    try {
      entries = readdirSync(abs, { withFileTypes: true });
    } catch (e) {
      errors.push(`cannot read directory ${rel || "."}: ${e.message}`);
      return;
    }
    for (const entry of entries) {
      const childAbs = join(abs, entry.name);
      const childRel = rel ? `${rel}/${entry.name}` : entry.name;
      let st;
      try {
        st = lstatSync(childAbs); // lstat: never follow links
      } catch (e) {
        errors.push(`cannot stat ${childRel}: ${e.message}`);
        continue;
      }
      if (st.isSymbolicLink()) {
        errors.push(`symlink not allowed: ${childRel}`);
        continue;
      }
      // Path-escape check: the resolved real path must stay inside root.
      let real;
      try {
        real = realpathSync(childAbs);
      } catch {
        errors.push(`cannot resolve path: ${childRel}`);
        continue;
      }
      if (real !== rootReal && !real.startsWith(rootReal + sep)) {
        errors.push(`path escapes output directory: ${childRel}`);
        continue;
      }
      if (st.isDirectory()) {
        walk(childAbs, childRel);
      } else if (st.isFile()) {
        fileCount += 1;
        totalBytes += st.size;
        if (childRel === "index.html") hasIndex = true;
        if (fileCount > maxFiles) {
          errors.push(`too many files: more than ${maxFiles}`);
          return;
        }
        if (totalBytes > maxBytes) {
          errors.push(`output too large: more than ${maxBytes} bytes`);
          return;
        }
      } else {
        errors.push(`special file not allowed: ${childRel}`);
      }
    }
  };

  walk(resolve(dir), "");

  if (fileCount === 0) errors.push("output directory contains no files");
  if (requireIndex && !hasIndex) errors.push("missing required index.html at output root");

  return { ok: errors.length === 0, fileCount, totalBytes, errors };
}

function parseArgs(argv) {
  const opts = { json: false };
  const positional = [];
  for (let i = 0; i < argv.length; i += 1) {
    const a = argv[i];
    if (a === "--max-files") opts.maxFiles = Number(argv[++i]);
    else if (a === "--max-bytes") opts.maxBytes = Number(argv[++i]);
    else if (a === "--no-require-index") opts.requireIndex = false;
    else if (a === "--json") opts.json = true;
    else if (a.startsWith("--")) throw new Error(`unknown flag: ${a}`);
    else positional.push(a);
  }
  if (positional.length !== 1) throw new Error("expected exactly one <dir> argument");
  if (opts.maxFiles !== undefined && (!Number.isInteger(opts.maxFiles) || opts.maxFiles < 1)) {
    throw new Error("--max-files must be a positive integer");
  }
  if (opts.maxBytes !== undefined && (!Number.isInteger(opts.maxBytes) || opts.maxBytes < 1)) {
    throw new Error("--max-bytes must be a positive integer");
  }
  return { dir: positional[0], opts };
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  let parsed;
  try {
    parsed = parseArgs(process.argv.slice(2));
  } catch (e) {
    console.error(`usage error: ${e.message}`);
    console.error("usage: node validate-output.mjs <dir> [--max-files N] [--max-bytes N] [--no-require-index] [--json]");
    process.exit(2);
  }
  const result = validateOutput(parsed.dir, parsed.opts);
  if (parsed.opts.json) {
    console.log(JSON.stringify(result));
  } else if (result.ok) {
    console.log(`OK: ${result.fileCount} files, ${result.totalBytes} bytes, index.html present`);
  } else {
    for (const err of result.errors) console.error(`INVALID: ${err}`);
    console.error(`checked ${result.fileCount} files, ${result.totalBytes} bytes`);
  }
  process.exit(result.ok ? 0 : 1);
}
