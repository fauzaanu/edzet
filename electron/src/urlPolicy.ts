import crypto from 'crypto';

const BLOCKED_NAVIGATION_SCHEMES = new Set([
  'file:',
  'chrome:',
  'chrome-extension:',
  'devtools:',
  'wails:',
  'javascript:',
  'data:',
  'blob:',
  'vbscript:',
  'view-source:',
  'filesystem:',
  'ftp:',
  'ws:',
  'wss:',
]);

const BLOCKED_SUBRESOURCE_SCHEMES = new Set([
  'file:',
  'chrome:',
  'chrome-extension:',
  'devtools:',
  'wails:',
  'vbscript:',
  'view-source:',
  'filesystem:',
  'ftp:',
]);

const ALLOWED_EXTERNAL_SCHEMES = new Set(['http:', 'https:', 'mailto:']);

export function isLoopbackHostname(hostname: string): boolean {
  const host = hostname.trim().toLowerCase().replace(/^\[|\]$/g, '');
  if (!host) return false;
  if (host === 'localhost' || host.endsWith('.localhost')) return true;
  if (host === '::1' || host === '0:0:0:0:0:0:0:1' || host === '::' || host === '0.0.0.0') {
    return true;
  }
  // 127.0.0.0/8
  if (/^127\.(?:[0-9]{1,3}\.){2}[0-9]{1,3}$/.test(host)) {
    return true;
  }
  // IPv4-mapped IPv6 ::ffff:127.x.x.x
  if (host.startsWith('::ffff:127.')) {
    return true;
  }
  return false;
}

export function normalizedPort(url: URL): string {
  if (url.port) return url.port;
  if (url.protocol === 'http:' || url.protocol === 'ws:') return '80';
  if (url.protocol === 'https:' || url.protocol === 'wss:') return '443';
  return '';
}

export class OriginPolicy {
  private readonly blockedLoopbackPorts = new Set<string>();
  private readonly blockedHosts = new Set<string>();
  private readonly allowedExtensionIds = new Set<string>();
  private blockAllLoopback = false;

  setAllowedExtensionIds(ids: Iterable<string>): void {
    this.allowedExtensionIds.clear();
    for (const rawId of ids) {
      const normalized = String(rawId ?? '').trim().toLowerCase();
      if (/^[a-p]{32}$/.test(normalized)) {
        this.allowedExtensionIds.add(normalized);
      }
    }
  }

  isAllowedExtensionUrl(rawUrl: string): boolean {
    let parsed: URL;
    try {
      parsed = new URL(rawUrl);
    } catch {
      return false;
    }
    if (parsed.protocol.toLowerCase() !== 'chrome-extension:') {
      return false;
    }
    const host = parsed.hostname.toLowerCase();
    return host.length > 0 && this.allowedExtensionIds.has(host);
  }

  blockOriginUrl(rawUrl: string): void {
    const trimmed = rawUrl.trim();
    if (!trimmed) return;
    let parsed: URL;
    try {
      parsed = new URL(trimmed);
    } catch {
      return;
    }
    const host = parsed.hostname.toLowerCase();
    const port = normalizedPort(parsed);
    if (isLoopbackHostname(host)) {
      if (port) {
        this.blockedLoopbackPorts.add(port);
      } else {
        this.blockAllLoopback = true;
      }
      return;
    }
    if (port) {
      this.blockedHosts.add(`${host}:${port}`);
    } else {
      this.blockedHosts.add(host);
    }
  }

  isBlockedOrigin(rawUrl: string): boolean {
    let parsed: URL;
    try {
      parsed = new URL(rawUrl);
    } catch {
      return false;
    }
    const host = parsed.hostname.toLowerCase();
    const port = normalizedPort(parsed);
    if (isLoopbackHostname(host)) {
      if (this.blockAllLoopback) return true;
      if (port && this.blockedLoopbackPorts.has(port)) return true;
    }
    if (this.blockedHosts.has(host)) return true;
    if (port && this.blockedHosts.has(`${host}:${port}`)) return true;
    return false;
  }

  /**
   * Validates whether a browser tab may navigate to or request rawUrl.
   */
  isBlockedRequest(rawUrl: string, isMainFrame: boolean): boolean {
    const trimmed = rawUrl.trim();
    if (!trimmed) return false;
    if (trimmed === 'about:blank') return false;

    let parsed: URL;
    try {
      parsed = new URL(trimmed);
    } catch {
      return isMainFrame;
    }

    const scheme = parsed.protocol.toLowerCase();
    if (scheme === 'chrome-extension:' && this.isAllowedExtensionUrl(trimmed)) {
      return false;
    }
    if (isMainFrame) {
      if (BLOCKED_NAVIGATION_SCHEMES.has(scheme)) {
        return true;
      }
      if (scheme !== 'http:' && scheme !== 'https:' && scheme !== 'about:') {
        return true;
      }
    } else {
      if (BLOCKED_SUBRESOURCE_SCHEMES.has(scheme)) {
        return true;
      }
    }

    return this.isBlockedOrigin(trimmed);
  }

  /**
   * Validates whether a browser download URL may proceed.
   * - http:/https:: must have a hostname and not target a blocked origin.
   * - blob:: allowed only when the embedded inner URL uses http:/https: and is
   *   not blocked. Strictly blocks blob:null, blob:file://, blob:http://<blocked>, etc.
   * - data:: allowed only when non-empty (includes a comma separator) and pageUrl
   *   (when present and non-about:blank) is an allowed non-blocked http:/https:
   *   (or allowed chrome-extension:) page.
   * - chrome-extension:: allowed only for explicitly allowed installed extensions.
   * - All other schemes (file:, javascript:, chrome:, about:, ftp:, etc.) are blocked.
   */
  isBlockedDownloadRequest(downloadUrl: string, pageUrl?: string): boolean {
    const trimmed = String(downloadUrl ?? '').trim();
    if (!trimmed) return true;
    if (/[\r\n\0]/.test(trimmed)) return true;

    let parsed: URL;
    try {
      parsed = new URL(trimmed);
    } catch {
      return true;
    }

    const scheme = parsed.protocol.toLowerCase();
    if (scheme === 'http:' || scheme === 'https:') {
      if (trimmed.includes('\\')) return true;
      return !parsed.hostname || this.isBlockedOrigin(trimmed);
    }
    if (scheme === 'chrome-extension:') {
      if (trimmed.includes('\\')) return true;
      return !this.isAllowedExtensionUrl(trimmed);
    }
    if (scheme === 'blob:') {
      if (trimmed.includes('\\')) return true;
      const inner = trimmed.slice('blob:'.length);
      const innerLower = inner.toLowerCase();
      if (!inner || innerLower === 'null' || innerLower.startsWith('null/')) {
        return true;
      }
      let innerParsed: URL;
      try {
        innerParsed = new URL(inner);
      } catch {
        return true;
      }
      const innerScheme = innerParsed.protocol.toLowerCase();
      if (innerScheme !== 'http:' && innerScheme !== 'https:') {
        return true;
      }
      if (!innerParsed.hostname) {
        return true;
      }
      return this.isBlockedRequest(inner, true);
    }
    if (scheme === 'data:') {
      if (!trimmed.includes(',')) {
        return true;
      }
      const trimmedPage = String(pageUrl ?? '').trim();
      if (trimmedPage && trimmedPage.toLowerCase() !== 'about:blank') {
        if (/[\r\n\0\\]/.test(trimmedPage)) return true;
        let pageParsed: URL;
        try {
          pageParsed = new URL(trimmedPage);
        } catch {
          return true;
        }
        const pageScheme = pageParsed.protocol.toLowerCase();
        if (pageScheme === 'chrome-extension:') {
          return !this.isAllowedExtensionUrl(trimmedPage);
        }
        if (pageScheme !== 'http:' && pageScheme !== 'https:') {
          return true;
        }
        if (!pageParsed.hostname || this.isBlockedRequest(trimmedPage, true)) {
          return true;
        }
      }
      return false;
    }

    return true;
  }
}

/**
 * Validates that an external URL uses an allowed scheme (http:, https:, mailto:).
 */
export function validateExternalUrl(rawUrl: string): string {
  const trimmed = String(rawUrl ?? '').trim();
  if (!trimmed) {
    throw new Error('External URL cannot be empty');
  }
  let parsed: URL;
  try {
    parsed = new URL(trimmed);
  } catch {
    throw new Error(`Invalid external URL: ${trimmed}`);
  }
  if (!ALLOWED_EXTERNAL_SCHEMES.has(parsed.protocol.toLowerCase())) {
    throw new Error(`Disallowed external URL scheme: ${parsed.protocol}`);
  }
  return parsed.toString();
}

/**
 * Converts Electron's webRequest resourceType into a normalized resource type token.
 */
export function normalizeElectronResourceType(rt: string | undefined): string {
  switch ((rt ?? '').trim()) {
    case 'mainFrame':
      return 'main_frame';
    case 'subFrame':
      return 'sub_frame';
    case 'stylesheet':
      return 'stylesheet';
    case 'script':
      return 'script';
    case 'image':
      return 'image';
    case 'font':
      return 'font';
    case 'object':
      return 'object';
    case 'xhr':
      return 'xmlhttprequest';
    case 'ping':
      return 'ping';
    case 'cspReport':
      return 'csp_report';
    case 'media':
      return 'media';
    case 'webSocket':
      return 'websocket';
    default:
      return 'other';
  }
}

/**
 * Produces a stable, safe Electron session partition suffix for a profileDir.
 */
export function sanitizeProfilePartition(profileDir: string | undefined): string {
  const trimmed = (profileDir ?? '').trim();
  if (!trimmed || trimmed === 'default') {
    return 'default';
  }
  // If it's already a clean short profile name, keep it readable; otherwise hash it.
  if (/^[a-zA-Z0-9_-]{1,32}$/.test(trimmed)) {
    return trimmed.toLowerCase();
  }
  const digest = crypto.createHash('sha256').update(trimmed).digest('hex').slice(0, 16);
  return `p-${digest}`;
}

const SENSITIVE_AUTH_EXACT_HOSTS = new Set([
  'accounts.google.com',
  'accounts.youtube.com',
  'ogs.google.com',
  'myaccount.google.com',
  'consent.google.com',
  'consent.youtube.com',
  'login.microsoftonline.com',
  'login.live.com',
  'login.microsoft.com',
  'account.live.com',
  'appleid.apple.com',
  'idmsa.apple.com',
  'login.yahoo.com',
  'id.atlassian.com',
  'signin.aws.amazon.com',
  'accounts.firefox.com',
  'auth.openai.com',
  'login.salesforce.com',
]);

const SENSITIVE_AUTH_DOMAIN_SUFFIXES = [
  'auth0.com',
  'okta.com',
  'oktapreview.com',
  'onelogin.com',
  'duosecurity.com',
  'b2clogin.com',
];

/**
 * Returns true when rawUrl targets a sensitive authentication / SSO origin
 * (such as Google, Microsoft, Apple, Auth0, or Okta sign-in) where attaching
 * DevTools / CDP must be avoided so sign-in and 2FA challenges succeed cleanly.
 */
export function isSensitiveAuthUrl(rawUrl: string): boolean {
  const trimmed = String(rawUrl ?? '').trim();
  if (!trimmed) return false;
  let parsed: URL;
  try {
    parsed = new URL(trimmed);
  } catch {
    return false;
  }
  const scheme = parsed.protocol.toLowerCase();
  if (scheme !== 'http:' && scheme !== 'https:') {
    return false;
  }
  const host = parsed.hostname.toLowerCase().replace(/\.+$/, '');
  if (!host) return false;
  if (SENSITIVE_AUTH_EXACT_HOSTS.has(host)) {
    return true;
  }
  for (const suffix of SENSITIVE_AUTH_DOMAIN_SUFFIXES) {
    if (host === suffix || host.endsWith(`.${suffix}`)) {
      return true;
    }
  }
  if (host === 'github.com') {
    const pathname = parsed.pathname.toLowerCase();
    if (
      pathname === '/login' ||
      pathname.startsWith('/login/') ||
      pathname === '/sessions' ||
      pathname.startsWith('/sessions/')
    ) {
      return true;
    }
  }
  return false;
}

/**
 * Heuristic matching common OAuth / SSO popup authorization URLs.
 */
export function isLikelyOAuthUrl(rawUrl: string): boolean {
  if (isSensitiveAuthUrl(rawUrl)) {
    return true;
  }
  try {
    const u = new URL(rawUrl);
    const full = `${u.hostname}${u.pathname}${u.search}`.toLowerCase();
    return (
      full.includes('oauth') ||
      full.includes('authorize') ||
      full.includes('accounts.google.com') ||
      full.includes('login.microsoftonline.com') ||
      full.includes('github.com/login') ||
      full.includes('appleid.apple.com')
    );
  } catch {
    return false;
  }
}
