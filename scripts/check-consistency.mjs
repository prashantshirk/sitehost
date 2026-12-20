#!/usr/bin/env node
// Structural consistency checks (OPS-03 docs-match-code, ARCH-04
// build/publish separation). No deps. Exit nonzero with clear messages.
// Encode lessons in structure: these invariants were once only prose.
import { existsSync, readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");
const read = (p) => readFileSync(join(root, p), "utf8");
const failures = [];
const fail = (msg) => failures.push(msg);
const ok = (msg) => console.log(`ok: ${msg}`);

// --- 1. Every env var read in config.go is documented in an example file ---
const config = read("internal/config/config.go");
const envVars = new Set();
for (const m of config.matchAll(/(?:os\.Getenv|env)\("([A-Z][A-Z0-9_]*)"/g)) {
  envVars.add(m[1]);
}
const exampleText = [".env.example", ".env.vm2.example"]
  .filter((p) => existsSync(join(root, p)))
  .map(read)
  .join("\n");
const documented = new Set();
for (const line of exampleText.split(/\r?\n/)) {
  const m = line.match(/^#?\s*([A-Z][A-Z0-9_]*)=/);
  if (m) documented.add(m[1]);
}
for (const v of [...envVars].sort()) {
  if (!documented.has(v)) {
    fail(`env var ${v} read in internal/config/config.go but missing from .env.example/.env.vm2.example`);
  }
}
if (!failures.length) ok(`all ${envVars.size} config env vars documented in example files`);

// --- 2. Builder workflow: build/publish separation (static proof) ---
const wfPath = "builder/workflows/build-and-publish.yml";
const wf = read(wfPath);

// Split into jobs by 2-space indent under `jobs:`.
const jobs = {};
{
  let inJobs = false;
  let current = null;
  for (const line of wf.split(/\r?\n/)) {
    if (/^jobs:\s*$/.test(line)) { inJobs = true; continue; }
    if (inJobs && /^\S/.test(line)) inJobs = false;
    if (!inJobs) continue;
    const jobMatch = line.match(/^  ([a-z][a-z0-9-]*):\s*$/);
    if (jobMatch) {
      current = jobMatch[1];
      jobs[current] = [];
      continue;
    }
    if (current) jobs[current].push(line);
  }
}
for (const name of ["prepare", "build", "publish"]) {
  if (!jobs[name]) fail(`builder workflow missing '${name}' job`);
}
const jobText = (name) => (jobs[name] ?? []).join("\n");
const permissionsOf = (name) => {
  const perms = {};
  let inPerms = false;
  for (const line of jobs[name] ?? []) {
    if (/^    permissions:\s*$/.test(line)) { inPerms = true; continue; }
    if (inPerms) {
      const m = line.match(/^      ([a-z-]+):\s*([a-z]+)/);
      if (m) perms[m[1]] = m[2];
      else if (/^    \S/.test(line)) break;
    }
  }
  return perms;
};

if (jobs.build) {
  const build = jobText("build");
  const perms = permissionsOf("build");
  if (perms.contents !== "read" || Object.keys(perms).length !== 1) {
    fail(`build job permissions must be exactly {contents: read}, got ${JSON.stringify(perms)}`);
  } else ok("build job permissions are contents:read only");
  for (const forbidden of ["id-token", "secrets.", "secrets:", "publish_token", "PUBLISH_TOKEN", "X-Publish-Token", "ACTIONS_ID_TOKEN"]) {
    // Comments explaining the absence are fine; code lines are not.
    const codeLines = build.split(/\r?\n/).map((l) => l.replace(/\s+#.*$/, "")).filter((l) => !l.trimStart().startsWith("#"));
    if (codeLines.some((l) => l.includes(forbidden))) {
      fail(`build job must not reference '${forbidden}' (untrusted customer code runs there)`);
    }
  }
  if (!failures.some((f) => f.startsWith("build job must not"))) {
    ok("build job has no id-token, secrets, or publish credentials");
  }
}
for (const name of Object.keys(jobs)) {
  const hasIdToken = permissionsOf(name)["id-token"] === "write";
  if (hasIdToken && !["prepare", "publish"].includes(name)) {
    fail(`job '${name}' has id-token: write; only prepare/publish may`);
  }
  if (["prepare", "publish"].includes(name) && !hasIdToken) {
    fail(`job '${name}' should have id-token: write for OIDC`);
  }
}
ok("id-token: write confined to prepare/publish jobs");

// Actions pinned to full 40-char SHAs.
let actionCount = 0;
for (const m of wf.matchAll(/^\s*(?:-\s*)?uses:\s*(\S+)/gm)) {
  actionCount++;
  if (!/^[\w.-]+\/[\w.-]+@[0-9a-f]{40}$/.test(m[1])) {
    fail(`action not pinned to 40-char SHA: ${m[1]}`);
  }
}
if (actionCount === 0) fail("no actions found in builder workflow (parser broken?)");
else if (!failures.some((f) => f.startsWith("action not pinned"))) {
  ok(`all ${actionCount} actions pinned to 40-char SHAs`);
}

// No customer builder workflow in .github/workflows in this repo.
if (existsSync(join(root, ".github/workflows/build-and-publish.yml"))) {
  fail(".github/workflows/build-and-publish.yml exists; builder workflow must live only in builder/workflows/");
} else ok("no builder workflow in .github/workflows");

// --- 3. Docs mention publish hostname + org OAuth claiming ---
for (const doc of ["README.md", "docs/RUNBOOK.md"]) {
  const text = read(doc);
  if (!/publish\.</.test(text)) fail(`${doc} does not mention the publish hostname (publish.<domain>)`);
  if (!/organi[sz]ation/i.test(text) || !/oauth/i.test(text)) {
    fail(`${doc} does not mention organization installation claiming via OAuth`);
  }
}
if (!failures.some((f) => f.includes("does not mention"))) {
  ok("README + RUNBOOK mention publish hostname and org OAuth claiming");
}

// --- Audit docs agree with CSV (single source of truth) ---
{
  const csv = read("audit/requirements_matrix.csv");
  const md = read("audit/REQUIREMENTS_TRACEABILITY_MATRIX.md");
  const csvVerified = (csv.match(/,Verified/g) || []).length;
  const mdVerified = (md.match(/\| Verified/g) || []).length;
  if (csvVerified !== mdVerified) {
    fail(`matrix disagreement: csv verified=${csvVerified} md verified=${mdVerified}`);
  } else {
    ok(`traceability matrix MD/CSV agree (${csvVerified} verified)`);
  }
  // VM1 env must not contain VM2-only secrets.
  const vm1 = read(".env.vm1.example");
  for (const secret of ["SUPABASE", "DATABASE_URL", "GITHUB_APP_PRIVATE", "ENV_ENCRYPTION", "GITHUB_BUILDER_TOKEN", "GITHUB_WEBHOOK"]) {
    if (vm1.includes(secret)) fail(`.env.vm1.example contains VM2 secret ${secret}`);
  }
  ok("VM1 env example contains no VM2 secrets");
}

if (failures.length) {
  console.error(`\nCONSISTENCY CHECK FAILED (${failures.length}):`);
  for (const f of failures) console.error(`  - ${f}`);
  process.exit(1);
}
console.log("CONSISTENCY CHECK PASSED");
