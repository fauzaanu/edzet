#!/usr/bin/env node
/**
 * Stages the Electron app payload (`package.json`, `dist/`, and production-only
 * `node_modules/`) into a target `resources/app` directory, and resolves the
 * pinned Electron version from `electron/package-lock.json` (falling back to
 * `electron/package.json`).
 *
 * Shared by both `build/windows/package.sh` and `build/windows/build.ps1` so
 * CI/cross-packaging and native Windows local builds stay 100% in sync and
 * refuse dev-only packages (`electron`, `typescript`, `resedit`, `pe-library`,
 * `@types/*`).
 *
 * Usage:
 *   node build/windows/stage-app.mjs \
 *     --electron-dir electron \
 *     --out release/Edzet-windows-amd64/resources/app
 *
 *   node build/windows/stage-app.mjs \
 *     --print-electron-version \
 *     [--electron-dir electron]
 */

import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);

export const FORBIDDEN_PROD_PACKAGES = new Set([
  'electron',
  'typescript',
  'resedit',
  'pe-library',
]);

export function isForbiddenProdPackage(name) {
  if (typeof name !== 'string') {
    return false;
  }
  return FORBIDDEN_PROD_PACKAGES.has(name) || name.startsWith('@types/');
}

function validatePackageName(name) {
  if (typeof name !== 'string' || name.length === 0) {
    throw new Error(`Invalid package name: ${JSON.stringify(name)}`);
  }
  if (name.includes('\\') || name.includes('\0') || path.isAbsolute(name)) {
    throw new Error(`Unsafe package name: ${name}`);
  }
  const segments = name.split('/');
  if (segments.length > 2) {
    throw new Error(`Unsupported package name: ${name}`);
  }
  for (const seg of segments) {
    if (!seg || seg === '.' || seg === '..') {
      throw new Error(`Unsafe package name segment in: ${name}`);
    }
  }
  return segments;
}

/**
 * Resolves the exact pinned Electron version from `package-lock.json` in
 * `electronDir`, falling back to `package.json` if the lockfile is absent.
 */
export function resolveElectronVersion(electronDir) {
  const electronRoot = path.resolve(electronDir);
  const lockPath = path.join(electronRoot, 'package-lock.json');
  const pkgPath = path.join(electronRoot, 'package.json');

  let ver = '';
  if (fs.existsSync(lockPath)) {
    const lock = JSON.parse(fs.readFileSync(lockPath, 'utf8'));
    ver =
      (lock.packages &&
        lock.packages['node_modules/electron'] &&
        lock.packages['node_modules/electron'].version) ||
      '';
  }
  if (!ver && fs.existsSync(pkgPath)) {
    const pkg = JSON.parse(fs.readFileSync(pkgPath, 'utf8'));
    ver =
      (pkg.devDependencies && pkg.devDependencies.electron) ||
      (pkg.dependencies && pkg.dependencies.electron) ||
      '';
    ver = String(ver).replace(/^[~^=v]+/, '');
  }
  if (!/^[0-9]+\.[0-9]+\.[0-9]+([-.][0-9A-Za-z.]+)?$/.test(ver)) {
    throw new Error(
      `Unable to resolve Electron version from ${pkgPath} (got ${JSON.stringify(ver)})`,
    );
  }
  return ver;
}

/**
 * Stages `package.json`, `dist/`, and transitively resolved production
 * dependencies from `electronDir` into `destDir`.
 */
export function stageElectronApp(options) {
  const { electronDir, destDir } = options ?? {};
  if (!electronDir) {
    throw new Error('stageElectronApp requires electronDir');
  }
  if (!destDir) {
    throw new Error('stageElectronApp requires destDir');
  }

  const electronRoot = path.resolve(electronDir);
  const outDir = path.resolve(destDir);
  const pkgPath = path.join(electronRoot, 'package.json');
  const srcDist = path.join(electronRoot, 'dist');
  const srcMain = path.join(srcDist, 'main.js');
  const srcModules = path.join(electronRoot, 'node_modules');
  const destModules = path.join(outDir, 'node_modules');

  if (!fs.existsSync(pkgPath)) {
    throw new Error(`Missing Electron package.json: ${pkgPath}`);
  }
  if (!fs.existsSync(srcDist) || !fs.statSync(srcDist).isDirectory()) {
    throw new Error(`Missing Electron dist directory: ${srcDist}`);
  }
  if (!fs.existsSync(srcMain)) {
    throw new Error(`Missing built Electron entrypoint: ${srcMain}`);
  }

  const pkg = JSON.parse(fs.readFileSync(pkgPath, 'utf8'));

  const queue = [];
  for (const name of Object.keys(pkg.dependencies || {})) {
    queue.push({ name, optional: false, parentDir: null });
  }
  for (const name of Object.keys(pkg.optionalDependencies || {})) {
    queue.push({ name, optional: true, parentDir: null });
  }

  const visitedHoisted = new Set();
  const scannedDirs = new Set();
  const copyPlan = [];

  while (queue.length > 0) {
    const { name, optional, parentDir } = queue.shift();
    const segments = validatePackageName(name);

    if (isForbiddenProdPackage(name)) {
      throw new Error(`Refusing to bundle dev-only dependency: ${name}`);
    }

    // Prefer a nested dependency inside its parent package if npm did not hoist it;
    // nested directories are copied along with their parent, but we still scan
    // their manifests to enforce the dev-dependency allowlist and collect hoisted
    // transitive dependencies.
    let resolvedDir = null;
    if (parentDir) {
      const nestedCandidate = path.join(parentDir, 'node_modules', ...segments);
      if (fs.existsSync(nestedCandidate)) {
        resolvedDir = nestedCandidate;
      }
    }

    if (!resolvedDir) {
      if (visitedHoisted.has(name)) {
        continue;
      }
      const hoistedCandidate = path.join(srcModules, ...segments);
      if (!fs.existsSync(hoistedCandidate)) {
        if (optional) {
          continue;
        }
        throw new Error(`Missing production dependency in electron/node_modules: ${name}`);
      }
      resolvedDir = hoistedCandidate;
      visitedHoisted.add(name);
      copyPlan.push({
        name,
        srcDir: resolvedDir,
        dstDir: path.join(destModules, ...segments),
      });
    }

    if (scannedDirs.has(resolvedDir)) {
      continue;
    }
    scannedDirs.add(resolvedDir);

    const depPkgPath = path.join(resolvedDir, 'package.json');
    if (fs.existsSync(depPkgPath)) {
      const depPkg = JSON.parse(fs.readFileSync(depPkgPath, 'utf8'));
      for (const child of Object.keys(depPkg.dependencies || {})) {
        queue.push({ name: child, optional: false, parentDir: resolvedDir });
      }
      for (const child of Object.keys(depPkg.optionalDependencies || {})) {
        queue.push({ name: child, optional: true, parentDir: resolvedDir });
      }
    }
  }

  fs.mkdirSync(outDir, { recursive: true });
  fs.rmSync(path.join(outDir, 'dist'), { recursive: true, force: true });
  fs.rmSync(destModules, { recursive: true, force: true });

  fs.copyFileSync(pkgPath, path.join(outDir, 'package.json'));
  fs.cpSync(srcDist, path.join(outDir, 'dist'), {
    recursive: true,
    dereference: true,
  });

  for (const item of copyPlan) {
    fs.mkdirSync(path.dirname(item.dstDir), { recursive: true });
    fs.cpSync(item.srcDir, item.dstDir, {
      recursive: true,
      dereference: true,
    });
  }

  const outPkg = path.join(outDir, 'package.json');
  const outMain = path.join(outDir, 'dist', 'main.js');
  if (!fs.existsSync(outPkg) || !fs.existsSync(outMain)) {
    throw new Error(`Staged Electron app is incomplete in ${outDir}`);
  }

  return {
    destDir: outDir,
    stagedPackages: Array.from(visitedHoisted).sort(),
  };
}

function parseCliArgs(argv) {
  const args = {
    electronDir: path.resolve(__dirname, '../../electron'),
    destDir: '',
    printElectronVersion: false,
    help: false,
  };
  for (let i = 0; i < argv.length; i += 1) {
    const flag = argv[i];
    if (flag === '--help' || flag === '-h') {
      args.help = true;
      continue;
    }
    if (flag === '--print-electron-version') {
      args.printElectronVersion = true;
      continue;
    }
    const next = argv[i + 1];
    if (!next || next.startsWith('--')) {
      throw new Error(`Missing value for argument ${flag}`);
    }
    i += 1;
    switch (flag) {
      case '--electron-dir':
        args.electronDir = next;
        break;
      case '--out':
        args.destDir = next;
        break;
      default:
        throw new Error(`Unknown argument: ${flag}`);
    }
  }
  return args;
}

const isDirectExecution =
  process.argv[1] && path.resolve(process.argv[1]) === path.resolve(__filename);

if (isDirectExecution) {
  try {
    const cli = parseCliArgs(process.argv.slice(2));
    if (cli.help) {
      console.log(
        'Usage:\n' +
          '  node build/windows/stage-app.mjs [--electron-dir electron] --out <dest-dir>\n' +
          '  node build/windows/stage-app.mjs --print-electron-version [--electron-dir electron]',
      );
      process.exit(0);
    }
    if (cli.printElectronVersion) {
      process.stdout.write(resolveElectronVersion(cli.electronDir));
      process.exit(0);
    }
    const result = stageElectronApp(cli);
    const list = result.stagedPackages.length > 0 ? result.stagedPackages.join(', ') : 'none';
    console.log(
      `Staged Electron app into ${result.destDir} (${result.stagedPackages.length} production packages: ${list})`,
    );
  } catch (err) {
    console.error(`[stage-app] ${err instanceof Error ? err.message : String(err)}`);
    process.exit(1);
  }
}
