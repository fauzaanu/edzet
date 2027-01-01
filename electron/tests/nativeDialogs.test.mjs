import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import test from 'node:test';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';

const require = createRequire(import.meta.url);
const {
  NATIVE_DIALOG_BUSY_MESSAGE,
  createNativeDialogController,
} = require('../dist/nativeDialogs.js');

const ELECTRON_DIR = path.resolve(path.dirname(fileURLToPath(new URL(import.meta.url))), '..');

function makeWindow({ destroyed = false, visible = true, minimized = false } = {}) {
  let focusCalls = 0;
  return {
    isDestroyed: () => destroyed,
    isVisible: () => visible,
    isMinimized: () => minimized,
    focus: () => {
      focusCalls += 1;
    },
    get focusCalls() {
      return focusCalls;
    },
  };
}

test('darwin uses standalone NSOpenPanel/NSSavePanel after app.focus({ steal: true })', async () => {
  const openCalls = [];
  const saveCalls = [];
  const focusAppCalls = [];
  const mainWin = makeWindow();
  let focusedWin = mainWin;

  const controller = createNativeDialogController({
    platform: 'darwin',
    isHeadlessTest: false,
    dialog: {
      showOpenDialog: async (...args) => {
        openCalls.push(args);
        // Simulate focus dropping while native panel is dismissed.
        focusedWin = null;
        return { canceled: false, filePaths: ['/tmp/my-plugin'] };
      },
      showSaveDialog: async (...args) => {
        saveCalls.push(args);
        focusedWin = null;
        return { canceled: false, filePath: '/tmp/out.mp4' };
      },
    },
    focusApp: (opts) => focusAppCalls.push(opts),
    getFocusedWindow: () => focusedWin,
    getMainWindow: () => mainWin,
  });

  const openOpts = { properties: ['openDirectory'] };
  const openRes = await controller.showNativeOpenDialog(openOpts, mainWin);
  assert.deepEqual(openRes, { canceled: false, filePaths: ['/tmp/my-plugin'] });
  assert.equal(openCalls.length, 1);
  assert.equal(openCalls[0].length, 1, 'darwin must NOT pass BrowserWindow parent (sheet deadlock)');
  assert.equal(openCalls[0][0], openOpts);
  assert.deepEqual(focusAppCalls, [{ steal: true }]);
  assert.equal(mainWin.focusCalls, 1);
  assert.equal(controller.isDialogOpen(), false);

  focusedWin = mainWin;
  const saveOpts = { defaultPath: 'export.mp4' };
  const saveRes = await controller.showNativeSaveDialog(saveOpts, mainWin);
  assert.deepEqual(saveRes, { canceled: false, filePath: '/tmp/out.mp4' });
  assert.equal(saveCalls.length, 1);
  assert.equal(saveCalls[0].length, 1, 'darwin save panel must NOT pass BrowserWindow parent');
  assert.equal(saveCalls[0][0], saveOpts);
  assert.equal(focusAppCalls.length, 2);
  assert.equal(mainWin.focusCalls, 2);
  assert.equal(controller.isDialogOpen(), false);
});

test('darwin headless test mode skips app.focus and window focus restoration', async () => {
  let focusAppCount = 0;
  const mainWin = makeWindow();

  const controller = createNativeDialogController({
    platform: 'darwin',
    isHeadlessTest: true,
    dialog: {
      showOpenDialog: async (...args) => {
        assert.equal(args.length, 1);
        return { canceled: true, filePaths: [] };
      },
      showSaveDialog: async () => ({ canceled: true, filePath: undefined }),
    },
    focusApp: () => {
      focusAppCount += 1;
    },
    getFocusedWindow: () => null,
    getMainWindow: () => mainWin,
  });

  const res = await controller.showNativeOpenDialog({ properties: ['openFile'] }, mainWin);
  assert.deepEqual(res, { canceled: true, filePaths: [] });
  assert.equal(focusAppCount, 0);
  assert.equal(mainWin.focusCalls, 0);
});

for (const platform of ['win32', 'linux']) {
  test(`${platform} passes alive sender/focused/main BrowserWindow parent and falls back to standalone when none alive`, async () => {
    const openCalls = [];
    const saveCalls = [];
    const senderWin = makeWindow();
    const focusedWin = makeWindow();
    const mainWin = makeWindow();
    const destroyedWin = makeWindow({ destroyed: true });

    const controller = createNativeDialogController({
      platform,
      dialog: {
        showOpenDialog: async (...args) => {
          openCalls.push(args);
          return { canceled: false, filePaths: ['/a'] };
        },
        showSaveDialog: async (...args) => {
          saveCalls.push(args);
          return { canceled: false, filePath: '/b' };
        },
      },
      getFocusedWindow: () => focusedWin,
      getMainWindow: () => mainWin,
    });

    const opts = { properties: ['openFile'] };
    await controller.showNativeOpenDialog(opts, senderWin);
    assert.equal(openCalls[0].length, 2);
    assert.equal(openCalls[0][0], senderWin);
    assert.equal(openCalls[0][1], opts);

    // Destroyed sender falls back to focusedWindow
    await controller.showNativeOpenDialog(opts, destroyedWin);
    assert.equal(openCalls[1].length, 2);
    assert.equal(openCalls[1][0], focusedWin);

    await controller.showNativeSaveDialog({ defaultPath: 'x.pdf' });
    assert.equal(saveCalls[0].length, 2);
    assert.equal(saveCalls[0][0], focusedWin);

    // When all windows are destroyed/absent, falls back to standalone
    const standalone = createNativeDialogController({
      platform,
      dialog: {
        showOpenDialog: async (...args) => {
          openCalls.push(args);
          return { canceled: true, filePaths: [] };
        },
        showSaveDialog: async (...args) => {
          saveCalls.push(args);
          return { canceled: true, filePath: undefined };
        },
      },
      getFocusedWindow: () => destroyedWin,
      getMainWindow: () => null,
    });
    await standalone.showNativeOpenDialog(opts, destroyedWin);
    assert.equal(openCalls[2].length, 1);
    assert.equal(openCalls[2][0], opts);
  });
}

test('single-flight guard blocks overlapping open/save dialogs and focuses darwin app', async () => {
  let resolveFirst;
  const firstPromise = new Promise((resolve) => {
    resolveFirst = resolve;
  });
  let openCount = 0;
  let saveCount = 0;
  let focusCalls = 0;

  const controller = createNativeDialogController({
    platform: 'darwin',
    dialog: {
      showOpenDialog: async () => {
        openCount += 1;
        return firstPromise;
      },
      showSaveDialog: async () => {
        saveCount += 1;
        return { canceled: false, filePath: '/tmp/save.txt' };
      },
    },
    focusApp: () => {
      focusCalls += 1;
    },
  });

  const p1 = controller.showNativeOpenDialog({ properties: ['openDirectory'] });
  assert.equal(controller.isDialogOpen(), true);

  const concurrentOpen = await controller.showNativeOpenDialog({ properties: ['openDirectory'] });
  assert.deepEqual(concurrentOpen, {
    canceled: false,
    busy: true,
    error: NATIVE_DIALOG_BUSY_MESSAGE,
    filePaths: [],
  });
  assert.equal(openCount, 1);

  const concurrentSave = await controller.showNativeSaveDialog({ defaultPath: 'a.txt' });
  assert.deepEqual(concurrentSave, {
    canceled: false,
    busy: true,
    error: NATIVE_DIALOG_BUSY_MESSAGE,
    filePath: '',
  });
  assert.equal(saveCount, 0);
  assert.equal(focusCalls, 3, 'first open + two blocked concurrent requests steal focus on darwin');

  resolveFirst({ canceled: false, filePaths: ['/tmp/picked'] });
  const r1 = await p1;
  assert.deepEqual(r1, { canceled: false, filePaths: ['/tmp/picked'] });
  assert.equal(controller.isDialogOpen(), false);

  const afterSave = await controller.showNativeSaveDialog({ defaultPath: 'b.txt' });
  assert.deepEqual(afterSave, { canceled: false, filePath: '/tmp/save.txt' });
  assert.equal(saveCount, 1);
  assert.equal(controller.isDialogOpen(), false);
});

test('finally releases single-flight lock when dialog throws', async () => {
  let attempt = 0;
  const controller = createNativeDialogController({
    platform: 'darwin',
    dialog: {
      showOpenDialog: async () => {
        attempt += 1;
        if (attempt === 1) {
          throw new Error('AppKit transient failure');
        }
        return { canceled: false, filePaths: ['/tmp/recovered'] };
      },
      showSaveDialog: async () => {
        throw new Error('save failure');
      },
    },
  });

  await assert.rejects(
    () => controller.showNativeOpenDialog({ properties: ['openDirectory'] }),
    /AppKit transient failure/,
  );
  assert.equal(controller.isDialogOpen(), false);

  const recovered = await controller.showNativeOpenDialog({ properties: ['openDirectory'] });
  assert.deepEqual(recovered, { canceled: false, filePaths: ['/tmp/recovered'] });
  assert.equal(controller.isDialogOpen(), false);

  await assert.rejects(
    () => controller.showNativeSaveDialog({ defaultPath: 'x.mp4' }),
    /save failure/,
  );
  assert.equal(controller.isDialogOpen(), false);
});

test('electron/src/main.ts routes all open/save dialogs through nativeDialogs.ts and surfaces busy errors', () => {
  const mainSource = fs.readFileSync(path.join(ELECTRON_DIR, 'src', 'main.ts'), 'utf8');
  assert.equal(
    /dialog\.show(Open|Save)Dialog\b/.test(mainSource),
    false,
    'main.ts must not call dialog.showOpenDialog or dialog.showSaveDialog directly',
  );
  assert.match(mainSource, /createNativeDialogController/);
  assert.match(mainSource, /if \(result\.busy\)/);
  assert.match(mainSource, /NATIVE_DIALOG_BUSY_MESSAGE/);
});
