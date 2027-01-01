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
  WIN32_TITLEBAR_OVERLAY_COLOR,
  WINDOWS_APP_USER_MODEL_ID,
  applyInitialThemeSource,
  applyWindowBackgroundColor,
  buildWindowChromeOptions,
  evaluateWindowOpen,
  loadPersistedThemeSource,
  loadWindowState,
  normalizeThemeSource,
  normalizeTitleBarOverlayOptions,
  resolveInitialIsDark,
  resolveWindowIconPath,
  resolveWindowStatePath,
  savePersistedThemeSourceSync,
  saveWindowStateAsync,
  saveWindowStateSync,
} = require('../dist/main.js');

const {
  NON_MAC_MAX_ZOOM_LEVEL,
  NON_MAC_MIN_ZOOM_LEVEL,
  NON_MAC_ZOOM_STEP,
  configureNonMacWindowChromeMenu,
  handleNonMacWindowInput,
  installApplicationMenu,
} = require('../dist/menu.js');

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
  assert.equal(WIN32_TITLEBAR_OVERLAY_COLOR, '#00000000');
  assert.equal(WIN32_LIGHT_TITLEBAR_BG, '#f7f8fa');
  assert.equal(WIN32_LIGHT_TITLEBAR_SYMBOL, '#1b1d21');
  assert.equal(WIN32_DARK_TITLEBAR_BG, '#191b1f');
  assert.equal(WIN32_DARK_TITLEBAR_SYMBOL, '#eff1f5');

  const darkMain = buildWindowChromeOptions('win32', true, 'C:\\Edzet\\Edzet.ico', false);
  assert.deepEqual(darkMain, {
    titleBarStyle: 'hidden',
    titleBarOverlay: {
      color: '#00000000',
      symbolColor: '#eff1f5',
      height: 32,
    },
    backgroundColor: '#191b1f',
    autoHideMenuBar: true,
    icon: 'C:\\Edzet\\Edzet.ico',
  });
  assert.equal(darkMain.backgroundColor, WIN32_DARK_TITLEBAR_BG);
  assert.equal(darkMain.titleBarOverlay.color, WIN32_TITLEBAR_OVERLAY_COLOR);
  assert.equal(darkMain.titleBarOverlay.symbolColor, WIN32_DARK_TITLEBAR_SYMBOL);

  const lightDetached = buildWindowChromeOptions('win32', false, undefined, true);
  assert.deepEqual(lightDetached, {
    titleBarStyle: 'hidden',
    titleBarOverlay: {
      color: '#00000000',
      symbolColor: '#1b1d21',
      height: 32,
    },
    backgroundColor: '#f7f8fa',
    autoHideMenuBar: true,
  });
  assert.equal('icon' in lightDetached, false);
  assert.equal(lightDetached.backgroundColor, WIN32_LIGHT_TITLEBAR_BG);
  assert.equal(lightDetached.titleBarOverlay.color, WIN32_TITLEBAR_OVERLAY_COLOR);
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

test('persisted themeSource in window-state.json resolves initial boot isDark without dark flash and preserves bounds', async () => {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-theme-state-'));
  const statePath = resolveWindowStatePath(tmpDir);
  const primaryScreen = {
    getPrimaryDisplay: () => ({ workArea: { x: 0, y: 0, width: 1920, height: 1040 } }),
    getDisplayMatching: () => ({ workArea: { x: 0, y: 0, width: 1920, height: 1040 } }),
  };

  try {
    assert.equal(loadPersistedThemeSource(statePath, false), undefined);

    // Persist initial window bounds + detached panel entry, then persist light themeSource.
    saveWindowStateSync(
      statePath,
      { x: 100, y: 80, width: 1400, height: 900, maximized: false },
      false,
    );
    const rawWithDetached = JSON.parse(fs.readFileSync(statePath, 'utf8'));
    rawWithDetached.detachedPanels = { chat: { x: 20, y: 20, width: 480, height: 700 } };
    fs.writeFileSync(statePath, JSON.stringify(rawWithDetached, null, 2) + '\n', 'utf8');

    assert.equal(savePersistedThemeSourceSync(statePath, 'light', false), true);
    assert.equal(loadPersistedThemeSource(statePath, false), 'light');

    const loaded = loadWindowState(statePath, primaryScreen, false);
    assert.deepEqual(loaded, {
      x: 100,
      y: 80,
      width: 1400,
      height: 900,
      maximized: false,
      themeSource: 'light',
    });

    // Simulate Dark-mode Windows booting with saved Light preference: frame 0 must open light.
    const fakeNativeTheme = {
      themeSource: 'system',
      get shouldUseDarkColors() {
        return this.themeSource === 'dark' ? true : this.themeSource === 'light' ? false : true;
      },
    };
    const isDarkOnBoot = applyInitialThemeSource(loaded.themeSource, fakeNativeTheme);
    assert.equal(fakeNativeTheme.themeSource, 'light');
    assert.equal(isDarkOnBoot, false);

    const bootChrome = buildWindowChromeOptions('win32', isDarkOnBoot, undefined, false);
    assert.equal(bootChrome.backgroundColor, '#f7f8fa');
    assert.equal(bootChrome.titleBarOverlay.color, '#00000000');
    assert.equal(bootChrome.titleBarOverlay.symbolColor, '#1b1d21');

    // Subsequent bounds saves (sync and async) without themeSource preserve persisted themeSource + detachedPanels.
    assert.equal(
      saveWindowStateSync(
        statePath,
        { x: 140, y: 90, width: 1440, height: 920, maximized: true },
        false,
      ),
      true,
    );
    assert.equal(loadPersistedThemeSource(statePath, false), 'light');
    const afterSync = JSON.parse(fs.readFileSync(statePath, 'utf8'));
    assert.deepEqual(afterSync.detachedPanels, { chat: { x: 20, y: 20, width: 480, height: 700 } });

    assert.equal(
      await saveWindowStateAsync(
        statePath,
        { x: 150, y: 95, width: 1460, height: 930, maximized: false },
        false,
      ),
      true,
    );
    assert.equal(loadPersistedThemeSource(statePath, false), 'light');

    // Switching to dark persists cleanly and resolves isDark = true even on light-mode OS.
    assert.equal(savePersistedThemeSourceSync(statePath, 'dark', false), true);
    assert.equal(resolveInitialIsDark('dark', false), true);
    assert.equal(resolveInitialIsDark('light', true), false);
    assert.equal(resolveInitialIsDark('system', true), true);
    assert.equal(resolveInitialIsDark('system', false), false);
    assert.equal(resolveInitialIsDark(undefined, true), true);
    assert.equal(resolveInitialIsDark(undefined, false), false);

    // Headless test mode ignores persisted themeSource and refuses writes.
    assert.equal(loadPersistedThemeSource(statePath, true), undefined);
    assert.equal(savePersistedThemeSourceSync(statePath, 'system', true), false);
    assert.equal(loadPersistedThemeSource(statePath, false), 'dark');

    // applyWindowBackgroundColor updates live windows and skips destroyed/null ones.
    const applied = [];
    applyWindowBackgroundColor(
      [
        null,
        { isDestroyed: () => true, setBackgroundColor: (c) => applied.push(`destroyed:${c}`) },
        { isDestroyed: () => false, setBackgroundColor: (c) => applied.push(`main:${c}`) },
        { isDestroyed: () => false, setBackgroundColor: (c) => applied.push(`detached:${c}`) },
      ],
      WIN32_LIGHT_TITLEBAR_BG,
    );
    assert.deepEqual(applied, [`main:${WIN32_LIGHT_TITLEBAR_BG}`, `detached:${WIN32_LIGHT_TITLEBAR_BG}`]);
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});

test('installApplicationMenu clears menu to null on Windows/Linux and keeps full macOS menu on darwin', () => {
  for (const platform of ['win32', 'linux']) {
    let buildCalls = 0;
    const setCalls = [];
    installApplicationMenu({
      platform,
      getMainWindow: () => null,
      menuApi: {
        buildFromTemplate: () => {
          buildCalls += 1;
          return { built: true };
        },
        setApplicationMenu: (menu) => {
          setCalls.push(menu);
        },
      },
    });
    assert.equal(buildCalls, 0, `${platform} must not build an application menu template`);
    assert.deepEqual(setCalls, [null], `${platform} must call Menu.setApplicationMenu(null)`);
  }

  let builtTemplate = null;
  const darwinSetCalls = [];
  installApplicationMenu({
    platform: 'darwin',
    appName: 'Edzet',
    allowReloads: false,
    getMainWindow: () => null,
    menuApi: {
      buildFromTemplate: (template) => {
        builtTemplate = template;
        return { template };
      },
      setApplicationMenu: (menu) => {
        darwinSetCalls.push(menu);
      },
    },
  });
  assert.equal(darwinSetCalls.length, 1);
  assert.deepEqual(
    builtTemplate.map((item) => item.label),
    ['Edzet', 'Edit', 'View', 'Window'],
  );
  const viewItems = builtTemplate.find((item) => item.label === 'View').submenu;
  assert.equal(viewItems.some((item) => item.role === 'reload'), false);
});

test('configureNonMacWindowChromeMenu removes window menu and handles Windows/Linux shortcuts via before-input-event', () => {
  function makeMockWindow() {
    let fullScreen = false;
    let zoomLevel = 0;
    let devToolsToggles = 0;
    let reloads = 0;
    let forceReloads = 0;
    let removeMenuCalls = 0;
    const menuBarVisibilityCalls = [];
    const inputListeners = [];
    const win = {
      destroyed: false,
      isDestroyed: () => win.destroyed,
      isFullScreen: () => fullScreen,
      setFullScreen: (flag) => {
        fullScreen = Boolean(flag);
      },
      removeMenu: () => {
        removeMenuCalls += 1;
      },
      setMenuBarVisibility: (visible) => {
        menuBarVisibilityCalls.push(visible);
      },
      webContents: {
        toggleDevTools: () => {
          devToolsToggles += 1;
        },
        getZoomLevel: () => zoomLevel,
        setZoomLevel: (lvl) => {
          zoomLevel = lvl;
        },
        reload: () => {
          reloads += 1;
        },
        reloadIgnoringCache: () => {
          forceReloads += 1;
        },
        on: (ev, listener) => {
          if (ev === 'before-input-event') {
            inputListeners.push(listener);
          }
        },
      },
      get state() {
        return {
          fullScreen,
          zoomLevel,
          devToolsToggles,
          reloads,
          forceReloads,
          removeMenuCalls,
          menuBarVisibilityCalls,
          inputListeners,
        };
      },
    };
    return win;
  }

  function dispatch(listener, input) {
    let prevented = false;
    listener({ preventDefault: () => { prevented = true; } }, input);
    return prevented;
  }

  // macOS is untouched.
  const macWin = makeMockWindow();
  assert.equal(configureNonMacWindowChromeMenu(macWin, { platform: 'darwin' }), false);
  assert.equal(macWin.state.removeMenuCalls, 0);
  assert.equal(macWin.state.inputListeners.length, 0);

  // Windows packaged mode (allowReloads = false)
  const win = makeMockWindow();
  assert.equal(configureNonMacWindowChromeMenu(win, { platform: 'win32', allowReloads: false }), true);
  assert.equal(win.state.removeMenuCalls, 1);
  assert.deepEqual(win.state.menuBarVisibilityCalls, [false]);
  assert.equal(win.state.inputListeners.length, 1);
  const onInput = win.state.inputListeners[0];

  // Ctrl+Shift+I -> DevTools (not Ctrl+I, not keyUp, not auto-repeat toggle)
  assert.equal(dispatch(onInput, { type: 'keyDown', key: 'I', code: 'KeyI', control: true, shift: true }), true);
  assert.equal(win.state.devToolsToggles, 1);
  assert.equal(
    dispatch(onInput, { type: 'keyDown', key: 'I', code: 'KeyI', control: true, shift: true, isAutoRepeat: true }),
    true,
  );
  assert.equal(win.state.devToolsToggles, 1);
  assert.equal(dispatch(onInput, { type: 'keyDown', key: 'i', code: 'KeyI', control: true, shift: false }), false);
  assert.equal(dispatch(onInput, { type: 'keyUp', key: 'I', code: 'KeyI', control: true, shift: true }), false);
  assert.equal(win.state.devToolsToggles, 1);

  // Zoom in (Ctrl+=, Ctrl++, Ctrl+NumpadAdd), zoom out (Ctrl+-), reset (Ctrl+0)
  assert.equal(dispatch(onInput, { type: 'keyDown', key: '=', code: 'Equal', control: true }), true);
  assert.equal(win.state.zoomLevel, NON_MAC_ZOOM_STEP);
  assert.equal(dispatch(onInput, { type: 'keyDown', key: '+', code: 'Equal', control: true, shift: true }), true);
  assert.equal(win.state.zoomLevel, NON_MAC_ZOOM_STEP * 2);
  assert.equal(dispatch(onInput, { type: 'keyDown', key: '+', code: 'NumpadAdd', control: true }), true);
  assert.equal(win.state.zoomLevel, NON_MAC_ZOOM_STEP * 3);
  assert.equal(dispatch(onInput, { type: 'keyDown', key: '-', code: 'Minus', control: true }), true);
  assert.equal(win.state.zoomLevel, NON_MAC_ZOOM_STEP * 2);
  assert.equal(dispatch(onInput, { type: 'keyDown', key: '0', code: 'Digit0', control: true }), true);
  assert.equal(win.state.zoomLevel, 0);

  // Zoom clamps cleanly at min/max.
  for (let i = 0; i < 20; i += 1) {
    dispatch(onInput, { type: 'keyDown', key: '=', code: 'Equal', control: true });
  }
  assert.equal(win.state.zoomLevel, NON_MAC_MAX_ZOOM_LEVEL);
  for (let i = 0; i < 40; i += 1) {
    dispatch(onInput, { type: 'keyDown', key: '-', code: 'Minus', control: true });
  }
  assert.equal(win.state.zoomLevel, NON_MAC_MIN_ZOOM_LEVEL);

  // F11 toggles fullscreen cleanly without strobing on auto-repeat.
  assert.equal(dispatch(onInput, { type: 'keyDown', key: 'F11', code: 'F11' }), true);
  assert.equal(win.state.fullScreen, true);
  assert.equal(dispatch(onInput, { type: 'keyDown', key: 'F11', code: 'F11', isAutoRepeat: true }), true);
  assert.equal(win.state.fullScreen, true);
  assert.equal(dispatch(onInput, { type: 'keyDown', key: 'F11', code: 'F11' }), true);
  assert.equal(win.state.fullScreen, false);

  // Packaged mode: Ctrl+R / Ctrl+Shift+R NEVER reload the Electron shell and pass through to renderer.
  assert.equal(dispatch(onInput, { type: 'keyDown', key: 'r', code: 'KeyR', control: true }), false);
  assert.equal(dispatch(onInput, { type: 'keyDown', key: 'R', code: 'KeyR', control: true, shift: true }), false);
  assert.equal(win.state.reloads, 0);
  assert.equal(win.state.forceReloads, 0);

  // Alt / Meta combos are ignored.
  assert.equal(dispatch(onInput, { type: 'keyDown', key: 'Alt', code: 'AltLeft', alt: true }), false);
  assert.equal(dispatch(onInput, { type: 'keyDown', key: 'I', code: 'KeyI', control: true, shift: true, alt: true }), false);
  assert.equal(win.state.devToolsToggles, 1);

  // Dev mode (EDZET_DEV=1): Ctrl+R reloads and Ctrl+Shift+R force-reloads.
  const devWin = makeMockWindow();
  let prevented = false;
  assert.equal(
    handleNonMacWindowInput(
      devWin,
      { preventDefault: () => { prevented = true; } },
      { type: 'keyDown', key: 'r', code: 'KeyR', control: true },
      { allowReloads: true },
    ),
    true,
  );
  assert.equal(prevented, true);
  assert.equal(devWin.state.reloads, 1);
  assert.equal(devWin.state.forceReloads, 0);

  prevented = false;
  assert.equal(
    handleNonMacWindowInput(
      devWin,
      { preventDefault: () => { prevented = true; } },
      { type: 'keyDown', key: 'R', code: 'KeyR', control: true, shift: true },
      { allowReloads: true },
    ),
    true,
  );
  assert.equal(prevented, true);
  assert.equal(devWin.state.reloads, 1);
  assert.equal(devWin.state.forceReloads, 1);

  // Verify main.ts wires configureNonMacWindowChromeMenu on main, detached, and audience windows
  // and applies persisted themeSource before creating mainWindow.
  const mainSrc = fs.readFileSync(path.join(repoRoot, 'electron/src/main.ts'), 'utf8');
  const menuCallMatches = mainSrc.match(/configureNonMacWindowChromeMenu\(/g) ?? [];
  assert.ok(menuCallMatches.length >= 3, 'main, detached, and child windows must wire configureNonMacWindowChromeMenu');
  const applyThemeIdx = mainSrc.indexOf('applyInitialThemeSource(initialState.themeSource, nativeTheme)');
  const createMainWinIdx = mainSrc.indexOf('const win = new BrowserWindow(', applyThemeIdx);
  assert.ok(
    applyThemeIdx > 0 && createMainWinIdx > applyThemeIdx,
    'persisted themeSource must be applied before constructing mainWindow',
  );

  // Regression test for issue #178: edzet-core.exe must spawn with cwd outside $INSTDIR
  // so Windows never holds an open directory handle during in-app self-updates.
  const spawnStart = mainSrc.indexOf('function spawnEdzetCore(');
  assert.ok(spawnStart > 0, 'spawnEdzetCore must exist in electron/src/main.ts');
  const spawnSlice = mainSrc.slice(spawnStart, spawnStart + 1200);
  assert.match(spawnSlice, /cwd:\s*os\.tmpdir\(\)/, 'spawnEdzetCore must set cwd: os.tmpdir()');
  assert.match(spawnSlice, /windowsHide:\s*true/, 'spawnEdzetCore must keep windowsHide: true');
});
