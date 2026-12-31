export const DEFAULT_CHROMIUM_MAJOR = '156';

const LEAKED_BRAND_PATTERN = /electron|edzet/i;
const GREASE_CHARS = [' ', '(', ':', '-', '.', '/', ')', ';', '=', '?', '_'] as const;
const GREASE_VERSIONS = ['8', '99', '24'] as const;

export interface BrowserTabRequestHeaderOptions {
  url?: string;
  resourceType?: string;
  nativeElectronUserAgent?: string;
  platform?: NodeJS.Platform | string;
  mobile?: boolean;
}

/**
 * Extracts the major Chromium version from a full version string like
 * "156.0.8078.159" -> "156".
 */
export function extractChromiumMajorVersion(chromiumVersion?: string): string {
  const trimmed = String(chromiumVersion ?? '').trim();
  const match = /^(\d+)/.exec(trimmed);
  if (!match) {
    return DEFAULT_CHROMIUM_MAJOR;
  }
  const parsed = Number.parseInt(match[1], 10);
  if (!Number.isInteger(parsed) || parsed <= 0) {
    return DEFAULT_CHROMIUM_MAJOR;
  }
  return String(parsed);
}

/**
 * Builds a clean, standard desktop Chromium User-Agent string without
 * "Electron/..." or "Edzet Electron/..." tokens.
 */
export function buildCleanBrowserUserAgent(
  chromiumVersion?: string,
  platform: NodeJS.Platform | string = process.platform,
  arch: string = process.arch,
): string {
  const major = extractChromiumMajorVersion(chromiumVersion);
  switch (platform) {
    case 'darwin':
      return `Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/${major}.0.0.0 Safari/537.36`;
    case 'win32':
      return `Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/${major}.0.0.0 Safari/537.36`;
    default: {
      const normalizedArch = String(arch ?? '').trim().toLowerCase();
      const linuxArch =
        normalizedArch === 'arm64' || normalizedArch === 'aarch64' ? 'aarch64' : 'x86_64';
      return `Mozilla/5.0 (X11; Linux ${linuxArch}) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/${major}.0.0.0 Safari/537.36`;
    }
  }
}

/**
 * Builds a clean mobile Chromium User-Agent string for mobile viewport
 * emulation without leaking Electron or Edzet tokens.
 */
export function buildMobileBrowserUserAgent(chromiumVersion?: string): string {
  const major = extractChromiumMajorVersion(chromiumVersion);
  return `Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/${major}.0.0.0 Mobile Safari/537.36`;
}

/**
 * Builds a clean tablet Chromium User-Agent string for tablet viewport
 * emulation without leaking Electron or Edzet tokens.
 */
export function buildTabletBrowserUserAgent(chromiumVersion?: string): string {
  const major = extractChromiumMajorVersion(chromiumVersion);
  return `Mozilla/5.0 (Linux; Android 14; Pixel Tablet) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/${major}.0.0.0 Safari/537.36`;
}

/**
 * Formats an Accept-Language header list from an OS/Electron locale string
 * (e.g. "en-US" -> "en-US,en").
 */
export function buildAcceptLanguages(locale?: string): string {
  const normalized = String(locale ?? '')
    .trim()
    .replace(/_/g, '-');
  if (!normalized) {
    return 'en-US,en';
  }
  const regionMatch = /^([a-zA-Z]{2,3})-([a-zA-Z0-9-]+)$/.exec(normalized);
  if (regionMatch) {
    const base = regionMatch[1].toLowerCase();
    return `${normalized},${base}`;
  }
  if (/^en$/i.test(normalized)) {
    return 'en-US,en';
  }
  return normalized;
}

/**
 * Splits a structured-header brand list (e.g. Sec-CH-UA) on top-level commas
 * without breaking quoted strings that contain commas.
 */
function splitClientHintBrands(rawHeader: string): string[] {
  const items: string[] = [];
  let current = '';
  let inQuotes = false;
  let escaped = false;

  for (let i = 0; i < rawHeader.length; i++) {
    const ch = rawHeader[i];
    if (escaped) {
      current += ch;
      escaped = false;
      continue;
    }
    if (ch === '\\' && inQuotes) {
      current += ch;
      escaped = true;
      continue;
    }
    if (ch === '"') {
      inQuotes = !inQuotes;
      current += ch;
      continue;
    }
    if (ch === ',' && !inQuotes) {
      const trimmed = current.trim();
      if (trimmed) {
        items.push(trimmed);
      }
      current = '';
      continue;
    }
    current += ch;
  }

  const tail = current.trim();
  if (tail) {
    items.push(tail);
  }
  return items;
}

/**
 * Strips any "Electron" or "Edzet" brand entries from a Sec-CH-UA or
 * Sec-CH-UA-Full-Version-List header while preserving Chromium's native brands.
 */
export function sanitizeSecChUaHeader(
  rawHeader: string,
  chromiumVersion?: string,
  fullVersionList = false,
): string {
  const items = splitClientHintBrands(rawHeader);
  const filtered = items.filter((item) => !LEAKED_BRAND_PATTERN.test(item));
  if (filtered.length > 0) {
    return filtered.join(', ');
  }

  const major = extractChromiumMajorVersion(chromiumVersion);
  if (fullVersionList) {
    const full = /^\d+(?:\.\d+){1,3}$/.test(String(chromiumVersion ?? '').trim())
      ? String(chromiumVersion).trim()
      : `${major}.0.0.0`;
    return `"Chromium";v="${full}", "Not:A-Brand";v="24.0.0.0"`;
  }
  return `"Chromium";v="${major}", "Not:A-Brand";v="24"`;
}

/**
 * Builds a fallback unmodified Electron User-Agent string from Chromium and
 * Electron versions for unit tests or contexts where app.userAgentFallback
 * was not captured at startup.
 */
export function buildNativeElectronUserAgentFallback(
  chromiumVersion: string = process.versions.chrome ?? `${DEFAULT_CHROMIUM_MAJOR}.0.0.0`,
  electronVersion: string = process.versions.electron ?? '45.0.0',
  platform: NodeJS.Platform | string = process.platform,
  arch: string = process.arch,
): string {
  const chrome = String(chromiumVersion ?? '').trim() || `${DEFAULT_CHROMIUM_MAJOR}.0.0.0`;
  const electron = String(electronVersion ?? '').trim() || '45.0.0';
  const clean = buildCleanBrowserUserAgent(chrome, platform, arch);
  return clean.replace(
    /\(KHTML, like Gecko\) Chrome\/[^ ]+ Safari\/537\.36$/,
    `(KHTML, like Gecko) Edzet Chrome/${chrome} Electron/${electron} Safari/537.36`,
  );
}

/**
 * Matches strictly https://accounts.google.com/* (default HTTPS port only).
 * Google serves its lite sign-in flow (which succeeds in Electron) when it
 * receives an honest Electron User-Agent, whereas claiming a bare Chrome UA
 * without Chrome's embedder brands triggers /v3/signin/rejected.
 */
export function isGoogleAccountsUrl(rawUrl: string): boolean {
  const trimmed = String(rawUrl ?? '').trim();
  if (!trimmed) {
    return false;
  }
  try {
    const parsed = new URL(trimmed);
    return (
      parsed.protocol === 'https:' &&
      parsed.hostname.toLowerCase() === 'accounts.google.com' &&
      parsed.port === ''
    );
  } catch {
    return false;
  }
}

/**
 * Returns true for potentially trustworthy origins where Chromium sends
 * low-entropy User-Agent Client Hints: https: and loopback http:
 * (localhost, *.localhost, [::1], 127.0.0.0/8).
 */
export function isPotentiallyTrustworthyUrl(rawUrl: string): boolean {
  const trimmed = String(rawUrl ?? '').trim();
  if (!trimmed) {
    return false;
  }
  try {
    const { protocol, hostname } = new URL(trimmed);
    if (protocol === 'https:') {
      return true;
    }
    if (protocol !== 'http:') {
      return false;
    }
    const host = hostname.toLowerCase();
    return (
      host === 'localhost' ||
      host.endsWith('.localhost') ||
      host === '[::1]' ||
      host === '::1' ||
      /^127\.\d{1,3}\.\d{1,3}\.\d{1,3}$/.test(host)
    );
  } catch {
    return false;
  }
}

/**
 * Builds Chromium's low-entropy User-Agent Client Hints (sec-ch-ua,
 * sec-ch-ua-mobile, sec-ch-ua-platform) matching Chromium's standard
 * GenerateBrandVersionList GREASE brand list with no embedder brand.
 */
export function buildLowEntropyClientHints(
  chromiumVersion?: string,
  platform: NodeJS.Platform | string = process.platform,
  mobile = false,
): Record<string, string> {
  const major = Number.parseInt(extractChromiumMajorVersion(chromiumVersion), 10);
  const grease = `"Not${GREASE_CHARS[major % 11]}A${GREASE_CHARS[(major + 1) % 11]}Brand";v="${GREASE_VERSIONS[major % 3]}"`;
  const chromium = `"Chromium";v="${major}"`;
  const secChPlatform =
    platform === 'darwin'
      ? 'macOS'
      : platform === 'win32'
        ? 'Windows'
        : platform === 'android'
          ? 'Android'
          : 'Linux';
  return {
    'sec-ch-ua': major % 2 === 0 ? `${grease}, ${chromium}` : `${chromium}, ${grease}`,
    'sec-ch-ua-mobile': mobile ? '?1' : '?0',
    'sec-ch-ua-platform': `"${secChPlatform}"`,
  };
}

function findHeaderKeyCaseInsensitive(
  headers: Record<string, string>,
  lowerName: string,
): string | undefined {
  for (const key of Object.keys(headers)) {
    if (key.toLowerCase() === lowerName) {
      return key;
    }
  }
  return undefined;
}

/**
 * Prepares outgoing HTTP request headers for a browser tab:
 * - On trustworthy mainFrame/subFrame navigations where Electron omits
 *   sec-ch-ua, injects Chromium's matching low-entropy Client Hints.
 * - On https://accounts.google.com/*, routes the unmodified native Electron
 *   User-Agent so Google serves its Electron lite sign-in flow instead of
 *   rejecting an embedded browser claiming a Chrome UA.
 * - On all other URLs, ensures Electron/Edzet tokens never leak in User-Agent
 *   or Sec-CH-UA headers.
 *
 * Mutates `headers` in place only when changes are needed and returns true if modified.
 */
export function sanitizeRequestHeadersForBrowserTab(
  headers: Record<string, string>,
  cleanUserAgent: string,
  chromiumVersion?: string,
  options?: BrowserTabRequestHeaderOptions,
): boolean {
  let modified = false;

  const url = options?.url;
  const resourceType = options?.resourceType;
  const isGoogle = Boolean(url && isGoogleAccountsUrl(url));
  const isNavigationFrame = resourceType === 'mainFrame' || resourceType === 'subFrame';

  // Electron adds low-entropy client hints to subresources only; inject matching
  // hints on trustworthy mainFrame/subFrame navigations when absent.
  if (isNavigationFrame && url && isPotentiallyTrustworthyUrl(url)) {
    if (!findHeaderKeyCaseInsensitive(headers, 'sec-ch-ua')) {
      const hints = buildLowEntropyClientHints(
        chromiumVersion,
        options?.platform,
        Boolean(options?.mobile),
      );
      for (const [hintKey, hintValue] of Object.entries(hints)) {
        if (!findHeaderKeyCaseInsensitive(headers, hintKey)) {
          headers[hintKey] = hintValue;
          modified = true;
        }
      }
    }
  }

  if (isGoogle) {
    const nativeUA = String(options?.nativeElectronUserAgent ?? '').trim();
    if (nativeUA) {
      const existingUaKey = findHeaderKeyCaseInsensitive(headers, 'user-agent');
      const uaKey = existingUaKey ?? 'User-Agent';
      if (headers[uaKey] !== nativeUA) {
        headers[uaKey] = nativeUA;
        modified = true;
      }
    }
    return modified;
  }

  for (const key of Object.keys(headers)) {
    const lower = key.toLowerCase();
    const value = headers[key];
    if (typeof value !== 'string') {
      continue;
    }

    if (lower === 'user-agent') {
      if (LEAKED_BRAND_PATTERN.test(value)) {
        headers[key] = cleanUserAgent;
        modified = true;
      }
      continue;
    }

    if (lower === 'sec-ch-ua' || lower === 'sec-ch-ua-full-version-list') {
      if (LEAKED_BRAND_PATTERN.test(value)) {
        headers[key] = sanitizeSecChUaHeader(
          value,
          chromiumVersion,
          lower === 'sec-ch-ua-full-version-list',
        );
        modified = true;
      }
    }
  }

  return modified;
}
