import fs from 'fs';
import http from 'http';
import path from 'path';
import type { WebContents } from 'electron';

export interface DevToolsTargetInfo {
  id: string;
  type: string;
  title?: string;
  url?: string;
  webSocketDebuggerUrl?: string;
}

export interface CdpPortConfig {
  /** Port requested on command line (0 means Chromium chooses a free ephemeral port). */
  requestedPort: number;
  /** File path where Chromium writes the active DevTools port when port=0. */
  activePortFile: string;
}

/**
 * Parses EDZET_CDP_PORT if explicitly set; otherwise returns 0 so Chromium
 * binds an OS-assigned ephemeral loopback port with zero TOCTOU race.
 */
export function resolveRequestedCdpPort(env: NodeJS.ProcessEnv = process.env): number {
  const raw = (env.EDZET_CDP_PORT ?? '').trim();
  if (!raw) {
    return 0;
  }
  const parsed = Number.parseInt(raw, 10);
  if (!Number.isInteger(parsed) || parsed < 1 || parsed > 65535) {
    return 0;
  }
  return parsed;
}

/**
 * Removes any stale DevToolsActivePort file in userData before Chromium boots
 * so a crashed prior session cannot leak an outdated port number.
 */
export function clearStaleDevToolsPortFile(userDataDir: string): string {
  const portFile = path.join(userDataDir, 'DevToolsActivePort');
  try {
    if (fs.existsSync(portFile)) {
      fs.unlinkSync(portFile);
    }
  } catch {
    // Non-fatal: Chromium will overwrite the file when ready.
  }
  return portFile;
}

/**
 * Reads the active CDP port from Chromium's DevToolsActivePort file (with short
 * polling if Chromium is still flushing the file immediately after ready).
 */
export async function resolveActiveCdpPort(
  config: CdpPortConfig,
  waitMs = 3000,
): Promise<number> {
  if (config.requestedPort > 0) {
    return config.requestedPort;
  }

  const deadline = Date.now() + waitMs;
  while (true) {
    const port = readDevToolsActivePortSync(config.activePortFile);
    if (port > 0) {
      return port;
    }
    if (Date.now() >= deadline) {
      throw new Error(
        `Timed out waiting for Chromium DevToolsActivePort at ${config.activePortFile}`,
      );
    }
    await new Promise((resolve) => setTimeout(resolve, 25));
  }
}

export function readDevToolsActivePortSync(portFile: string): number {
  try {
    if (!fs.existsSync(portFile)) {
      return 0;
    }
    const content = fs.readFileSync(portFile, 'utf8');
    const firstLine = content.split(/\r?\n/)[0]?.trim() ?? '';
    const port = Number.parseInt(firstLine, 10);
    if (Number.isInteger(port) && port >= 1 && port <= 65535) {
      return port;
    }
  } catch {
    // Retry until file is ready.
  }
  return 0;
}

/**
 * Queries http://127.0.0.1:<cdpPort>/json/list for live DevTools page targets.
 */
export function fetchDevToolsTargets(
  cdpPort: number,
  timeoutMs = 2000,
): Promise<DevToolsTargetInfo[]> {
  return new Promise((resolve, reject) => {
    const req = http.get(
      {
        hostname: '127.0.0.1',
        port: cdpPort,
        path: '/json/list',
        timeout: timeoutMs,
      },
      (res) => {
        if ((res.statusCode ?? 0) < 200 || (res.statusCode ?? 0) >= 300) {
          res.resume();
          reject(new Error(`DevTools /json/list returned HTTP ${res.statusCode}`));
          return;
        }
        const chunks: Buffer[] = [];
        res.on('data', (chunk: Buffer) => chunks.push(chunk));
        res.on('end', () => {
          try {
            const parsed = JSON.parse(Buffer.concat(chunks).toString('utf8'));
            if (!Array.isArray(parsed)) {
              reject(new Error('DevTools /json/list did not return an array'));
              return;
            }
            resolve(parsed as DevToolsTargetInfo[]);
          } catch (err) {
            reject(err instanceof Error ? err : new Error(String(err)));
          }
        });
      },
    );

    req.on('timeout', () => {
      req.destroy(new Error(`DevTools /json/list timed out after ${timeoutMs}ms`));
    });
    req.on('error', (err) => reject(err));
  });
}

/**
 * Uses Electron's WebContents.debugger API (Target.getTargetInfo) to obtain the
 * exact Chromium CDP targetId for a specific WebContentsView. Detaches right
 * afterward if we initiated the attach so external CDP clients can connect
 * cleanly without conflicts.
 */
export async function resolveWebContentsTargetId(wc: WebContents): Promise<string> {
  if (wc.isDestroyed()) {
    throw new Error('WebContents is destroyed');
  }

  const dbg = wc.debugger;
  const wasAttached = dbg.isAttached();
  if (!wasAttached) {
    dbg.attach('1.3');
  }
  try {
    const response = (await dbg.sendCommand('Target.getTargetInfo')) as {
      targetInfo?: { targetId?: string };
    };
    const targetId = response?.targetInfo?.targetId?.trim();
    if (!targetId) {
      throw new Error('Target.getTargetInfo returned empty targetId');
    }
    return targetId;
  } finally {
    if (!wasAttached && !wc.isDestroyed() && dbg.isAttached()) {
      try {
        dbg.detach();
      } catch {
        // ignore detach errors during teardown
      }
    }
  }
}

/**
 * Resolves the exact DevTools WebSocket URL for a WebContentsView target by
 * matching its deterministic targetId against /json/list (with direct fallback
 * to ws://127.0.0.1:<cdpPort>/devtools/page/<targetId>).
 */
export async function resolveDevToolsEndpointForTarget(
  cdpPort: number,
  targetId: string,
): Promise<string> {
  if (cdpPort <= 0) {
    throw new Error('CDP port is not initialized');
  }
  if (!targetId) {
    throw new Error('CDP targetId is unavailable');
  }

  try {
    const targets = await fetchDevToolsTargets(cdpPort);
    const matched = targets.find((t) => t.id === targetId);
    if (matched?.webSocketDebuggerUrl) {
      return matched.webSocketDebuggerUrl;
    }
  } catch {
    // Fall back to deterministic targetId WebSocket URL below.
  }

  return `ws://127.0.0.1:${cdpPort}/devtools/page/${targetId}`;
}
