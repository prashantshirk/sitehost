#!/usr/bin/env node
// preset-commands.mjs — the ONLY build commands the platform will run.
//
// Users pick a framework preset; they never supply arbitrary shell commands.
// This module maps preset + package manager (+ which lockfiles exist) to
// fixed install/build argument arrays and an output-directory rule. It is
// imported by local tests and executed by the builder workflow:
//
//   node preset-commands.mjs --preset react-vite --package-manager npm \
//        --root <project-root-dir>            # prints JSON plan
//   node preset-commands.mjs --preset angular --root <dir> --resolve-output
//                                             # prints the output dir path
//
// Exit codes: 0 ok, 2 usage/unknown preset, 1 output dir not found.

import { existsSync, lstatSync, readdirSync, realpathSync, statSync } from "node:fs";
import { join, resolve, sep } from "node:path";
import { fileURLToPath } from "node:url";

export const PRESETS = {
  // Plain HTML/CSS/JS: no install, no build; the root dir itself is output.
  plain: { needsInstall: false, buildScript: null, output: "." },
  // Vite-based presets and Astro all emit dist/ with their default config.
  'react-vite': { needsInstall: true, buildScript: "build", output: "dist" },
  'vue-vite': { needsInstall: true, buildScript: "build", output: "dist" },
  'svelte-vite': { needsInstall: true, buildScript: "build", output: "dist" },
  astro: { needsInstall: true, buildScript: "build", output: "dist" },
  // Angular's application builder emits dist/<project>/browser/.
  angular: { needsInstall: true, buildScript: "build", output: "dist/*/browser" },
};

export const PACKAGE_MANAGERS = ["npm", "pnpm", "yarn"];
const LOCKFILES = { npm: "package-lock.json", pnpm: "pnpm-lock.yaml", yarn: "yarn.lock" };

/**
 * Resolve a preset to a concrete plan.
 * @param {{preset:string, packageManager?:string, lockfiles?:string[]}} input
 *   lockfiles: names of lockfiles present in the project root.
 * @returns {{preset:string, packageManager:string|null,
 *            install:string[]|null, build:string[]|null,
 *            output:string, frozenLockfile:boolean, warnings:string[]}}
 */
export function resolvePreset({ preset, packageManager = "npm", lockfiles = [] }) {
  const def = PRESETS[preset];
  if (!def) throw new Error(`unknown framework preset: ${preset}`);
  const warnings = [];
  if (!def.needsInstall) {
    return { preset, packageManager: null, install: null, build: null, output: def.output, frozenLockfile: false, warnings };
  }
  if (!PACKAGE_MANAGERS.includes(packageManager)) {
    throw new Error(`unknown package manager: ${packageManager}`);
  }
  const hasLock = lockfiles.includes(LOCKFILES[packageManager]);
  let install;
  if (packageManager === "npm") {
    // npm ci requires a lockfile and installs exactly from it.
    install = hasLock ? ["npm", "ci", "--no-audit", "--no-fund"] : ["npm", "install", "--no-audit", "--no-fund"];
  } else if (packageManager === "pnpm") {
    install = hasLock ? ["pnpm", "install", "--frozen-lockfile"] : ["pnpm", "install", "--no-frozen-lockfile"];
  } else {
    // Yarn classic uses --frozen-lockfile, Yarn Berry uses --immutable.
    // --immutable is rejected by classic; classic is still common in the
    // wild, so pick by lockfile presence and let Berry projects pin via
    // package.json "packageManager" + corepack. Berry without a lockfile
    // falls back to a plain install.
    install = hasLock ? ["yarn", "install", "--frozen-lockfile"] : ["yarn", "install"];
  }
  if (!hasLock) {
    warnings.push(
      `no ${LOCKFILES[packageManager]} found; installing without a frozen lockfile (build is not reproducible)`,
    );
  }
  const build =
    packageManager === "npm"
      ? ["npm", "run", def.buildScript]
      : [packageManager, "run", def.buildScript];
  return { preset, packageManager, install, build, output: def.output, frozenLockfile: hasLock, warnings };
}

/**
 * Resolve the output rule to a real directory under root.
 * Handles the Angular dist/*\/browser glob: exactly one match is required
 * (zero = build produced nothing; more than one = ambiguous project).
 */
export function resolveOutputDir(root, outputRule) {
  if (outputRule === ".") return resolve(root);
  if (!outputRule.includes("*")) {
    const dir = join(root, outputRule);
    if (existsSync(dir) && lstatSync(dir).isSymbolicLink()) {
      throw new Error(`output directory must not be a symlink: ${outputRule}`);
    }
    if (!existsSync(dir) || !statSync(dir).isDirectory()) {
      throw new Error(`expected output directory not found: ${outputRule} (did the build succeed and use default output settings?)`);
    }
    const real = realpathSync(dir);
    const rootReal = realpathSync(root);
    if (real !== rootReal && !real.startsWith(rootReal + sep)) {
      throw new Error(`output directory escapes project root: ${outputRule}`);
    }
    return real;
  }
  // Only supported glob shape: dist/*/browser
  const [head, , tail] = outputRule.split("/");
  const headDir = join(root, head);
  if (!existsSync(headDir)) throw new Error(`expected output directory not found: ${outputRule}`);
  const matches = readdirSync(headDir, { withFileTypes: true })
    .filter((e) => e.isDirectory())
    .map((e) => join(headDir, e.name, tail))
    .filter((p) => existsSync(p) && statSync(p).isDirectory());
  if (matches.length === 0) throw new Error(`expected output directory not found: ${outputRule}`);
  if (matches.length > 1) {
    throw new Error(`ambiguous output: ${matches.length} directories match ${outputRule}; build a single Angular project`);
  }
  return resolve(matches[0]);
}

function parseArgs(argv) {
  const args = {};
  for (let i = 0; i < argv.length; i += 1) {
    const a = argv[i];
    if (a === "--preset") args.preset = argv[++i];
    else if (a === "--package-manager") args.packageManager = argv[++i];
    else if (a === "--root") args.root = argv[++i];
    else if (a === "--resolve-output") args.resolveOutput = true;
    else throw new Error(`unknown argument: ${a}`);
  }
  if (!args.preset) throw new Error("--preset is required");
  if (!args.root) throw new Error("--root is required");
  return args;
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  let args;
  try {
    args = parseArgs(process.argv.slice(2));
  } catch (e) {
    console.error(`usage error: ${e.message}`);
    process.exit(2);
  }
  try {
    const lockfiles = Object.values(LOCKFILES).filter((f) => existsSync(join(args.root, f)));
    const plan = resolvePreset({ preset: args.preset, packageManager: args.packageManager, lockfiles });
    if (args.resolveOutput) {
      console.log(resolveOutputDir(args.root, plan.output));
    } else {
      console.log(JSON.stringify({ ...plan, lockfiles }, null, 2));
    }
  } catch (e) {
    console.error(`error: ${e.message}`);
    process.exit(e.message.startsWith("unknown") ? 2 : 1);
  }
}
