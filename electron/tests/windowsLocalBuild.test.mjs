import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { fileURLToPath } from 'node:url';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const repoRoot = path.resolve(__dirname, '../..');

const STAGE_APP_CLI = path.join(repoRoot, 'build/windows/stage-app.mjs');
const BUILD_PS1 = path.join(repoRoot, 'build/windows/build.ps1');
const PACKAGE_SH = path.join(repoRoot, 'build/windows/package.sh');
const ELECTRON_DIR = path.join(repoRoot, 'electron');

const {
  FORBIDDEN_PROD_PACKAGES,
  isForbiddenProdPackage,
  resolveElectronVersion,
  stageElectronApp,
} = await import('../../build/windows/stage-app.mjs');

function makeSyntheticElectronDir(root, { pkg, modules = {}, distFiles = { 'main.js': 'console.log("ok");\n' } }) {
  fs.mkdirSync(path.join(root, 'dist'), { recursive: true });
  fs.mkdirSync(path.join(root, 'node_modules'), { recursive: true });
  fs.writeFileSync(path.join(root, 'package.json'), JSON.stringify(pkg, null, 2) + '\n', 'utf8');
  for (const [rel, content] of Object.entries(distFiles)) {
    const abs = path.join(root, 'dist', rel);
    fs.mkdirSync(path.dirname(abs), { recursive: true });
    fs.writeFileSync(abs, content, 'utf8');
  }
  for (const [modName, modSpec] of Object.entries(modules)) {
    const modDir = path.join(root, 'node_modules', ...modName.split('/'));
    fs.mkdirSync(modDir, { recursive: true });
    fs.writeFileSync(
      path.join(modDir, 'package.json'),
      JSON.stringify({ name: modName, version: '1.0.0', ...modSpec.pkg }, null, 2) + '\n',
      'utf8',
    );
    fs.writeFileSync(
      path.join(modDir, 'index.js'),
      modSpec.indexJs ?? `module.exports = ${JSON.stringify(modName)};\n`,
      'utf8',
    );
    if (modSpec.nested) {
      for (const [nestedName, nestedSpec] of Object.entries(modSpec.nested)) {
        const nestedDir = path.join(modDir, 'node_modules', ...nestedName.split('/'));
        fs.mkdirSync(nestedDir, { recursive: true });
        fs.writeFileSync(
          path.join(nestedDir, 'package.json'),
          JSON.stringify({ name: nestedName, version: '1.0.0', ...nestedSpec.pkg }, null, 2) + '\n',
          'utf8',
        );
        fs.writeFileSync(path.join(nestedDir, 'index.js'), 'module.exports = {};\n', 'utf8');
      }
    }
  }
}

test('stageElectronApp stages real electron/ package.json, dist/, and production-only node_modules', () => {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-stage-real-'));
  const destDir = path.join(tmpDir, 'resources', 'app');
  try {
    const result = stageElectronApp({ electronDir: ELECTRON_DIR, destDir });
    assert.equal(result.destDir, destDir);
    assert.deepEqual(result.stagedPackages, ['ws']);

    assert.equal(fs.existsSync(path.join(destDir, 'package.json')), true);
    assert.equal(fs.existsSync(path.join(destDir, 'dist', 'main.js')), true);
    assert.equal(fs.existsSync(path.join(destDir, 'node_modules', 'ws', 'package.json')), true);

    const stagedModules = fs.readdirSync(path.join(destDir, 'node_modules'));
    assert.deepEqual(stagedModules, ['ws']);
    for (const forbidden of ['electron', 'typescript', 'resedit', 'pe-library', '@types']) {
      assert.equal(
        fs.existsSync(path.join(destDir, 'node_modules', forbidden)),
        false,
        `dev-only package must not be staged: ${forbidden}`,
      );
    }

    // Exercise CLI mode end-to-end as well.
    const cliDest = path.join(tmpDir, 'cli-app');
    const stdout = execFileSync(
      process.execPath,
      [STAGE_APP_CLI, '--electron-dir', ELECTRON_DIR, '--out', cliDest],
      { encoding: 'utf8' },
    );
    assert.match(stdout, /Staged Electron app into/);
    assert.equal(fs.existsSync(path.join(cliDest, 'package.json')), true);
    assert.equal(fs.existsSync(path.join(cliDest, 'dist', 'main.js')), true);
    assert.equal(fs.existsSync(path.join(cliDest, 'node_modules', 'ws', 'package.json')), true);
    assert.equal(fs.existsSync(path.join(cliDest, 'node_modules', 'resedit')), false);
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});

test('stageElectronApp resolves transitive, scoped, nested, and optional dependencies and clears stale output', () => {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-stage-synth-'));
  const fakeElectron = path.join(tmpDir, 'electron');
  const destDir = path.join(tmpDir, 'out');
  try {
    makeSyntheticElectronDir(fakeElectron, {
      pkg: {
        name: 'edzet-test',
        version: '0.1.0',
        dependencies: {
          'prod-root': '^1.0.0',
          '@scope/helper': '^1.0.0',
        },
        devDependencies: {
          electron: '^45.8.2',
          resedit: '^3.1.1',
          typescript: '^5.8.3',
          '@types/node': '^22.0.0',
        },
      },
      modules: {
        'prod-root': {
          pkg: {
            dependencies: {
              'hoisted-leaf': '^1.0.0',
              'nested-only': '^1.0.0',
            },
            optionalDependencies: {
              'missing-optional-native': '^1.0.0',
            },
          },
          nested: {
            'nested-only': {
              pkg: { dependencies: { 'nested-transitive-hoisted': '^1.0.0' } },
            },
          },
        },
        'hoisted-leaf': { pkg: {} },
        'nested-transitive-hoisted': { pkg: {} },
        '@scope/helper': { pkg: {} },
        electron: { pkg: {} },
        resedit: { pkg: {} },
        typescript: { pkg: {} },
        '@types/node': { pkg: {} },
      },
    });

    // Seed stale files that must be cleaned when staging.
    fs.mkdirSync(path.join(destDir, 'dist'), { recursive: true });
    fs.mkdirSync(path.join(destDir, 'node_modules', 'stale-pkg'), { recursive: true });
    fs.writeFileSync(path.join(destDir, 'dist', 'stale.js'), 'stale', 'utf8');
    fs.writeFileSync(path.join(destDir, 'node_modules', 'stale-pkg', 'index.js'), 'stale', 'utf8');

    const result = stageElectronApp({ electronDir: fakeElectron, destDir });
    assert.deepEqual(result.stagedPackages, [
      '@scope/helper',
      'hoisted-leaf',
      'nested-transitive-hoisted',
      'prod-root',
    ]);

    assert.equal(fs.existsSync(path.join(destDir, 'dist', 'main.js')), true);
    assert.equal(fs.existsSync(path.join(destDir, 'dist', 'stale.js')), false);
    assert.equal(fs.existsSync(path.join(destDir, 'node_modules', 'stale-pkg')), false);
    assert.equal(fs.existsSync(path.join(destDir, 'node_modules', '@scope', 'helper', 'index.js')), true);
    assert.equal(fs.existsSync(path.join(destDir, 'node_modules', 'prod-root', 'node_modules', 'nested-only', 'index.js')), true);
    assert.equal(fs.existsSync(path.join(destDir, 'node_modules', 'nested-transitive-hoisted', 'index.js')), true);
    assert.equal(fs.existsSync(path.join(destDir, 'node_modules', 'electron')), false);
    assert.equal(fs.existsSync(path.join(destDir, 'node_modules', 'resedit')), false);
    assert.equal(fs.existsSync(path.join(destDir, 'node_modules', 'typescript')), false);
    assert.equal(fs.existsSync(path.join(destDir, 'node_modules', '@types')), false);
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});

test('stageElectronApp refuses direct and transitive dev-only dependencies (electron, resedit, typescript, pe-library, @types/*)', () => {
  assert.equal(FORBIDDEN_PROD_PACKAGES.has('electron'), true);
  assert.equal(FORBIDDEN_PROD_PACKAGES.has('resedit'), true);
  assert.equal(FORBIDDEN_PROD_PACKAGES.has('typescript'), true);
  assert.equal(FORBIDDEN_PROD_PACKAGES.has('pe-library'), true);
  assert.equal(isForbiddenProdPackage('@types/node'), true);
  assert.equal(isForbiddenProdPackage('ws'), false);

  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-stage-reject-'));
  try {
    for (const forbidden of ['electron', 'resedit', 'typescript', 'pe-library', '@types/node']) {
      const caseDir = path.join(tmpDir, `direct-${forbidden.replace('/', '_')}`);
      const outDir = path.join(caseDir, 'out');
      makeSyntheticElectronDir(path.join(caseDir, 'electron'), {
        pkg: {
          name: 'bad-direct',
          dependencies: { [forbidden]: '^1.0.0' },
        },
        modules: { [forbidden]: { pkg: {} } },
      });
      assert.throws(
        () => stageElectronApp({ electronDir: path.join(caseDir, 'electron'), destDir: outDir }),
        new RegExp(`Refusing to bundle dev-only dependency: ${forbidden.replace('/', '\\/')}`),
      );
      assert.equal(fs.existsSync(outDir), false, 'failed staging must not leave partial output');
    }

    // Transitive forbidden dependency must also be rejected.
    const transDir = path.join(tmpDir, 'transitive-resedit');
    makeSyntheticElectronDir(path.join(transDir, 'electron'), {
      pkg: {
        name: 'bad-transitive',
        dependencies: { 'wrapper-pkg': '^1.0.0' },
      },
      modules: {
        'wrapper-pkg': { pkg: { dependencies: { resedit: '^3.1.1' } } },
        resedit: { pkg: {} },
      },
    });
    assert.throws(
      () =>
        stageElectronApp({
          electronDir: path.join(transDir, 'electron'),
          destDir: path.join(transDir, 'out'),
        }),
      /Refusing to bundle dev-only dependency: resedit/,
    );

    // Missing required production dependency must fail clearly.
    const missingDir = path.join(tmpDir, 'missing-dep');
    makeSyntheticElectronDir(path.join(missingDir, 'electron'), {
      pkg: {
        name: 'missing-dep',
        dependencies: { 'does-not-exist': '^1.0.0' },
      },
      modules: {},
    });
    assert.throws(
      () =>
        stageElectronApp({
          electronDir: path.join(missingDir, 'electron'),
          destDir: path.join(missingDir, 'out'),
        }),
      /Missing production dependency in electron\/node_modules: does-not-exist/,
    );
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});

test('resolveElectronVersion resolves pinned lockfile version and supports CLI --print-electron-version', () => {
  const expectedLock = JSON.parse(
    fs.readFileSync(path.join(ELECTRON_DIR, 'package-lock.json'), 'utf8'),
  ).packages['node_modules/electron'].version;

  assert.equal(resolveElectronVersion(ELECTRON_DIR), expectedLock);

  const cliVersion = execFileSync(
    process.execPath,
    [STAGE_APP_CLI, '--print-electron-version', '--electron-dir', ELECTRON_DIR],
    { encoding: 'utf8' },
  ).trim();
  assert.equal(cliVersion, expectedLock);

  // Fallback to package.json when lockfile is absent.
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-elver-'));
  try {
    fs.writeFileSync(
      path.join(tmpDir, 'package.json'),
      JSON.stringify({ devDependencies: { electron: '^46.1.0-beta.2' } }),
      'utf8',
    );
    assert.equal(resolveElectronVersion(tmpDir), '46.1.0-beta.2');
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});

test('build/windows/build.ps1 is PS 5.1+ compatible ASCII and implements all required flags and safety checks', () => {
  const ps1 = fs.readFileSync(BUILD_PS1, 'utf8');

  // Pure 7-bit ASCII guarantees identical parsing in Windows PowerShell 5.1 (no UTF-8 BOM traps).
  for (let i = 0; i < ps1.length; i += 1) {
    const code = ps1.charCodeAt(i);
    assert.ok(
      code === 0x09 || code === 0x0a || code === 0x0d || (code >= 0x20 && code <= 0x7e),
      `build.ps1 must stay pure 7-bit ASCII for PowerShell 5.1 compatibility (found U+${code.toString(16)} at index ${i})`,
    );
  }

  // Must not rely on PowerShell 7-only operators (??, &&, ||).
  assert.equal(/\?\?/.test(ps1), false, 'build.ps1 must not use PowerShell 7-only ?? operator');
  assert.equal(/&&|\|\|/.test(ps1), false, 'build.ps1 must not use PowerShell 7-only && or || chain operators');

  // Required flags / parameters.
  for (const paramPattern of [
    /\[ValidateSet\('auto',\s*'amd64',\s*'arm64'\)\]\s*\[string\]\$Arch\s*=\s*'auto'/,
    /\[switch\]\$SkipFrontend/,
    /\[switch\]\$SkipGo/,
    /\[string\]\$PrebuiltCore\s*=\s*''/,
    /\[switch\]\$CleanDeps/,
    /\[switch\]\$Test/,
    /\[switch\]\$Zip/,
    /\[switch\]\$Run/,
    /\[switch\]\$CleanProfile/,
  ]) {
    assert.match(ps1, paramPattern);
  }

  // Shared helpers & layout parity with package.sh.
  assert.match(ps1, /build\\windows\\stage-app\.mjs/);
  assert.match(ps1, /--print-electron-version/);
  assert.match(ps1, /build\\windows\\patch-pe\.mjs/);
  assert.match(ps1, /--verify/);
  assert.match(ps1, /--expect-icon/);
  assert.match(ps1, /--expect-original-filename/);
  assert.match(ps1, /default_app\.asar/);
  assert.match(ps1, /electron\\node_modules\\electron\\dist/);
  assert.match(ps1, /SHASUMS256\.txt/);
  assert.match(ps1, /Get-FileHash\s+-LiteralPath/);
  assert.match(ps1, /\$env:GOOS\s*=\s*'windows'/);
  assert.match(ps1, /\$env:CGO_ENABLED\s*=\s*'0'/);
  assert.match(ps1, /'\.\/cmd\/edzet'/);

  // Actionable Go install hint + isolated test profile + targeted tests + lock check.
  assert.match(ps1, /winget install -e --id GoLang\.Go/);
  assert.match(ps1, /edzet-local-dev/);
  assert.match(ps1, /EDZET_DATA_DIR/);
  assert.match(ps1, /EDZET_USER_DATA/);
  assert.match(ps1, /EDZET_VAULT_DIR/);
  assert.match(ps1, /\.\/internal\/browser\/\.\.\./);
  assert.match(ps1, /\.\/internal\/canvas\/\.\.\./);
  assert.match(ps1, /\.\/internal\/app\/\.\.\./);
  assert.match(ps1, /\.\/internal\/desktop\/\.\.\./);
  assert.match(ps1, /Assert-TargetNotLocked/);
  assert.match(ps1, /FileShare\]::None/);
  assert.match(ps1, /Tls12/);

  // Basic balanced brace check outside single/double quoted strings and comments.
  let braceDepth = 0;
  let inBlockComment = false;
  for (const rawLine of ps1.split(/\r?\n/)) {
    const line = rawLine.trim();
    if (line.startsWith('<#')) {
      inBlockComment = true;
      continue;
    }
    if (inBlockComment) {
      if (line.includes('#>')) inBlockComment = false;
      continue;
    }
    if (line.startsWith('#')) continue;
    let inSingle = false;
    let inDouble = false;
    for (let i = 0; i < rawLine.length; i += 1) {
      const ch = rawLine[i];
      if (ch === '`' && inDouble) {
        i += 1;
        continue;
      }
      if (ch === "'" && !inDouble) {
        inSingle = !inSingle;
      } else if (ch === '"' && !inSingle) {
        inDouble = !inDouble;
      } else if (!inSingle && !inDouble) {
        if (ch === '#') break;
        if (ch === '{') braceDepth += 1;
        else if (ch === '}') braceDepth -= 1;
      }
    }
    assert.ok(braceDepth >= 0, `Unmatched closing brace in build.ps1 on line: ${rawLine}`);
  }
  assert.equal(braceDepth, 0, 'Unbalanced curly braces in build/windows/build.ps1');
});

test('build/windows/package.sh passes sh -n and shares build/windows/stage-app.mjs', () => {
  try {
    execFileSync('sh', ['-n', PACKAGE_SH], { stdio: 'pipe' });
  } catch (err) {
    // Plain Windows PowerShell environments may not have POSIX sh on PATH.
    if (!(process.platform === 'win32' && err && err.code === 'ENOENT')) {
      throw err;
    }
  }
  const shSrc = fs.readFileSync(PACKAGE_SH, 'utf8');
  assert.match(shSrc, /node build\/windows\/stage-app\.mjs --electron-dir electron --out "\$1"/);
  assert.match(shSrc, /node build\/windows\/stage-app\.mjs --print-electron-version --electron-dir electron/);
  assert.equal(shSrc.includes('const forbidden = new Set'), false, 'package.sh should not duplicate stage-app logic');
});

test('electron/package.json exposes build:win wrapper and AGENTS.md matches GEMINI.md', () => {
  const pkg = JSON.parse(fs.readFileSync(path.join(ELECTRON_DIR, 'package.json'), 'utf8'));
  assert.equal(
    pkg.scripts?.['build:win'],
    'powershell -ExecutionPolicy Bypass -File ../build/windows/build.ps1',
  );
  const agents = fs.readFileSync(path.join(repoRoot, 'AGENTS.md'));
  const gemini = fs.readFileSync(path.join(repoRoot, 'GEMINI.md'));
  assert.equal(Buffer.compare(agents, gemini), 0, 'AGENTS.md and GEMINI.md must stay byte-identical');
});
