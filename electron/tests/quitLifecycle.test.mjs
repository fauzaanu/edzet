import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import readline from 'node:readline';
import test from 'node:test';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';

const require = createRequire(import.meta.url);
const WebSocket = require('ws');
const {
  CORE_FORCE_KILL_TIMEOUT_MS,
  HARD_EXIT_TIMEOUT_MS,
  createQuitFinalizer,
  parseCoreHandshakeLine,
  shouldBypassPreventUnload,
  shouldQuitOnWindowAllClosed,
} = require('../dist/main.js');

const ELECTRON_DIR = path.resolve(path.dirname(fileURLToPath(new URL(import.meta.url))), '..');
const REPO_ROOT = path.resolve(ELECTRON_DIR, '..');

test('shouldQuitOnWindowAllClosed returns true on macOS (darwin) and all other platforms', () => {
  assert.equal(shouldQuitOnWindowAllClosed('darwin'), true);
  assert.equal(shouldQuitOnWindowAllClosed('win32'), true);
  assert.equal(shouldQuitOnWindowAllClosed('linux'), true);
});

test('shouldBypassPreventUnload allows beforeunload veto only when not closing or quitting', () => {
  assert.equal(shouldBypassPreventUnload({ isQuitting: false, allowWindowClose: false }), false);
  assert.equal(shouldBypassPreventUnload({ isQuitting: true, allowWindowClose: false }), true);
  assert.equal(shouldBypassPreventUnload({ isQuitting: false, allowWindowClose: true }), true);
  assert.equal(shouldBypassPreventUnload({ isQuitting: true, allowWindowClose: true }), true);
});

test('createQuitFinalizer tears down runtime, destroys all windows, is idempotent, and clears core timer on clean exit', () => {
  assert.ok(CORE_FORCE_KILL_TIMEOUT_MS > 0 && CORE_FORCE_KILL_TIMEOUT_MS < HARD_EXIT_TIMEOUT_MS);

  const steps = [];
  const signals = [];
  const exitListeners = [];
  const timers = [];
  const clearedTimers = new Set();

  const fakeCore = {
    exitCode: null,
    signalCode: null,
    kill: (sig) => {
      signals.push(sig);
      return true;
    },
    once: (ev, fn) => {
      if (ev === 'exit') exitListeners.push(fn);
    },
  };
  let coreRef = fakeCore;

  let mainDestroyed = false;
  let audienceDestroyed = false;
  const alreadyDestroyedWin = {
    isDestroyed: () => true,
    destroy: () => {
      throw new Error('should not destroy an already-destroyed window');
    },
  };
  const mainWin = {
    isDestroyed: () => mainDestroyed,
    destroy: () => {
      mainDestroyed = true;
      steps.push('destroy:main');
    },
  };
  const audienceWin = {
    isDestroyed: () => audienceDestroyed,
    destroy: () => {
      audienceDestroyed = true;
      steps.push('destroy:audience');
    },
  };

  let appQuitCalls = 0;
  const appExitCalls = [];

  const finalizer = createQuitFinalizer({
    onBeginQuit: () => steps.push('beginQuit'),
    flushWindowState: () => steps.push('flushWindowState'),
    clearCapability: () => steps.push('clearCapability'),
    disposeRecorderTray: () => steps.push('disposeRecorderTray'),
    shutdownBrowserTabs: () => steps.push('shutdownBrowserTabs'),
    closeShellBridge: () => steps.push('closeShellBridge'),
    getCoreProcess: () => coreRef,
    clearCoreProcess: () => {
      coreRef = null;
    },
    getAllWindows: () => [mainWin, audienceWin, alreadyDestroyedWin],
    clearMainWindow: () => steps.push('clearMainWindow'),
    appQuit: () => {
      appQuitCalls++;
      steps.push('appQuit');
    },
    appExit: (code) => {
      appExitCalls.push(code);
    },
    coreForceKillTimeoutMs: 1_500,
    hardExitTimeoutMs: 2_000,
    setTimer: (fn, ms) => {
      const handle = {
        fn,
        ms,
        unrefCalled: false,
        unref() {
          this.unrefCalled = true;
          return this;
        },
      };
      timers.push(handle);
      return handle;
    },
    clearTimer: (handle) => {
      clearedTimers.add(handle);
    },
  });

  finalizer.finalizeQuit();
  // Second call is idempotent (only notifies onBeginQuit, never re-runs teardown/appQuit).
  finalizer.finalizeQuit();

  assert.equal(finalizer.isFinalized(), true);
  assert.equal(appQuitCalls, 1);
  assert.equal(coreRef, null);
  assert.deepEqual(signals, ['SIGTERM']);
  assert.deepEqual(steps, [
    'beginQuit',
    'flushWindowState',
    'clearCapability',
    'disposeRecorderTray',
    'shutdownBrowserTabs',
    'closeShellBridge',
    'destroy:main',
    'destroy:audience',
    'clearMainWindow',
    'appQuit',
    'beginQuit',
  ]);
  assert.equal(timers.length, 2);
  assert.equal(timers[0].ms, 1_500);
  assert.equal(timers[0].unrefCalled, true);
  assert.equal(timers[1].ms, 2_000);
  assert.equal(timers[1].unrefCalled, true);

  // When edzet-core exits cleanly on SIGTERM, the SIGKILL escalation timer is cleared.
  fakeCore.exitCode = 0;
  for (const fn of exitListeners) fn();
  assert.equal(clearedTimers.has(timers[0]), true);
  assert.deepEqual(signals, ['SIGTERM']);

  // If Electron still fails to exit after app.quit(), hard-exit guard calls app.exit(0) without SIGKILLing dead core.
  timers[1].fn();
  assert.deepEqual(signals, ['SIGTERM']);
  assert.deepEqual(appExitCalls, [0]);
});

test('createQuitFinalizer escalates to SIGKILL and calls app.exit(0) if core or Electron stalls', () => {
  const signals = [];
  const timers = [];
  const appExitCalls = [];

  const stuckCore = {
    exitCode: null,
    signalCode: null,
    kill: (sig) => {
      signals.push(sig);
      return true;
    },
    once: () => {},
  };
  let coreRef = stuckCore;

  const finalizer = createQuitFinalizer({
    getCoreProcess: () => coreRef,
    clearCoreProcess: () => {
      coreRef = null;
    },
    getAllWindows: () => [],
    appQuit: () => {},
    appExit: (code) => appExitCalls.push(code),
    coreForceKillTimeoutMs: 1_500,
    hardExitTimeoutMs: 2_000,
    setTimer: (fn, ms) => {
      const handle = { fn, ms, unref() { return this; } };
      timers.push(handle);
      return handle;
    },
    clearTimer: () => {},
  });

  finalizer.finalizeQuit();
  assert.deepEqual(signals, ['SIGTERM']);
  assert.equal(timers.length, 2);

  // Core ignores SIGTERM -> force-kill timer fires SIGKILL.
  timers[0].fn();
  assert.deepEqual(signals, ['SIGTERM', 'SIGKILL']);
  assert.deepEqual(appExitCalls, []);

  // Electron still stalls -> hard-exit timer forces app.exit(0).
  timers[1].fn();
  assert.deepEqual(appExitCalls, [0]);
});

test('main.ts wires window-all-closed, will-prevent-unload, before-quit, close race guard, and app.quit RPC to finalizeQuit', () => {
  const mainSrc = fs.readFileSync(path.join(ELECTRON_DIR, 'src/main.ts'), 'utf8');

  // window-all-closed must NOT skip macOS (darwin) anymore.
  assert.doesNotMatch(
    mainSrc,
    /app\.on\(['"]window-all-closed['"][\s\S]{0,160}process\.platform\s*!==\s*['"]darwin['"]/,
    'window-all-closed must quit on darwin as well as non-darwin',
  );
  assert.match(
    mainSrc,
    /app\.on\(['"]window-all-closed['"][\s\S]{0,160}shouldQuitOnWindowAllClosed\(process\.platform\)[\s\S]{0,80}finalizeQuit\(\)/,
  );

  // will-prevent-unload must be registered for both mainWindow and child windows.
  const willPreventMatches = mainSrc.match(/\.on\(['"]will-prevent-unload['"]/g) ?? [];
  assert.ok(
    willPreventMatches.length >= 2,
    `expected will-prevent-unload handler on both mainWindow and child windows, found ${willPreventMatches.length}`,
  );

  // win.on('close') must guard against beforeQuitInFlight to avoid double-calling window.closing.
  assert.match(mainSrc, /if\s*\(beforeQuitInFlight\s*\|\|\s*closeInFlight\)/);

  // bridge.handle('app.quit') must invoke finalizeQuit().
  assert.match(
    mainSrc,
    /bridge\.handle\(['"]app\.quit['"][\s\S]{0,200}finalizeQuit\(\)/,
  );

  // app.on('before-quit') must invoke finalizeQuit().
  assert.match(
    mainSrc,
    /app\.on\(['"]before-quit['"][\s\S]{0,600}finalizeQuit\(\)/,
  );
});

test('headless edzet-core exits cleanly with code 0 within 1s on SIGTERM with active WebSockets', async (t) => {
  if (process.platform === 'win32') {
    t.skip('POSIX SIGTERM lifecycle test runs on macOS/Linux');
    return;
  }
  const coreBin =
    (process.env.EDZET_CORE_BIN ?? '').trim() ||
    path.join(REPO_ROOT, 'build/bin/edzet-core');
  if (!fs.existsSync(coreBin)) {
    t.skip(`edzet-core binary not present at ${coreBin} (build with make macos-binary)`);
    return;
  }

  const tmpDataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-sigterm-node-'));
  let child = null;
  let eventsWs = null;
  let shellWs = null;

  try {
    child = spawn(coreBin, ['--headless'], {
      stdio: ['ignore', 'pipe', 'pipe'],
      env: {
        ...process.env,
        EDZET_DATA_DIR: tmpDataDir,
        EDZET_NO_SHELL: '1',
        EDZET_KEYCHAIN_SERVICE: 'com.edzet.test.sigterm',
        EDZET_OAUTH_SCHEME: 'edzet',
      },
    });

    const handshake = await new Promise((resolve, reject) => {
      const rl = readline.createInterface({ input: child.stdout });
      const timer = setTimeout(() => {
        rl.close();
        reject(new Error('Timed out waiting for edzet-core handshake'));
      }, 15_000);
      rl.once('line', (line) => {
        clearTimeout(timer);
        rl.close();
        try {
          resolve(parseCoreHandshakeLine(line));
        } catch (err) {
          reject(err);
        }
      });
      child.once('exit', (code, sig) => {
        clearTimeout(timer);
        rl.close();
        reject(new Error(`edzet-core exited before handshake (code=${code}, signal=${sig})`));
      });
    });

    // Connect active /edzet-rpc/events WebSocket and wait for "ready" frame.
    const eventsUrl = handshake.url.replace(/^http/, 'ws') + '/edzet-rpc/events';
    eventsWs = new WebSocket(eventsUrl, {
      headers: {
        'X-Edzet-Core-Cap': handshake.coreCapability,
        'X-Edzet-Window-Name': 'main',
      },
    });
    const readyFrame = await new Promise((resolve, reject) => {
      const timer = setTimeout(() => reject(new Error('Timed out waiting for events ready frame')), 5_000);
      eventsWs.once('error', (err) => {
        clearTimeout(timer);
        reject(err);
      });
      eventsWs.once('message', (data) => {
        clearTimeout(timer);
        resolve(JSON.parse(data.toString('utf8')));
      });
    });
    assert.equal(readyFrame.type, 'ready');

    // Connect active /edzet-shell/ws WebSocket as well.
    shellWs = new WebSocket(handshake.shellWs, {
      headers: {
        'X-Edzet-Shell-Token': handshake.shellToken,
      },
    });
    await new Promise((resolve, reject) => {
      const timer = setTimeout(() => reject(new Error('Timed out opening shell WS')), 5_000);
      shellWs.once('error', (err) => {
        clearTimeout(timer);
        reject(err);
      });
      shellWs.once('open', () => {
        clearTimeout(timer);
        resolve();
      });
    });

    // Send SIGTERM while BOTH WebSockets remain open and measure exit duration.
    const exitPromise = new Promise((resolve) => {
      child.once('exit', (code, signal) => resolve({ code, signal }));
    });
    const startedAt = Date.now();
    child.kill('SIGTERM');

    const outcome = await Promise.race([
      exitPromise,
      new Promise((_, reject) =>
        setTimeout(() => reject(new Error('edzet-core did not exit within 3s after SIGTERM')), 3_000),
      ),
    ]);
    const elapsedMs = Date.now() - startedAt;

    assert.equal(outcome.code, 0, `expected exit code 0, got code=${outcome.code} signal=${outcome.signal}`);
    assert.ok(
      elapsedMs < 1_000,
      `expected edzet-core to exit in < 1000ms on SIGTERM, took ${elapsedMs}ms`,
    );
  } finally {
    try {
      eventsWs?.terminate();
    } catch {
      // ignore
    }
    try {
      shellWs?.terminate();
    } catch {
      // ignore
    }
    if (child && child.exitCode === null && child.signalCode === null) {
      try {
        child.kill('SIGKILL');
      } catch {
        // ignore
      }
    }
    fs.rmSync(tmpDataDir, { recursive: true, force: true });
  }
});
