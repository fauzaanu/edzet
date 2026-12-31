import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const repoRoot = path.resolve(__dirname, '../..');
const require = createRequire(import.meta.url);

const {
  DEFAULT_TITLEBAR_OVERLAY_HEIGHT,
  MAX_TITLEBAR_OVERLAY_HEIGHT,
  MIN_TITLEBAR_OVERLAY_HEIGHT,
  WIN32_DARK_TITLEBAR_BG,
  WIN32_DARK_TITLEBAR_SYMBOL,
  WIN32_LIGHT_TITLEBAR_BG,
  WIN32_LIGHT_TITLEBAR_SYMBOL,
  WINDOWS_APP_USER_MODEL_ID,
  buildWindowChromeOptions,
  evaluateWindowOpen,
  normalizeThemeSource,
  normalizeTitleBarOverlayOptions,
  resolveWindowIconPath,
} = require('../dist/main.js');

const {
  inspectPeExecutable,
  loadResEdit,
  parseVersionTuple,
  patchPeExecutable,
  verifyPeExecutable,
} = await import('../../build/windows/patch-pe.mjs');

const EDZET_ICO = path.join(repoRoot, 'build/windows/Edzet.ico');
const PATCH_PE_CLI = path.join(repoRoot, 'build/windows/patch-pe.mjs');

test('WINDOWS_APP_USER_MODEL_ID is com.edzet.app', () => {
  assert.equal(WINDOWS_APP_USER_MODEL_ID, 'com.edzet.app');
});

test('buildWindowChromeOptions configures modern Windows 11 frameless titlebar for dark and light themes', () => {
  const darkMain = buildWindowChromeOptions('win32', true, 'C:\\Edzet\\Edzet.ico', false);
  assert.deepEqual(darkMain, {
    titleBarStyle: 'hidden',
    titleBarOverlay: {
      color: '#141716',
      symbolColor: '#e6ece9',
      height: 32,
    },
    backgroundColor: '#141716',
    autoHideMenuBar: true,
    icon: 'C:\\Edzet\\Edzet.ico',
  });
  assert.equal(darkMain.backgroundColor, WIN32_DARK_TITLEBAR_BG);
  assert.equal(darkMain.titleBarOverlay.symbolColor, WIN32_DARK_TITLEBAR_SYMBOL);

  const lightDetached = buildWindowChromeOptions('win32', false, undefined, true);
  assert.deepEqual(lightDetached, {
    titleBarStyle: 'hidden',
    titleBarOverlay: {
      color: '#f4f6f5',
      symbolColor: '#1b2420',
      height: 32,
    },
    backgroundColor: '#f4f6f5',
    autoHideMenuBar: true,
  });
  assert.equal('icon' in lightDetached, false);
  assert.equal(lightDetached.backgroundColor, WIN32_LIGHT_TITLEBAR_BG);
  assert.equal(lightDetached.titleBarOverlay.symbolColor, WIN32_LIGHT_TITLEBAR_SYMBOL);
});

test('buildWindowChromeOptions preserves macOS behavior and hides Linux menu bar', () => {
  assert.deepEqual(buildWindowChromeOptions('darwin', true, '/path/Edzet.ico', false), {});
  assert.deepEqual(buildWindowChromeOptions('darwin', false, '/path/Edzet.ico', true), {
    titleBarStyle: 'hiddenInset',
  });

  assert.deepEqual(buildWindowChromeOptions('linux', true, '/opt/edzet/edzet.png', false), {
    autoHideMenuBar: true,
    icon: '/opt/edzet/edzet.png',
  });
  assert.deepEqual(buildWindowChromeOptions('linux', false, undefined, true), {
    autoHideMenuBar: true,
  });
});

test('normalizeTitleBarOverlayOptions validates hex colors and clamps height to 28..48', () => {
  assert.deepEqual(
    normalizeTitleBarOverlayOptions({
      color: '#141716',
      symbolColor: '#e6ece9',
    }),
    {
      color: '#141716',
      symbolColor: '#e6ece9',
      height: DEFAULT_TITLEBAR_OVERLAY_HEIGHT,
    },
  );

  // Supports 8-digit #RRGGBBAA hex and rounds + clamps height.
  assert.deepEqual(
    normalizeTitleBarOverlayOptions({
      color: ' #00000000 ',
      symbolColor: '#AABBCCFF',
      height: 36.6,
    }),
    {
      color: '#00000000',
      symbolColor: '#AABBCCFF',
      height: 37,
    },
  );

  assert.equal(
    normalizeTitleBarOverlayOptions({ color: '#141716', symbolColor: '#e6ece9', height: 10 }).height,
    MIN_TITLEBAR_OVERLAY_HEIGHT,
  );
  assert.equal(
    normalizeTitleBarOverlayOptions({ color: '#141716', symbolColor: '#e6ece9', height: 99 }).height,
    MAX_TITLEBAR_OVERLAY_HEIGHT,
  );
  assert.equal(
    normalizeTitleBarOverlayOptions({ color: '#141716', symbolColor: '#e6ece9', height: Number.NaN }).height,
    DEFAULT_TITLEBAR_OVERLAY_HEIGHT,
  );

  for (const invalid of [
    null,
    undefined,
    'string',
    {},
    { color: '#fff', symbolColor: '#1b2420' },
    { color: 'red', symbolColor: '#1b2420' },
    { color: 'rgba(0,0,0,1)', symbolColor: '#1b2420' },
    { color: '#1234567', symbolColor: '#1b2420' },
    { color: '#12345g', symbolColor: '#1b2420' },
    { color: '#141716', symbolColor: 'transparent' },
    { color: '#141716', symbolColor: '#123' },
  ]) {
    assert.throws(() => normalizeTitleBarOverlayOptions(invalid));
  }
});

test('normalizeThemeSource accepts only system, light, or dark', () => {
  assert.equal(normalizeThemeSource('system'), 'system');
  assert.equal(normalizeThemeSource('light'), 'light');
  assert.equal(normalizeThemeSource('dark'), 'dark');

  for (const invalid of ['', 'auto', 'DARK', 'Light', null, undefined, 0, {}]) {
    assert.throws(() => normalizeThemeSource(invalid), /Invalid theme source/);
  }
});

test('resolveWindowIconPath checks packaged paths first, then dev paths, and never throws', () => {
  const execPath = '/app/Edzet/Edzet.exe';
  const resourcesPath = '/app/Edzet/resources';
  const moduleDir = '/repo/electron/dist';

  // 1. Packaged icon next to process.execPath wins first
  assert.equal(
    resolveWindowIconPath({
      platform: 'win32',
      execPath,
      resourcesPath,
      moduleDir,
      existsSync: (p) => p === path.join('/app/Edzet', 'Edzet.ico'),
    }),
    path.join('/app/Edzet', 'Edzet.ico'),
  );

  // 2. Falls back to resourcesPath/Edzet.ico
  assert.equal(
    resolveWindowIconPath({
      platform: 'win32',
      execPath,
      resourcesPath,
      moduleDir,
      existsSync: (p) => p === path.join(resourcesPath, 'Edzet.ico'),
    }),
    path.join(resourcesPath, 'Edzet.ico'),
  );

  // 3. Falls back to resourcesPath/app/Edzet.ico
  assert.equal(
    resolveWindowIconPath({
      platform: 'win32',
      execPath,
      resourcesPath,
      moduleDir,
      existsSync: (p) => p === path.join(resourcesPath, 'app', 'Edzet.ico'),
    }),
    path.join(resourcesPath, 'app', 'Edzet.ico'),
  );

  // 4. Falls back to dev build/windows/Edzet.ico
  assert.equal(
    resolveWindowIconPath({
      platform: 'win32',
      execPath,
      resourcesPath: undefined,
      moduleDir,
      existsSync: (p) => p === path.resolve(moduleDir, '../../build/windows/Edzet.ico'),
    }),
    path.resolve(moduleDir, '../../build/windows/Edzet.ico'),
  );

  // 5. Falls back to dev build/icons/edzet-1024.png
  assert.equal(
    resolveWindowIconPath({
      platform: 'win32',
      execPath,
      resourcesPath: undefined,
      moduleDir,
      existsSync: (p) => p === path.resolve(moduleDir, '../../build/icons/edzet-1024.png'),
    }),
    path.resolve(moduleDir, '../../build/icons/edzet-1024.png'),
  );

  // 6. Returns undefined cleanly if no icon exists or existsSync throws
  assert.equal(
    resolveWindowIconPath({
      platform: 'win32',
      execPath,
      resourcesPath,
      moduleDir,
      existsSync: () => false,
    }),
    undefined,
  );
  assert.equal(
    resolveWindowIconPath({
      platform: 'win32',
      execPath,
      resourcesPath,
      moduleDir,
      existsSync: () => {
        throw new Error('EACCES');
      },
    }),
    undefined,
  );

  // 7. Resolves real build/windows/Edzet.ico in this repository
  const realIcon = resolveWindowIconPath({
    platform: 'win32',
    execPath: '/nonexistent/Edzet.exe',
    resourcesPath: '/nonexistent/resources',
    moduleDir: path.join(repoRoot, 'electron/dist'),
  });
  assert.equal(realIcon, EDZET_ICO);
});

test('evaluateWindowOpen passes icon to #edzet-audience window when provided', () => {
  const origin = 'http://127.0.0.1:41234';
  const withIcon = evaluateWindowOpen(`${origin}/#edzet-audience`, origin, false, 'C:\\Edzet\\Edzet.ico');
  assert.equal(withIcon.action, 'allow');
  assert.equal(withIcon.overrideBrowserWindowOptions.icon, 'C:\\Edzet\\Edzet.ico');

  const withoutIcon = evaluateWindowOpen(`${origin}/#edzet-audience`, origin, false);
  assert.equal(withoutIcon.action, 'allow');
  assert.equal('icon' in withoutIcon.overrideBrowserWindowOptions, false);
});

test('parseVersionTuple parses semver/prerelease strings and rejects invalid versions', () => {
  assert.deepEqual(parseVersionTuple('0.4.55'), [0, 4, 55, 0]);
  assert.deepEqual(parseVersionTuple('0.4.55-beta.2'), [0, 4, 55, 0]);
  assert.deepEqual(parseVersionTuple('1.2.3.4'), [1, 2, 3, 4]);
  assert.deepEqual(parseVersionTuple('2'), [2, 0, 0, 0]);

  assert.throws(() => parseVersionTuple(''));
  assert.throws(() => parseVersionTuple('v1.2.3'));
  assert.throws(() => parseVersionTuple('1.2.3.4.5'));
  assert.throws(() => parseVersionTuple('1.70000.0'));
});

async function createSyntheticElectronPe(outFile, machine, { withExistingResources = true } = {}) {
  const ResEdit = await loadResEdit();
  const exe = ResEdit.NtExecutable.createEmpty(false, false); // PE32+ executable (64-bit, non-DLL)
  exe.newHeader.fileHeader.machine = machine;

  if (withExistingResources) {
    const res = ResEdit.NtExecutableResource.from(exe);
    // Seed a fake Electron default icon group (ID 1, lang 1033) and Electron VersionInfo
    const iconFile = ResEdit.Data.IconFile.from(fs.readFileSync(EDZET_ICO));
    ResEdit.Resource.IconGroupEntry.replaceIconsForResource(
      res.entries,
      1,
      1033,
      [iconFile.icons[0].data],
    );
    const vi = ResEdit.Resource.VersionInfo.createEmpty();
    vi.lang = 1033;
    vi.setFileVersion(45, 8, 2, 0, 1033);
    vi.setProductVersion(45, 8, 2, 0, 1033);
    vi.setStringValues(
      { lang: 1033, codepage: 1200 },
      {
        CompanyName: 'GitHub, Inc.',
        FileDescription: 'Electron',
        FileVersion: '45.8.2',
        InternalName: 'electron.exe',
        LegalCopyright: 'Copyright (C) GitHub, Inc.',
        OriginalFilename: 'electron.exe',
        ProductName: 'Electron',
        ProductVersion: '45.8.2',
      },
      true,
    );
    vi.outputToResourceEntries(res.entries);
    res.outputResource(exe);
  }

  fs.writeFileSync(outFile, Buffer.from(exe.generate()));
}

test('patchPeExecutable stamps Edzet.ico and VersionInfo cleanly for both x64 and arm64 PE32+ binaries', async () => {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-pe-test-'));
  try {
    const cases = [
      { name: 'x64-with-electron-res', machine: 0x8664, withExistingResources: true },
      { name: 'arm64-with-electron-res', machine: 0xaa64, withExistingResources: true },
      { name: 'arm64-empty-res', machine: 0xaa64, withExistingResources: false },
    ];

    for (const tc of cases) {
      const exePath = path.join(tmpDir, `${tc.name}.exe`);
      await createSyntheticElectronPe(exePath, tc.machine, {
        withExistingResources: tc.withExistingResources,
      });

      const patched = await patchPeExecutable({
        exePath,
        iconPath: EDZET_ICO,
        version: '0.4.55',
        version4: '0.4.55.0',
      });

      assert.equal(patched.is32Bit, false, `${tc.name}: must stay PE32+`);
      assert.equal(patched.machine, tc.machine, `${tc.name}: machine architecture must be preserved`);
      assert.equal(patched.iconGroups.length, 1);
      assert.equal(patched.iconGroups[0].id, 1);
      assert.equal(patched.iconGroups[0].lang, 1033);
      assert.equal(patched.iconGroups[0].iconCount, 7);
      assert.equal(patched.iconGroups[0].resolvedIconCount, 7);

      const vi = patched.versionInfos[0];
      assert.deepEqual(vi.fixedFileVersion, [0, 4, 55, 0]);
      assert.deepEqual(vi.fixedProductVersion, [0, 4, 55, 0]);
      assert.deepEqual(vi.translations, [{ lang: 1033, codepage: 1200 }]);
      assert.equal(vi.tables.length, 1);
      assert.deepEqual(vi.tables[0].values, {
        CompanyName: 'Edzet',
        FileDescription: 'Edzet',
        FileVersion: '0.4.55',
        InternalName: 'Edzet',
        LegalCopyright: 'Edzet',
        OriginalFilename: 'Edzet.exe',
        ProductName: 'Edzet',
        ProductVersion: '0.4.55',
      });

      await verifyPeExecutable({
        exePath,
        expectIconPath: EDZET_ICO,
        expectVersion: '0.4.55',
        expectVersion4: '0.4.55.0',
        expectProduct: 'Edzet',
        expectOriginalFilename: 'Edzet.exe',
      });
    }

    // Verify CLI mode end-to-end (patch + verify + mismatch rejection)
    const cliExe = path.join(tmpDir, 'cli-x64.exe');
    await createSyntheticElectronPe(cliExe, 0x8664, { withExistingResources: true });
    execFileSync(
      process.execPath,
      [
        PATCH_PE_CLI,
        '--exe',
        cliExe,
        '--icon',
        EDZET_ICO,
        '--version',
        '0.9.1',
        '--version4',
        '0.9.1.0',
      ],
      { stdio: 'pipe' },
    );
    execFileSync(
      process.execPath,
      [
        PATCH_PE_CLI,
        '--verify',
        '--exe',
        cliExe,
        '--expect-icon',
        EDZET_ICO,
        '--expect-version',
        '0.9.1',
        '--expect-version4',
        '0.9.1.0',
        '--expect-product',
        'Edzet',
        '--expect-original-filename',
        'Edzet.exe',
      ],
      { stdio: 'pipe' },
    );

    const inspected = await inspectPeExecutable(cliExe);
    assert.equal(inspected.versionInfos[0].tables[0].values.FileVersion, '0.9.1');

    // Mismatched version must fail --verify
    assert.throws(() => {
      execFileSync(
        process.execPath,
        [PATCH_PE_CLI, '--verify', '--exe', cliExe, '--expect-version', '9.9.9'],
        { stdio: 'pipe' },
      );
    });
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});

test('electron/package.json keeps resedit strictly in devDependencies so production staging excludes it', () => {
  const pkg = JSON.parse(fs.readFileSync(path.join(repoRoot, 'electron/package.json'), 'utf8'));
  assert.deepEqual(Object.keys(pkg.dependencies ?? {}), ['ws']);
  assert.equal('resedit' in (pkg.dependencies ?? {}), false);
  assert.equal('pe-library' in (pkg.dependencies ?? {}), false);
  assert.equal(typeof pkg.devDependencies?.resedit, 'string');
});
