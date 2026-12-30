export const DEFAULT_CHROMIUM_MAJOR = '156';

const LEAKED_BRAND_PATTERN = /electron|edzet/i;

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
 * Ensures outgoing HTTP request headers for a browser tab never leak
 * Electron or Edzet tokens in User-Agent or Sec-CH-UA headers.
 * Mutates `headers` in place only when a leak is detected and returns true if modified.
 */
export function sanitizeRequestHeadersForBrowserTab(
  headers: Record<string, string>,
  cleanUserAgent: string,
  chromiumVersion?: string,
): boolean {
  let modified = false;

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
