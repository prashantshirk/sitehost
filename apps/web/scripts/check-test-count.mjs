#!/usr/bin/env node
// Test-count gate: the suite must not silently shrink. Floors are the
// counts when this gate was added; raise them when adding tests, never
// lower them to make a deletion pass.
import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';

const MIN_FILES = 20;
const MIN_TESTS = 131;
const srcDir = fileURLToPath(new URL('../src', import.meta.url));

function walk(dir) {
  return readdirSync(dir).flatMap((name) => {
    const path = join(dir, name);
    return statSync(path).isDirectory() ? walk(path) : [path];
  });
}

const testFiles = walk(srcDir).filter((p) => /\.test\.tsx?$/.test(p));
let testCount = 0;
for (const file of testFiles) {
  const text = readFileSync(file, 'utf8');
  testCount += (text.match(/^\s*(it|test)(\.\w+)?\s*\(/gm) ?? []).length;
}

if (testFiles.length < MIN_FILES || testCount < MIN_TESTS) {
  console.error(
    `test-count gate FAILED: ${testFiles.length} test files (min ${MIN_FILES}), ` +
    `${testCount} tests (min ${MIN_TESTS}). Tests were deleted; restore them ` +
    `or raise the floor deliberately in scripts/check-test-count.mjs.`,
  );
  process.exit(1);
}
console.log(`test-count gate ok: ${testFiles.length} files, ${testCount} tests (min ${MIN_FILES}/${MIN_TESTS})`);
