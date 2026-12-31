import crypto from 'crypto';
import fs from 'fs';
import https from 'https';
import path from 'path';
import zlib from 'zlib';
import {
  CompiledHostPermissions,
  compileHostPermissions,
} from './extensionApiBridge';
import {
  BrowserExtensionRecord,
  BrowserExtensionSource,
  BrowserExtensionSummary,
  ExtensionPopupState,
  OpenBrowserExtensionOptionsResult,
  RemoveBrowserExtensionResult,
  TriggerBrowserExtensionResult,
} from './types';

export type {
  BrowserExtensionRecord,
  BrowserExtensionSource,
  BrowserExtensionSummary,
  ExtensionPopupState,
  OpenBrowserExtensionOptionsResult,
  RemoveBrowserExtensionResult,
  TriggerBrowserExtensionResult,
} from './types';

export const MAX_CRX_DOWNLOAD_BYTES = 64 * 1024 * 1024; // 64 MiB
export const MAX_ZIP_UNCOMPRESSED_BYTES = 128 * 1024 * 1024; // 128 MiB
export const MAX_ZIP_ENTRIES = 5_000;
export const MAX_ICON_BYTES = 512 * 1024; // 512 KiB
const CRX_DOWNLOAD_TIMEOUT_MS = 30_000;
const CRX_MAX_REDIRECTS = 5;
const EXTENSION_ID_RE = /^[a-p]{32}$/;
const BROWSER_PARTITION_PREFIX = 'persist:edzet-';

export interface LoadedElectronExtensionLike {
  id: string;
  name?: string;
  version?: string;
}

export interface ExtensionSessionLike {
  extensions?: {
    loadExtension: (
      extPath: string,
      options?: { allowFileAccess: boolean },
    ) => Promise<LoadedElectronExtensionLike>;
    removeExtension: (extensionId: string) => void;
    getAllExtensions?: () => LoadedElectronExtensionLike[];
  };
  loadExtension?: (
    extPath: string,
    options?: { allowFileAccess: boolean },
  ) => Promise<LoadedElectronExtensionLike>;
  removeExtension?: (extensionId: string) => void;
  getAllExtensions?: () => LoadedElectronExtensionLike[];
}

export interface ParsedCrx {
  version: 2 | 3;
  zipBuffer: Buffer;
  crxId?: string;
  publicKeyBase64?: string;
}

export interface ParsedExtensionManifest {
  name: string;
  version: string;
  description: string;
  iconDataUrl?: string;
  defaultPopup?: string;
  sidePanelPath?: string;
  optionsPage?: string;
}

export interface ExtensionCommandDescriptor {
  readonly name: string;
  readonly description: string;
  readonly shortcut: string;
}

export interface ExtensionPermissionsSnapshot {
  readonly permissions: readonly string[];
  readonly hostPermissions: readonly string[];
  readonly permissionSet: ReadonlySet<string>;
  readonly compiledHostMatcher: CompiledHostPermissions;
}

interface CachedExtensionManifestMeta {
  readonly path: string;
  readonly version: string;
  readonly permissions: ExtensionPermissionsSnapshot;
  readonly commands: readonly ExtensionCommandDescriptor[];
}

const EMPTY_EXTENSION_COMMANDS: readonly ExtensionCommandDescriptor[] = Object.freeze([]);
const EMPTY_EXTENSION_PERMISSIONS: ExtensionPermissionsSnapshot = Object.freeze({
  permissions: Object.freeze([]),
  hostPermissions: Object.freeze([]),
  permissionSet: new Set<string>(),
  compiledHostMatcher: compileHostPermissions([]),
});

export interface BrowserExtensionManagerOptions {
  userDataDir: string;
  chromiumVersion?: string;
  onChanged?: (items: BrowserExtensionRecord[]) => void;
  onAllowedRuntimeIdsChanged?: (runtimeIds: Set<string>) => void;
  onExtensionDeactivated?: (extensionId: string) => void;
  /** Optional hook for deterministic offline unit tests. */
  downloadCrx?: (id: string, chromiumVersion: string) => Promise<Buffer>;
  now?: () => string;
}

export interface TriggerExtensionOptions {
  fromAi?: boolean;
  openInTab?: boolean;
  openPopup?: (record: BrowserExtensionRecord, url: string) => Promise<ExtensionPopupState | void>;
  openTabUrl?: (url: string) => Promise<string | void>;
  resolveSidePanelPath?: (record: BrowserExtensionRecord) => string | undefined;
  onActionClicked?: (record: BrowserExtensionRecord) => void | Promise<void>;
}

// ---------------------------------------------------------------------------
// Exported pure helpers (URL/ID parsing, CRX2/CRX3, safe ZIP, manifest, CWS)
// ---------------------------------------------------------------------------

/**
 * Verifies that a partition strictly belongs to an isolated Edzet Browser
 * session (`persist:edzet-*`). Extensions must NEVER be loaded into
 * mainWindow.webContents.session or detached Edzet app-shell windows.
 */
export function isAllowedBrowserPartition(partition: string): boolean {
  const trimmed = String(partition ?? '').trim();
  return (
    trimmed.startsWith(BROWSER_PARTITION_PREFIX) &&
    trimmed.length > BROWSER_PARTITION_PREFIX.length
  );
}

/**
 * Returns true strictly for Chrome Web Store HTTPS pages
 * (`https://chromewebstore.google.com/*` or `https://chrome.google.com/webstore*`).
 */
export function isChromeWebStoreUrl(rawUrl: string): boolean {
  const trimmed = String(rawUrl ?? '').trim();
  if (!trimmed) return false;
  let parsed: URL;
  try {
    parsed = new URL(trimmed);
  } catch {
    return false;
  }
  if (parsed.protocol.toLowerCase() !== 'https:') {
    return false;
  }
  const host = parsed.hostname.toLowerCase();
  if (host === 'chromewebstore.google.com') {
    return true;
  }
  if (host === 'chrome.google.com') {
    const p = parsed.pathname.toLowerCase();
    return p === '/webstore' || p.startsWith('/webstore/');
  }
  return false;
}

/**
 * Extracts a normalized 32-char `[a-p]` Chrome extension ID from either a raw
 * ID or a Chrome Web Store detail URL.
 */
export function extractWebStoreExtensionId(idOrUrl: string): string | null {
  const trimmed = String(idOrUrl ?? '').trim();
  if (!trimmed) return null;

  if (/^[a-p]{32}$/i.test(trimmed)) {
    return trimmed.toLowerCase();
  }

  let parsed: URL;
  try {
    parsed = new URL(trimmed);
  } catch {
    return null;
  }

  const proto = parsed.protocol.toLowerCase();
  if (proto !== 'https:' && proto !== 'http:') {
    return null;
  }

  const host = parsed.hostname.toLowerCase();
  const pathname = parsed.pathname;

  if (host === 'chromewebstore.google.com') {
    const match = pathname.match(/(?:^|\/)detail\/(?:[^/]+\/)?([a-p]{32})(?:\/|$)/i);
    return match ? match[1].toLowerCase() : null;
  }

  if (host === 'chrome.google.com' && /^\/webstore(?:\/|$)/i.test(pathname)) {
    const match = pathname.match(/\/webstore\/detail\/(?:[^/]+\/)?([a-p]{32})(?:\/|$)/i);
    return match ? match[1].toLowerCase() : null;
  }

  return null;
}

/**
 * Converts 16 raw bytes into Chrome's base16 `[a-p]{32}` extension ID alphabet.
 */
export function bytesToChromeExtensionId(bytes16: Buffer): string {
  if (bytes16.length < 16) {
    throw new Error('Expected at least 16 bytes for Chrome extension ID');
  }
  let out = '';
  for (let i = 0; i < 16; i++) {
    const b = bytes16[i];
    out += String.fromCharCode(97 + ((b >> 4) & 0x0f));
    out += String.fromCharCode(97 + (b & 0x0f));
  }
  return out;
}

/**
 * Derives a deterministic 32-char `[a-p]` Chrome extension ID from the SHA-256
 * digest of the given input bytes (matching Chrome's public-key ID derivation).
 */
export function deriveExtensionIdFromBytes(bytes: Buffer): string {
  const digest = crypto.createHash('sha256').update(bytes).digest();
  return bytesToChromeExtensionId(digest.subarray(0, 16));
}

export function buildChromeWebStoreDownloadUrl(id: string, chromiumVersion = '130.0.0.0'): string {
  const normId = extractWebStoreExtensionId(id);
  if (!normId) {
    throw new Error(`Invalid Chrome extension ID: ${id}`);
  }
  const prodVersion = String(chromiumVersion || '130.0.0.0').trim() || '130.0.0.0';
  return (
    `https://clients2.google.com/service/update2/crx` +
    `?response=redirect` +
    `&prodversion=${encodeURIComponent(prodVersion)}` +
    `&acceptformat=crx2,crx3` +
    `&x=id%3D${encodeURIComponent(normId)}%26uc`
  );
}

/**
 * Downloads a CRX archive over HTTPS, following up to 5 HTTPS redirects with
 * strict timeout and a 64 MiB body size cap.
 */
export function downloadHttpsBuffer(
  initialUrl: string,
  opts?: { maxBytes?: number; timeoutMs?: number; maxRedirects?: number },
): Promise<Buffer> {
  const maxBytes = opts?.maxBytes ?? MAX_CRX_DOWNLOAD_BYTES;
  const timeoutMs = opts?.timeoutMs ?? CRX_DOWNLOAD_TIMEOUT_MS;
  const maxRedirects = opts?.maxRedirects ?? CRX_MAX_REDIRECTS;

  const fetchOne = (targetUrl: string, redirectsLeft: number): Promise<Buffer> =>
    new Promise<Buffer>((resolve, reject) => {
      let parsed: URL;
      try {
        parsed = new URL(targetUrl);
      } catch {
        reject(new Error(`Invalid download URL: ${targetUrl}`));
        return;
      }
      if (parsed.protocol.toLowerCase() !== 'https:') {
        reject(new Error(`Refusing non-HTTPS extension download URL: ${parsed.protocol}`));
        return;
      }

      const req = https.get(
        parsed,
        {
          headers: {
            'User-Agent': `Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko) Chrome/${process.versions.chrome || '130.0.0.0'} Safari/537.36`,
            Accept: '*/*',
          },
          timeout: timeoutMs,
        },
        (res) => {
          const status = res.statusCode ?? 0;

          if (status >= 300 && status < 400 && res.headers.location) {
            res.resume();
            if (redirectsLeft <= 0) {
              reject(new Error('Too many redirects while downloading Chrome extension'));
              return;
            }
            let nextUrl: string;
            try {
              nextUrl = new URL(res.headers.location, parsed).toString();
            } catch {
              reject(new Error('Invalid redirect URL while downloading Chrome extension'));
              return;
            }
            void fetchOne(nextUrl, redirectsLeft - 1).then(resolve, reject);
            return;
          }

          if (status === 204) {
            res.resume();
            reject(new Error('Extension was not found or is unavailable on the Chrome Web Store'));
            return;
          }

          if (status !== 200) {
            res.resume();
            reject(new Error(`Chrome Web Store download failed with HTTP ${status}`));
            return;
          }

          const contentLength = Number(res.headers['content-length'] ?? 0);
          if (Number.isFinite(contentLength) && contentLength > maxBytes) {
            res.destroy();
            reject(new Error(`Extension archive exceeds maximum size (${maxBytes} bytes)`));
            return;
          }

          const chunks: Buffer[] = [];
          let total = 0;
          let failed = false;

          res.on('data', (chunk: Buffer) => {
            if (failed) return;
            total += chunk.length;
            if (total > maxBytes) {
              failed = true;
              res.destroy();
              reject(new Error(`Extension archive exceeds maximum size (${maxBytes} bytes)`));
              return;
            }
            chunks.push(chunk);
          });

          res.on('end', () => {
            if (failed) return;
            resolve(Buffer.concat(chunks, total));
          });

          res.on('error', (err) => {
            if (failed) return;
            failed = true;
            reject(err);
          });
        },
      );

      req.on('timeout', () => {
        req.destroy(new Error(`Timed out downloading Chrome extension after ${timeoutMs}ms`));
      });

      req.on('error', (err) => {
        reject(err);
      });
    });

  return fetchOne(initialUrl, maxRedirects);
}

// ---------------------------------------------------------------------------
// CRX2 / CRX3 binary parser
// ---------------------------------------------------------------------------

function readProtobufVarint(buf: Buffer, offset: number): { value: number; next: number } | null {
  let value = 0;
  let shift = 0;
  let pos = offset;
  while (pos < buf.length && shift <= 49) {
    const byte = buf[pos++];
    value += (byte & 0x7f) * 2 ** shift;
    if ((byte & 0x80) === 0) {
      return { value, next: pos };
    }
    shift += 7;
  }
  return null;
}

function skipProtobufField(buf: Buffer, offset: number, wireType: number): number | null {
  switch (wireType) {
    case 0: {
      const v = readProtobufVarint(buf, offset);
      return v ? v.next : null;
    }
    case 1:
      return offset + 8 <= buf.length ? offset + 8 : null;
    case 2: {
      const len = readProtobufVarint(buf, offset);
      if (!len || len.next + len.value > buf.length) return null;
      return len.next + len.value;
    }
    case 5:
      return offset + 4 <= buf.length ? offset + 4 : null;
    default:
      return null;
  }
}

/**
 * Extracts `crx_id` (16 bytes -> `[a-p]{32}`) from a CRX3 `CrxFileHeader`
 * protobuf payload (`field 10000: signed_header_data` -> `field 1: crx_id`).
 */
export function extractCrx3HeaderExtensionId(headerBuf: Buffer): string | undefined {
  let pos = 0;
  while (pos < headerBuf.length) {
    const tag = readProtobufVarint(headerBuf, pos);
    if (!tag) return undefined;
    pos = tag.next;
    const fieldNumber = Math.floor(tag.value / 8);
    const wireType = tag.value & 0x07;

    if (fieldNumber === 10000 && wireType === 2) {
      const len = readProtobufVarint(headerBuf, pos);
      if (!len || len.next + len.value > headerBuf.length) return undefined;
      const signedData = headerBuf.subarray(len.next, len.next + len.value);
      let sPos = 0;
      while (sPos < signedData.length) {
        const sTag = readProtobufVarint(signedData, sPos);
        if (!sTag) return undefined;
        sPos = sTag.next;
        const sField = Math.floor(sTag.value / 8);
        const sWire = sTag.value & 0x07;
        if (sField === 1 && sWire === 2) {
          const idLen = readProtobufVarint(signedData, sPos);
          if (!idLen || idLen.next + idLen.value > signedData.length) return undefined;
          if (idLen.value === 16) {
            return bytesToChromeExtensionId(signedData.subarray(idLen.next, idLen.next + 16));
          }
          sPos = idLen.next + idLen.value;
        } else {
          const next = skipProtobufField(signedData, sPos, sWire);
          if (next === null) return undefined;
          sPos = next;
        }
      }
      pos = len.next + len.value;
    } else {
      const next = skipProtobufField(headerBuf, pos, wireType);
      if (next === null) return undefined;
      pos = next;
    }
  }
  return undefined;
}

/**
 * Extracts matching DER SubjectPublicKeyInfo bytes from a CRX3 `CrxFileHeader`
 * (`field 2: sha256_with_rsa` / `field 3: sha256_with_ecdsa`, each containing
 * `field 1: public_key`). When `targetCrxId` is provided, prefers the proof key
 * whose SHA-256 digest derives `targetCrxId`.
 */
export function extractCrx3HeaderPublicKey(
  headerBuf: Buffer,
  targetCrxId?: string,
): Buffer | undefined {
  const candidates: Buffer[] = [];
  let pos = 0;
  while (pos < headerBuf.length) {
    const tag = readProtobufVarint(headerBuf, pos);
    if (!tag) break;
    pos = tag.next;
    const fieldNumber = Math.floor(tag.value / 8);
    const wireType = tag.value & 0x07;

    if ((fieldNumber === 2 || fieldNumber === 3) && wireType === 2) {
      const len = readProtobufVarint(headerBuf, pos);
      if (!len || len.next + len.value > headerBuf.length) break;
      const proof = headerBuf.subarray(len.next, len.next + len.value);
      let pPos = 0;
      while (pPos < proof.length) {
        const pTag = readProtobufVarint(proof, pPos);
        if (!pTag) break;
        pPos = pTag.next;
        const pField = Math.floor(pTag.value / 8);
        const pWire = pTag.value & 0x07;
        if (pField === 1 && pWire === 2) {
          const keyLen = readProtobufVarint(proof, pPos);
          if (!keyLen || keyLen.next + keyLen.value > proof.length) break;
          if (keyLen.value > 0) {
            candidates.push(proof.subarray(keyLen.next, keyLen.next + keyLen.value));
          }
          pPos = keyLen.next + keyLen.value;
        } else {
          const next = skipProtobufField(proof, pPos, pWire);
          if (next === null) break;
          pPos = next;
        }
      }
      pos = len.next + len.value;
    } else {
      const next = skipProtobufField(headerBuf, pos, wireType);
      if (next === null) break;
      pos = next;
    }
  }

  if (candidates.length === 0) return undefined;
  const normalizedTarget = targetCrxId?.trim().toLowerCase();
  if (normalizedTarget) {
    for (const keyBuf of candidates) {
      if (deriveExtensionIdFromBytes(keyBuf) === normalizedTarget) {
        return keyBuf;
      }
    }
  }
  return candidates[0];
}

/**
 * Parses a CRX2 or CRX3 buffer, returning its version, embedded ZIP payload,
 * derived Chrome extension ID, and base64-encoded DER public key when present.
 */
export function parseCrxBuffer(buf: Buffer): ParsedCrx {
  if (!Buffer.isBuffer(buf) || buf.length < 12) {
    throw new Error('Invalid CRX archive: buffer is too small');
  }
  // Magic: "Cr24"
  if (buf[0] !== 0x43 || buf[1] !== 0x72 || buf[2] !== 0x32 || buf[3] !== 0x34) {
    throw new Error('Invalid CRX archive: missing Cr24 header magic');
  }

  const version = buf.readUInt32LE(4);
  if (version === 3) {
    const headerLen = buf.readUInt32LE(8);
    const zipOffset = 12 + headerLen;
    if (zipOffset > buf.length) {
      throw new Error('Invalid CRX3 archive: header length exceeds archive size');
    }
    const headerBuf = buf.subarray(12, zipOffset);
    const headerCrxId = extractCrx3HeaderExtensionId(headerBuf);
    const pubKey = extractCrx3HeaderPublicKey(headerBuf, headerCrxId);
    const crxId = headerCrxId ?? (pubKey ? deriveExtensionIdFromBytes(pubKey) : undefined);
    const publicKeyBase64 = pubKey ? pubKey.toString('base64') : undefined;
    const zipBuffer = buf.subarray(zipOffset);
    if (zipBuffer.length < 22) {
      throw new Error('Invalid CRX3 archive: ZIP payload is truncated');
    }
    return {
      version: 3,
      zipBuffer,
      ...(crxId ? { crxId } : {}),
      ...(publicKeyBase64 ? { publicKeyBase64 } : {}),
    };
  }

  if (version === 2) {
    if (buf.length < 16) {
      throw new Error('Invalid CRX2 archive: header is truncated');
    }
    const pubKeyLen = buf.readUInt32LE(8);
    const sigLen = buf.readUInt32LE(12);
    const zipOffset = 16 + pubKeyLen + sigLen;
    if (zipOffset > buf.length) {
      throw new Error('Invalid CRX2 archive: header exceeds archive size');
    }
    const pubKey = buf.subarray(16, 16 + pubKeyLen);
    const crxId = pubKeyLen > 0 ? deriveExtensionIdFromBytes(pubKey) : undefined;
    const publicKeyBase64 = pubKeyLen > 0 ? pubKey.toString('base64') : undefined;
    const zipBuffer = buf.subarray(zipOffset);
    if (zipBuffer.length < 22) {
      throw new Error('Invalid CRX2 archive: ZIP payload is truncated');
    }
    return {
      version: 2,
      zipBuffer,
      ...(crxId ? { crxId } : {}),
      ...(publicKeyBase64 ? { publicKeyBase64 } : {}),
    };
  }

  throw new Error(`Unsupported CRX version: ${version}`);
}

/**
 * Injects the CRX public key into an unpacked extension's `manifest.json`
 * `"key"` field when not already present and when the key derives `expectedId`,
 * ensuring Chromium/Electron assigns the extension's stable Chrome Web Store ID.
 */
export function injectManifestPublicKeyIfMissing(
  extDir: string,
  publicKeyBase64: string | undefined,
  expectedId: string,
): boolean {
  const key = String(publicKeyBase64 ?? '').trim();
  if (!key) return false;
  let keyBytes: Buffer;
  try {
    keyBytes = Buffer.from(key, 'base64');
  } catch {
    return false;
  }
  if (keyBytes.length === 0) return false;
  if (deriveExtensionIdFromBytes(keyBytes) !== expectedId.toLowerCase()) {
    return false;
  }

  const manifestPath = path.join(extDir, 'manifest.json');
  if (!fs.existsSync(manifestPath)) return false;
  try {
    const raw = JSON.parse(fs.readFileSync(manifestPath, 'utf8')) as Record<string, unknown>;
    if (!raw || typeof raw !== 'object' || Array.isArray(raw)) {
      return false;
    }
    if (typeof raw.key === 'string' && raw.key.trim().length > 0) {
      return false;
    }
    raw.key = key;
    fs.writeFileSync(manifestPath, JSON.stringify(raw, null, 2) + '\n', 'utf8');
    return true;
  } catch {
    return false;
  }
}

// ---------------------------------------------------------------------------
// Safe Pure-Node ZIP Extractor (Central Directory + Local Header validation)
// ---------------------------------------------------------------------------

function findZipEocdOffset(zipBuf: Buffer): number {
  const minPos = Math.max(0, zipBuf.length - (22 + 0xffff));
  for (let pos = zipBuf.length - 22; pos >= minPos; pos--) {
    if (zipBuf.readUInt32LE(pos) === 0x06054b50) {
      const commentLen = zipBuf.readUInt16LE(pos + 20);
      if (pos + 22 + commentLen === zipBuf.length) {
        return pos;
      }
    }
  }
  return -1;
}

function validateSafeZipEntryPath(rawName: string, destRoot: string): {
  resolvedPath: string;
  isDir: boolean;
} {
  if (!rawName || rawName.includes('\0')) {
    throw new Error(`Invalid ZIP entry name: ${JSON.stringify(rawName)}`);
  }
  if (rawName.includes('\\')) {
    throw new Error(`ZIP path traversal rejected (backslash): ${rawName}`);
  }
  if (rawName.startsWith('/') || /^[a-zA-Z]:/.test(rawName)) {
    throw new Error(`ZIP path traversal rejected (absolute path): ${rawName}`);
  }

  const isDir = rawName.endsWith('/');
  const trimmed = isDir ? rawName.slice(0, -1) : rawName;
  if (!trimmed) {
    return { resolvedPath: destRoot, isDir: true };
  }

  const segments = trimmed.split('/');
  for (const seg of segments) {
    if (!seg || seg === '.' || seg === '..') {
      throw new Error(`ZIP path traversal rejected: ${rawName}`);
    }
  }

  const resolvedPath = path.resolve(destRoot, ...segments);
  const rootWithSep = destRoot.endsWith(path.sep) ? destRoot : destRoot + path.sep;
  if (resolvedPath !== destRoot && !resolvedPath.startsWith(rootWithSep)) {
    throw new Error(`ZIP path escapes extraction root: ${rawName}`);
  }

  return { resolvedPath, isDir };
}

/**
 * Extracts a ZIP archive into `destDir` using only Node built-ins (`zlib`, `fs`).
 * Defends against zip-slip path traversal, symlinks, invalid headers, and zip bombs
 * exceeding `maxUncompressedBytes` (default 128 MiB).
 */
export function extractZipSafely(
  zipBuf: Buffer,
  destDir: string,
  maxUncompressedBytes = MAX_ZIP_UNCOMPRESSED_BYTES,
): void {
  if (!Buffer.isBuffer(zipBuf) || zipBuf.length < 22) {
    throw new Error('Invalid ZIP archive: buffer is too small');
  }

  const eocdOffset = findZipEocdOffset(zipBuf);
  if (eocdOffset < 0) {
    throw new Error('Invalid ZIP archive: End of Central Directory record not found');
  }

  const totalEntries = zipBuf.readUInt16LE(eocdOffset + 10);
  const cdSize = zipBuf.readUInt32LE(eocdOffset + 12);
  const cdOffset = zipBuf.readUInt32LE(eocdOffset + 16);

  if (totalEntries === 0xffff || cdSize === 0xffffffff || cdOffset === 0xffffffff) {
    throw new Error('Unsupported ZIP64 archive');
  }
  if (totalEntries > MAX_ZIP_ENTRIES) {
    throw new Error(`ZIP archive has too many entries (${totalEntries} > ${MAX_ZIP_ENTRIES})`);
  }
  if (cdOffset + cdSize > eocdOffset) {
    throw new Error('Invalid ZIP archive: Central Directory out of bounds');
  }

  const destRoot = path.resolve(destDir);
  fs.mkdirSync(destRoot, { recursive: true });

  let pos = cdOffset;
  let totalExtractedBytes = 0;

  for (let i = 0; i < totalEntries; i++) {
    if (pos + 46 > cdOffset + cdSize) {
      throw new Error('Invalid ZIP archive: truncated Central Directory entry');
    }
    if (zipBuf.readUInt32LE(pos) !== 0x02014b50) {
      throw new Error('Invalid ZIP archive: corrupt Central Directory signature');
    }

    const versionMadeBy = zipBuf.readUInt16LE(pos + 4);
    const generalPurposeFlags = zipBuf.readUInt16LE(pos + 8);
    const compressionMethod = zipBuf.readUInt16LE(pos + 10);
    const compressedSize = zipBuf.readUInt32LE(pos + 20);
    const uncompressedSize = zipBuf.readUInt32LE(pos + 24);
    const fileNameLen = zipBuf.readUInt16LE(pos + 28);
    const extraLen = zipBuf.readUInt16LE(pos + 30);
    const commentLen = zipBuf.readUInt16LE(pos + 32);
    const externalFileAttrs = zipBuf.readUInt32LE(pos + 38);
    const localHeaderOffset = zipBuf.readUInt32LE(pos + 42);

    const nameStart = pos + 46;
    const nameEnd = nameStart + fileNameLen;
    if (nameEnd + extraLen + commentLen > cdOffset + cdSize) {
      throw new Error('Invalid ZIP archive: Central Directory entry exceeds bounds');
    }

    if ((generalPurposeFlags & 0x01) !== 0) {
      throw new Error('Encrypted ZIP archives are not supported');
    }

    const rawName = zipBuf.subarray(nameStart, nameEnd).toString('utf8');
    pos = nameEnd + extraLen + commentLen;

    // Reject symlinks (Unix S_IFLNK = 0o120000 in upper 16 bits of externalFileAttrs).
    const unixMode = (externalFileAttrs >>> 16) & 0o170000;
    const createdOnUnix = (versionMadeBy >>> 8) === 3;
    if (unixMode === 0o120000 || (createdOnUnix && unixMode === 0o120000)) {
      throw new Error(`ZIP archive contains disallowed symlink entry: ${rawName}`);
    }

    const { resolvedPath, isDir } = validateSafeZipEntryPath(rawName, destRoot);

    // Validate corresponding Local File Header.
    if (localHeaderOffset + 30 > zipBuf.length) {
      throw new Error(`Invalid ZIP archive: local header out of bounds for ${rawName}`);
    }
    if (zipBuf.readUInt32LE(localHeaderOffset) !== 0x04034b50) {
      throw new Error(`Invalid ZIP archive: corrupt local header signature for ${rawName}`);
    }

    const localNameLen = zipBuf.readUInt16LE(localHeaderOffset + 26);
    const localExtraLen = zipBuf.readUInt16LE(localHeaderOffset + 28);
    const dataStart = localHeaderOffset + 30 + localNameLen + localExtraLen;
    const dataEnd = dataStart + compressedSize;
    if (dataEnd > zipBuf.length) {
      throw new Error(`Invalid ZIP archive: entry data out of bounds for ${rawName}`);
    }

    if (isDir || unixMode === 0o040000) {
      fs.mkdirSync(resolvedPath, { recursive: true });
      continue;
    }

    if (totalExtractedBytes + uncompressedSize > maxUncompressedBytes) {
      throw new Error(
        `Extension ZIP exceeds maximum uncompressed size (${maxUncompressedBytes} bytes)`,
      );
    }

    const remainingBudget = maxUncompressedBytes - totalExtractedBytes;
    const compressedSlice = zipBuf.subarray(dataStart, dataEnd);
    let outputBuf: Buffer;

    if (compressionMethod === 0) {
      if (compressedSlice.length > remainingBudget) {
        throw new Error(
          `Extension ZIP exceeds maximum uncompressed size (${maxUncompressedBytes} bytes)`,
        );
      }
      outputBuf = compressedSlice;
    } else if (compressionMethod === 8) {
      try {
        outputBuf = zlib.inflateRawSync(compressedSlice, {
          maxOutputLength: remainingBudget,
        });
      } catch (err) {
        const msg = err instanceof Error ? err.message : String(err);
        if (/buffer length|maxOutputLength|ERR_BUFFER_TOO_LARGE/i.test(msg)) {
          throw new Error(
            `Extension ZIP exceeds maximum uncompressed size (${maxUncompressedBytes} bytes)`,
          );
        }
        throw new Error(`Failed to inflate ZIP entry ${rawName}: ${msg}`);
      }
    } else {
      throw new Error(
        `Unsupported ZIP compression method ${compressionMethod} for entry ${rawName}`,
      );
    }

    totalExtractedBytes += outputBuf.length;
    if (totalExtractedBytes > maxUncompressedBytes) {
      throw new Error(
        `Extension ZIP exceeds maximum uncompressed size (${maxUncompressedBytes} bytes)`,
      );
    }

    fs.mkdirSync(path.dirname(resolvedPath), { recursive: true });
    fs.writeFileSync(resolvedPath, outputBuf);
  }
}

// ---------------------------------------------------------------------------
// Manifest & icon parsing
// ---------------------------------------------------------------------------

function resolveSafeRelativeExtensionFile(extDir: string, relPath: unknown): string | undefined {
  if (typeof relPath !== 'string') return undefined;
  let cleaned = relPath.trim();
  if (!cleaned) return undefined;
  // Strip query/hash for file existence checks while preserving clean relative path.
  const [pathOnly] = cleaned.split(/[?#]/, 1);
  cleaned = pathOnly.replace(/^\/+/, '');
  if (!cleaned || cleaned.includes('\\') || cleaned.includes('\0')) {
    return undefined;
  }
  const segments = cleaned.split('/');
  if (segments.some((s) => !s || s === '.' || s === '..')) {
    return undefined;
  }
  const root = path.resolve(extDir);
  const resolved = path.resolve(root, ...segments);
  const rootWithSep = root.endsWith(path.sep) ? root : root + path.sep;
  if (!resolved.startsWith(rootWithSep)) {
    return undefined;
  }
  return segments.join('/');
}

function loadLocaleMessages(extDir: string, defaultLocale?: string): Record<string, string> {
  const candidates: string[] = [];
  if (defaultLocale && /^[a-zA-Z0-9_-]+$/.test(defaultLocale)) {
    candidates.push(defaultLocale);
  }
  candidates.push('en', 'en_US', 'en_GB');

  for (const locale of candidates) {
    const msgPath = path.join(extDir, '_locales', locale, 'messages.json');
    try {
      if (!fs.existsSync(msgPath)) continue;
      const raw = JSON.parse(fs.readFileSync(msgPath, 'utf8')) as Record<
        string,
        { message?: unknown }
      >;
      if (!raw || typeof raw !== 'object') continue;
      const out: Record<string, string> = {};
      for (const [key, val] of Object.entries(raw)) {
        if (val && typeof val === 'object' && typeof val.message === 'string') {
          out[key.toLowerCase()] = val.message;
        }
      }
      return out;
    } catch {
      // Try next locale fallback.
    }
  }
  return {};
}

function resolveI18nText(raw: unknown, messages: Record<string, string>): string {
  const text = typeof raw === 'string' ? raw.trim() : '';
  if (!text) return '';
  return text.replace(/__MSG_([a-zA-Z0-9_@]+)__/g, (full, key: string) => {
    const found = messages[key.toLowerCase()];
    return found !== undefined ? found : full;
  });
}

function detectSafeRasterImageMime(buf: Buffer): string | null {
  if (buf.length < 12) return null;
  // PNG: 89 50 4E 47 0D 0A 1A 0A
  if (
    buf[0] === 0x89 &&
    buf[1] === 0x50 &&
    buf[2] === 0x4e &&
    buf[3] === 0x47 &&
    buf[4] === 0x0d &&
    buf[5] === 0x0a &&
    buf[6] === 0x1a &&
    buf[7] === 0x0a
  ) {
    return 'image/png';
  }
  // JPEG: FF D8 FF
  if (buf[0] === 0xff && buf[1] === 0xd8 && buf[2] === 0xff) {
    return 'image/jpeg';
  }
  // WebP: RIFF....WEBP
  if (
    buf[0] === 0x52 &&
    buf[1] === 0x49 &&
    buf[2] === 0x46 &&
    buf[3] === 0x46 &&
    buf[8] === 0x57 &&
    buf[9] === 0x45 &&
    buf[10] === 0x42 &&
    buf[11] === 0x50
  ) {
    return 'image/webp';
  }
  return null;
}

function readBestIconDataUrl(
  extDir: string,
  iconsField: unknown,
): string | undefined {
  if (!iconsField || typeof iconsField !== 'object' || Array.isArray(iconsField)) {
    return undefined;
  }
  const icons = iconsField as Record<string, unknown>;
  const preferredSizes = ['128', '64', '48', '96', '32', '256', '16'];
  const otherKeys = Object.keys(icons)
    .filter((k) => !preferredSizes.includes(k))
    .sort((a, b) => Number(b) - Number(a));
  const orderedKeys = [...preferredSizes, ...otherKeys];

  for (const sizeKey of orderedKeys) {
    const safeRel = resolveSafeRelativeExtensionFile(extDir, icons[sizeKey]);
    if (!safeRel) continue;
    const fullPath = path.join(extDir, safeRel);
    try {
      const stat = fs.lstatSync(fullPath);
      if (!stat.isFile() || stat.isSymbolicLink() || stat.size <= 0 || stat.size > MAX_ICON_BYTES) {
        continue;
      }
      const bytes = fs.readFileSync(fullPath);
      const mime = detectSafeRasterImageMime(bytes);
      if (!mime) continue;
      return `data:${mime};base64,${bytes.toString('base64')}`;
    } catch {
      // Try next icon size.
    }
  }
  return undefined;
}

function extractManifestPermissions(
  manifest: Record<string, unknown>,
): ExtensionPermissionsSnapshot {
  const permissions: string[] = [];
  const hostPermissions: string[] = [];
  const rawPerms = Array.isArray(manifest.permissions) ? manifest.permissions : [];
  for (const item of rawPerms) {
    if (typeof item !== 'string') continue;
    const trimmed = item.trim();
    if (!trimmed) continue;
    if (trimmed === '<all_urls>' || trimmed.includes('://')) {
      hostPermissions.push(trimmed);
    } else {
      permissions.push(trimmed);
    }
  }
  const rawHostPerms = Array.isArray(manifest.host_permissions) ? manifest.host_permissions : [];
  for (const item of rawHostPerms) {
    if (typeof item === 'string' && item.trim()) {
      hostPermissions.push(item.trim());
    }
  }
  const frozenPermissions = Object.freeze(permissions);
  const frozenHostPermissions = Object.freeze(hostPermissions);
  return Object.freeze({
    permissions: frozenPermissions,
    hostPermissions: frozenHostPermissions,
    permissionSet: new Set<string>(frozenPermissions),
    compiledHostMatcher: compileHostPermissions(frozenHostPermissions),
  });
}

function extractManifestCommands(
  extDir: string,
  manifest: Record<string, unknown>,
  cachedMessages?: Record<string, string>,
): readonly ExtensionCommandDescriptor[] {
  const cmds = manifest.commands as Record<string, Record<string, unknown>> | undefined;
  if (!cmds || typeof cmds !== 'object' || Array.isArray(cmds)) {
    return EMPTY_EXTENSION_COMMANDS;
  }
  const entries = Object.entries(cmds);
  if (entries.length === 0) {
    return EMPTY_EXTENSION_COMMANDS;
  }

  let messages = cachedMessages;
  if (!messages) {
    const needsI18n = entries.some(
      ([, spec]) =>
        spec &&
        typeof spec === 'object' &&
        typeof spec.description === 'string' &&
        spec.description.includes('__MSG_'),
    );
    if (needsI18n) {
      const defaultLocale =
        typeof manifest.default_locale === 'string' ? manifest.default_locale.trim() : undefined;
      messages = loadLocaleMessages(extDir, defaultLocale);
    } else {
      messages = {};
    }
  }

  const out: ExtensionCommandDescriptor[] = [];
  for (const [name, spec] of entries) {
    if (!spec || typeof spec !== 'object') continue;
    const suggested = spec.suggested_key as Record<string, unknown> | undefined;
    const shortcut =
      (process.platform === 'darwin' && typeof suggested?.mac === 'string'
        ? suggested.mac
        : undefined) ??
      (typeof suggested?.default === 'string' ? suggested.default : '') ??
      '';
    out.push(
      Object.freeze({
        name,
        description: resolveI18nText(spec.description, messages),
        shortcut,
      }),
    );
  }
  return Object.freeze(out);
}

function readExtensionManifestMeta(extDir: string): {
  permissions: ExtensionPermissionsSnapshot;
  commands: readonly ExtensionCommandDescriptor[];
} {
  try {
    const manifestPath = path.join(extDir, 'manifest.json');
    if (!fs.existsSync(manifestPath)) {
      return {
        permissions: EMPTY_EXTENSION_PERMISSIONS,
        commands: EMPTY_EXTENSION_COMMANDS,
      };
    }
    const manifest = JSON.parse(fs.readFileSync(manifestPath, 'utf8')) as Record<string, unknown>;
    if (!manifest || typeof manifest !== 'object' || Array.isArray(manifest)) {
      return {
        permissions: EMPTY_EXTENSION_PERMISSIONS,
        commands: EMPTY_EXTENSION_COMMANDS,
      };
    }
    return {
      permissions: extractManifestPermissions(manifest),
      commands: extractManifestCommands(extDir, manifest),
    };
  } catch {
    return {
      permissions: EMPTY_EXTENSION_PERMISSIONS,
      commands: EMPTY_EXTENSION_COMMANDS,
    };
  }
}

function readExtensionSidePanelPath(extDir: string): string | undefined {
  const manifestPath = path.join(extDir, 'manifest.json');
  if (!fs.existsSync(manifestPath)) {
    return undefined;
  }
  const manifest = JSON.parse(fs.readFileSync(manifestPath, 'utf8')) as Record<string, unknown>;
  if (!manifest || typeof manifest !== 'object' || Array.isArray(manifest)) {
    return undefined;
  }
  const sidePanelObj = manifest.side_panel as Record<string, unknown> | undefined;
  return resolveSafeRelativeExtensionFile(extDir, sidePanelObj?.default_path);
}

function readExtensionManifestWithMeta(extDir: string): {
  manifest: ParsedExtensionManifest;
  permissions: ExtensionPermissionsSnapshot;
  commands: readonly ExtensionCommandDescriptor[];
} {
  const manifestPath = path.join(extDir, 'manifest.json');
  if (!fs.existsSync(manifestPath)) {
    throw new Error('Extension directory is missing manifest.json');
  }
  let manifest: Record<string, unknown>;
  try {
    manifest = JSON.parse(fs.readFileSync(manifestPath, 'utf8')) as Record<string, unknown>;
  } catch (err) {
    throw new Error(
      `Invalid manifest.json: ${err instanceof Error ? err.message : String(err)}`,
    );
  }
  if (!manifest || typeof manifest !== 'object' || Array.isArray(manifest)) {
    throw new Error('Invalid manifest.json: root must be a JSON object');
  }

  const manifestVersion = Number(manifest.manifest_version);
  if (manifestVersion !== 2 && manifestVersion !== 3) {
    throw new Error(`Unsupported manifest_version: ${String(manifest.manifest_version)}`);
  }

  const defaultLocale =
    typeof manifest.default_locale === 'string' ? manifest.default_locale.trim() : undefined;
  const rawName = typeof manifest.name === 'string' ? manifest.name : '';
  const rawDesc = typeof manifest.description === 'string' ? manifest.description : '';
  const cmdsObj = manifest.commands as Record<string, Record<string, unknown>> | undefined;
  const cmdsNeedI18n =
    Boolean(cmdsObj && typeof cmdsObj === 'object' && !Array.isArray(cmdsObj)) &&
    Object.values(cmdsObj!).some(
      (spec) =>
        spec &&
        typeof spec === 'object' &&
        typeof spec.description === 'string' &&
        spec.description.includes('__MSG_'),
    );
  const messages =
    rawName.includes('__MSG_') || rawDesc.includes('__MSG_') || cmdsNeedI18n
      ? loadLocaleMessages(extDir, defaultLocale)
      : {};

  const name = resolveI18nText(manifest.name, messages);
  if (!name) {
    throw new Error('Invalid manifest.json: missing name');
  }
  const version = typeof manifest.version === 'string' ? manifest.version.trim() : '';
  if (!version) {
    throw new Error('Invalid manifest.json: missing version');
  }
  const description = resolveI18nText(manifest.description, messages);

  const actionObj = (manifest.action ?? manifest.browser_action ?? manifest.page_action) as
    | Record<string, unknown>
    | undefined;
  const defaultPopup = resolveSafeRelativeExtensionFile(extDir, actionObj?.default_popup);

  const sidePanelObj = manifest.side_panel as Record<string, unknown> | undefined;
  const sidePanelPath = resolveSafeRelativeExtensionFile(extDir, sidePanelObj?.default_path);

  const optionsUiObj = manifest.options_ui as Record<string, unknown> | undefined;
  const optionsPage =
    resolveSafeRelativeExtensionFile(extDir, optionsUiObj?.page) ??
    resolveSafeRelativeExtensionFile(extDir, manifest.options_page);

  const iconDataUrl =
    readBestIconDataUrl(extDir, manifest.icons) ??
    readBestIconDataUrl(extDir, actionObj?.default_icon);

  return {
    manifest: {
      name,
      version,
      description,
      ...(iconDataUrl ? { iconDataUrl } : {}),
      ...(defaultPopup ? { defaultPopup } : {}),
      ...(sidePanelPath ? { sidePanelPath } : {}),
      ...(optionsPage ? { optionsPage } : {}),
    },
    permissions: extractManifestPermissions(manifest),
    commands: extractManifestCommands(extDir, manifest, messages),
  };
}

export function readExtensionManifest(extDir: string): ParsedExtensionManifest {
  return readExtensionManifestWithMeta(extDir).manifest;
}

// ---------------------------------------------------------------------------
// Chrome Web Store live "Add to Edzet" button bridge script
// ---------------------------------------------------------------------------

export interface ChromeWebStoreBridgeState {
  installedIds: string[];
  busyIds: string[];
  channelPrefix: string;
}

/**
 * Generates an idempotent, self-contained JS bridge injected into Chrome Web
 * Store tabs (`chromewebstore.google.com` / `chrome.google.com/webstore`) that
 * rewrites the primary install/remove button to "Add to Edzet" /
 * "Adding to Edzet…" / "Remove from Edzet" and forwards clicks to
 * BrowserTabManager over the per-tab validated sentinel channel.
 */
export function buildChromeWebStoreBridgeScript(state: ChromeWebStoreBridgeState): string {
  const initialPayload = JSON.stringify({
    installedIds: Array.from(new Set(state.installedIds)),
    busyIds: Array.from(new Set(state.busyIds)),
  });
  const prefixJson = JSON.stringify(state.channelPrefix);

  return `(() => {
  const CHANNEL_PREFIX = ${prefixJson};
  const INITIAL_STATE = ${initialPayload};
  const ID_RE = /(?:^|\\/)detail\\/(?:[^/]+\\/)?([a-p]{32})(?:\\/|$)/i;
  const BTN_TEXT_RE = /^(add to chrome|install|add extension|remove from chrome|add to edzet|adding to edzet\\.{0,3}|adding to edzet…|removing from edzet\\.{0,3}|removing from edzet…|remove from edzet)$/i;

  if (window.__edzetCwsBridge && typeof window.__edzetCwsSyncState === 'function') {
    window.__edzetCwsSyncState(INITIAL_STATE);
    return;
  }

  const state = {
    installedIds: new Set(INITIAL_STATE.installedIds || []),
    busyIds: new Set(INITIAL_STATE.busyIds || []),
  };

  function currentExtensionId() {
    try {
      const m = String(window.location && window.location.pathname || '').match(ID_RE);
      return m ? m[1].toLowerCase() : null;
    } catch {
      return null;
    }
  }

  function findLabelNode(btn) {
    const candidates = btn.querySelectorAll('span, div');
    for (let i = candidates.length - 1; i >= 0; i--) {
      const el = candidates[i];
      if (el.children.length === 0) {
        const txt = (el.textContent || '').trim();
        if (txt && BTN_TEXT_RE.test(txt)) {
          return el;
        }
      }
    }
    return btn;
  }

  function setButtonLabel(btn, nextLabel) {
    const target = findLabelNode(btn);
    if ((target.textContent || '').trim() !== nextLabel) {
      target.textContent = nextLabel;
    }
  }

  function isTargetCwsButton(el) {
    if (!el || el.nodeType !== 1) return false;
    if (el.dataset && el.dataset.edzetCwsBtn === '1') return true;
    const tag = (el.tagName || '').toUpperCase();
    if (tag !== 'BUTTON' && el.getAttribute('role') !== 'button') return false;
    const txt = (el.textContent || '').replace(/\\s+/g, ' ').trim();
    return Boolean(txt && BTN_TEXT_RE.test(txt));
  }

  function syncButtons() {
    const extId = currentExtensionId();
    if (!extId) return;

    const isBusy = state.busyIds.has(extId);
    const isInstalled = state.installedIds.has(extId);
    const nextLabel = isBusy
      ? (isInstalled ? 'Removing from Edzet…' : 'Adding to Edzet…')
      : (isInstalled ? 'Remove from Edzet' : 'Add to Edzet');
    const nextAction = isBusy ? 'busy' : (isInstalled ? 'remove' : 'install');

    const nodes = document.querySelectorAll('button, [role="button"], [data-edzet-cws-btn="1"]');
    for (const el of nodes) {
      if (!isTargetCwsButton(el)) continue;
      el.dataset.edzetCwsBtn = '1';
      el.dataset.edzetCwsId = extId;
      el.dataset.edzetCwsAction = nextAction;
      setButtonLabel(el, nextLabel);
      if ('disabled' in el) {
        el.disabled = isBusy;
      }
      el.setAttribute('aria-disabled', isBusy ? 'true' : 'false');
      el.setAttribute('aria-label', nextLabel);
    }
  }

  let syncScheduled = false;
  function scheduleSync() {
    if (syncScheduled) return;
    syncScheduled = true;
    const run = () => {
      syncScheduled = false;
      syncButtons();
    };
    if (typeof window.requestAnimationFrame === 'function') {
      window.requestAnimationFrame(run);
    } else {
      setTimeout(run, 16);
    }
  }

  function onDocumentClick(event) {
    const target = event.target;
    if (!target || typeof target.closest !== 'function') return;
    const btn = target.closest('[data-edzet-cws-btn="1"], button, [role="button"]');
    if (!btn || !isTargetCwsButton(btn)) return;

    const extId = currentExtensionId();
    if (!extId) return;

    event.preventDefault();
    event.stopPropagation();
    if (typeof event.stopImmediatePropagation === 'function') {
      event.stopImmediatePropagation();
    }

    if (state.busyIds.has(extId)) {
      return;
    }

    const action = state.installedIds.has(extId) ? 'remove' : 'install';
    state.busyIds.add(extId);
    syncButtons();

    try {
      console.debug(CHANNEL_PREFIX + JSON.stringify({ action, id: extId }));
    } catch {
      // ignore console failure
    }
  }

  document.addEventListener('click', onDocumentClick, { capture: true });

  window.__edzetCwsSyncState = function(nextState) {
    if (!nextState || typeof nextState !== 'object') return;
    if (Array.isArray(nextState.installedIds)) {
      state.installedIds = new Set(nextState.installedIds.map((s) => String(s).toLowerCase()));
    }
    if (Array.isArray(nextState.busyIds)) {
      state.busyIds = new Set(nextState.busyIds.map((s) => String(s).toLowerCase()));
    }
    syncButtons();
  };

  window.__edzetCwsBridge = {
    version: 1,
    sync: syncButtons,
  };

  if (typeof MutationObserver === 'function' && document.documentElement) {
    const observer = new MutationObserver(() => scheduleSync());
    observer.observe(document.documentElement, {
      childList: true,
      subtree: true,
      characterData: true,
    });
  }

  window.addEventListener('popstate', scheduleSync);
  window.addEventListener('hashchange', scheduleSync);

  syncButtons();
})();`;
}

// ---------------------------------------------------------------------------
// BrowserExtensionManager
// ---------------------------------------------------------------------------

interface PersistedRegistryFile {
  version: 1;
  extensions: BrowserExtensionRecord[];
}

export class BrowserExtensionManager {
  private readonly baseDir: string;
  private readonly registryPath: string;
  private readonly chromiumVersion: string;
  private readonly onChanged?: (items: BrowserExtensionRecord[]) => void;
  private readonly onAllowedRuntimeIdsChanged?: (runtimeIds: Set<string>) => void;
  private readonly onExtensionDeactivated?: (extensionId: string) => void;
  private readonly extraDeactivatedListeners = new Set<(extensionId: string) => void>();
  private readonly allowAiChatListeners = new Set<
    (extensionId: string, allowAiChat: boolean) => void
  >();
  private readonly downloadCrx: (id: string, chromiumVersion: string) => Promise<Buffer>;
  private readonly now: () => string;

  private readonly records = new Map<string, BrowserExtensionRecord>();
  private readonly runtimeIdIndex = new Map<string, string>();
  private readonly manifestMetaCache = new Map<string, CachedExtensionManifestMeta>();
  private readonly attachedSessions = new Map<string, ExtensionSessionLike>();
  private readonly loadedBySession = new WeakMap<ExtensionSessionLike, Map<string, string>>();
  private readonly loadingPromises = new Map<string, Promise<void>>();

  constructor(options: BrowserExtensionManagerOptions) {
    const rootDir = path.resolve(options.userDataDir);
    this.baseDir = path.join(rootDir, 'browser-extensions');
    this.registryPath = path.join(this.baseDir, 'registry.json');
    this.chromiumVersion = (options.chromiumVersion ?? process.versions.chrome ?? '130.0.0.0').trim() || '130.0.0.0';
    this.onChanged = options.onChanged;
    this.onAllowedRuntimeIdsChanged = options.onAllowedRuntimeIdsChanged;
    this.onExtensionDeactivated = options.onExtensionDeactivated;
    this.downloadCrx =
      options.downloadCrx ??
      ((id, chromeVer) =>
        downloadHttpsBuffer(buildChromeWebStoreDownloadUrl(id, chromeVer), {
          maxBytes: MAX_CRX_DOWNLOAD_BYTES,
          timeoutMs: CRX_DOWNLOAD_TIMEOUT_MS,
          maxRedirects: CRX_MAX_REDIRECTS,
        }));
    this.now = options.now ?? (() => new Date().toISOString());

    this.loadRegistryFromDisk();
    this.notifyAllowedRuntimeIds();
  }

  getBaseDir(): string {
    return this.baseDir;
  }

  getRegistryPath(): string {
    return this.registryPath;
  }

  /**
   * Returns all currently attached browser partitions (exclusively `persist:edzet-*`).
   */
  getAttachedPartitions(): string[] {
    return Array.from(this.attachedSessions.keys());
  }

  /**
   * Returns the set of enabled extension runtime IDs allowed to load
   * `chrome-extension://<runtimeId>/...` pages & subresources.
   */
  getAllowedRuntimeIds(): Set<string> {
    const allowed = new Set<string>();
    for (const rec of this.records.values()) {
      if (!rec.enabled) continue;
      const runtimeId = String(rec.runtimeId || '').trim().toLowerCase();
      if (EXTENSION_ID_RE.test(runtimeId)) {
        allowed.add(runtimeId);
      }
      const id = String(rec.id || '').trim().toLowerCase();
      if (EXTENSION_ID_RE.test(id)) {
        allowed.add(id);
      }
    }
    return allowed;
  }

  /**
   * Attaches an isolated Edzet Browser session (`persist:edzet-*`) and loads
   * all currently enabled extensions onto it idempotently.
   *
   * SECURITY INVARIANT: Strictly refuses any non-`persist:edzet-*` partition so
   * Chrome extensions can NEVER be loaded into mainWindow or app-shell sessions.
   */
  async attachSession(partition: string, ses: ExtensionSessionLike): Promise<void> {
    if (!isAllowedBrowserPartition(partition)) {
      throw new Error(
        `Refusing to attach Chrome extensions to non-browser partition: "${partition}"`,
      );
    }
    this.attachedSessions.set(partition, ses);
    if (!this.loadedBySession.has(ses)) {
      this.loadedBySession.set(ses, new Map());
    }

    let registryMutated = false;
    for (const record of this.records.values()) {
      if (!record.enabled) continue;
      try {
        const changed = await this.loadRecordIntoSession(record, ses);
        if (changed) {
          registryMutated = true;
        }
      } catch (err) {
        console.error(
          `[edzet] Failed to load Chrome extension "${record.name}" (${record.id}) into ${partition}:`,
          err instanceof Error ? err.message : String(err),
        );
      }
    }

    if (registryMutated) {
      this.saveRegistryToDisk();
      this.notifyAllowedRuntimeIds();
      this.emitChanged();
    }
  }

  listExtensions(): BrowserExtensionRecord[] {
    return Array.from(this.records.values())
      .map((rec) => ({ ...rec }))
      .sort((a, b) => a.installedAt.localeCompare(b.installedAt) || a.name.localeCompare(b.name));
  }

  listExtensionSummaries(): BrowserExtensionSummary[] {
    return this.listExtensions().map((rec) => ({
      id: rec.id,
      name: rec.name,
      version: rec.version,
      description: rec.description,
      enabled: rec.enabled,
      allowAiChat: rec.allowAiChat,
      hasPopup: Boolean(rec.defaultPopup),
      hasSidePanel: Boolean(rec.sidePanelPath),
      hasOptions: Boolean(rec.optionsPage),
    }));
  }

  getExtension(id: string): BrowserExtensionRecord | undefined {
    const rec = this.findRecord(id);
    return rec ? { ...rec } : undefined;
  }

  onDeactivated(listener: (extensionId: string) => void): () => void {
    this.extraDeactivatedListeners.add(listener);
    return () => {
      this.extraDeactivatedListeners.delete(listener);
    };
  }

  onAllowAiChatChanged(
    listener: (extensionId: string, allowAiChat: boolean) => void,
  ): () => void {
    this.allowAiChatListeners.add(listener);
    return () => {
      this.allowAiChatListeners.delete(listener);
    };
  }

  invalidateExtensionCache(idOrRuntimeId?: string): void {
    if (!idOrRuntimeId) {
      this.manifestMetaCache.clear();
      return;
    }
    const trimmed = String(idOrRuntimeId).trim();
    if (!trimmed) return;
    this.manifestMetaCache.delete(trimmed);
    const lower = trimmed.toLowerCase();
    this.manifestMetaCache.delete(lower);
    const mappedId = this.runtimeIdIndex.get(lower);
    if (mappedId) {
      this.manifestMetaCache.delete(mappedId);
    }
  }

  getExtensionCommands(
    idOrRuntimeId: string,
  ): readonly ExtensionCommandDescriptor[] {
    const record = this.findRecord(idOrRuntimeId);
    if (!record) return EMPTY_EXTENSION_COMMANDS;
    return this.getOrLoadManifestMeta(record).commands;
  }

  getExtensionPermissions(
    idOrRuntimeId: string,
  ): ExtensionPermissionsSnapshot {
    const record = this.findRecord(idOrRuntimeId);
    if (!record) return EMPTY_EXTENSION_PERMISSIONS;
    return this.getOrLoadManifestMeta(record).permissions;
  }

  resolvePopupTarget(
    id: string,
    pathOverride?: string,
  ): { record: BrowserExtensionRecord; url: string } {
    const record = this.requireRecord(id);
    if (!record.enabled) {
      throw new Error(`Extension "${record.name}" is disabled. Enable it in Browser Extensions first.`);
    }
    const cleanOverride =
      typeof pathOverride === 'string'
        ? resolveSafeRelativeExtensionFile(record.path, pathOverride)
        : undefined;
    const relPath = cleanOverride ?? record.defaultPopup ?? record.sidePanelPath;
    if (!relPath) {
      throw new Error(`Extension "${record.name}" does not define a popup or side panel.`);
    }
    const effectiveRuntimeId = this.resolveRuntimeId(record);
    return {
      record: { ...record },
      url: `chrome-extension://${effectiveRuntimeId}/${relPath}`,
    };
  }

  async installFromWebStore(idOrUrl: string): Promise<BrowserExtensionRecord> {
    const extId = extractWebStoreExtensionId(idOrUrl);
    if (!extId) {
      throw new Error(
        'Invalid Chrome Web Store URL or extension ID. Expected a 32-character extension ID or a chromewebstore.google.com/detail/... URL.',
      );
    }

    const crxBuf = await this.downloadCrx(extId, this.chromiumVersion);
    const storeUrl = `https://chromewebstore.google.com/detail/${extId}`;
    return this.installFromCrxBuffer(crxBuf, {
      expectedId: extId,
      source: 'webstore',
      storeUrl,
    });
  }

  async installFromCrxFile(filePath: string): Promise<BrowserExtensionRecord> {
    const resolvedPath = path.resolve(String(filePath ?? '').trim());
    if (!resolvedPath || !fs.existsSync(resolvedPath)) {
      throw new Error(`CRX file not found: ${filePath}`);
    }
    const stat = fs.statSync(resolvedPath);
    if (!stat.isFile()) {
      throw new Error(`Not a valid CRX file: ${filePath}`);
    }
    if (stat.size > MAX_CRX_DOWNLOAD_BYTES) {
      throw new Error(`CRX file exceeds maximum size (${MAX_CRX_DOWNLOAD_BYTES} bytes)`);
    }
    const crxBuf = fs.readFileSync(resolvedPath);
    return this.installFromCrxBuffer(crxBuf, {
      source: 'crx',
    });
  }

  async installUnpacked(dirPath: string): Promise<BrowserExtensionRecord> {
    const trimmed = String(dirPath ?? '').trim();
    if (!trimmed) {
      throw new Error('Extension folder path is required');
    }
    const resolvedDir = path.resolve(trimmed);
    if (!fs.existsSync(resolvedDir) || !fs.statSync(resolvedDir).isDirectory()) {
      throw new Error(`Extension directory not found: ${resolvedDir}`);
    }

    const parsed = readExtensionManifestWithMeta(resolvedDir);
    const manifest = parsed.manifest;

    // Reuse existing record ID if the same unpacked folder was already loaded.
    let id = '';
    for (const existing of this.records.values()) {
      if (existing.source === 'unpacked' && path.resolve(existing.path) === resolvedDir) {
        id = existing.id;
        break;
      }
    }
    if (!id) {
      id = deriveExtensionIdFromBytes(Buffer.from(`unpacked:${resolvedDir}`, 'utf8'));
    }

    const existing = this.records.get(id);
    if (existing) {
      this.unloadRecordFromAllSessions(existing);
      this.removeRuntimeIdIndex(existing);
    }
    this.invalidateExtensionCache(id);

    const record: BrowserExtensionRecord = {
      id,
      runtimeId: existing?.runtimeId ?? '',
      name: manifest.name,
      version: manifest.version,
      description: manifest.description,
      ...(manifest.iconDataUrl ? { iconDataUrl: manifest.iconDataUrl } : {}),
      path: resolvedDir,
      source: 'unpacked',
      enabled: true,
      allowAiChat: existing ? existing.allowAiChat : false,
      ...(manifest.defaultPopup ? { defaultPopup: manifest.defaultPopup } : {}),
      ...(manifest.sidePanelPath
        ? { sidePanelPath: manifest.sidePanelPath }
        : { sidePanelHydrated: true }),
      ...(manifest.optionsPage ? { optionsPage: manifest.optionsPage } : {}),
      installedAt: existing?.installedAt ?? this.now(),
    };

    this.records.set(id, record);
    this.indexRecordRuntimeId(record);
    this.manifestMetaCache.set(id, {
      path: record.path,
      version: record.version,
      permissions: parsed.permissions,
      commands: parsed.commands,
    });
    await this.loadRecordIntoAllSessions(record);
    this.saveRegistryToDisk();
    this.notifyAllowedRuntimeIds();
    this.emitChanged();
    return { ...record };
  }

  async setEnabled(id: string, enabled: boolean): Promise<BrowserExtensionRecord> {
    const record = this.requireRecord(id);
    const nextEnabled = Boolean(enabled);
    if (record.enabled === nextEnabled) {
      return { ...record };
    }

    record.enabled = nextEnabled;
    this.invalidateExtensionCache(record.id);
    if (nextEnabled) {
      await this.loadRecordIntoAllSessions(record);
    } else {
      this.unloadRecordFromAllSessions(record);
      this.notifyExtensionDeactivated(record.id);
    }

    this.saveRegistryToDisk();
    this.notifyAllowedRuntimeIds();
    this.emitChanged();
    return { ...record };
  }

  setAllowAiChat(id: string, allow: boolean): BrowserExtensionRecord {
    const record = this.requireRecord(id);
    const nextAllow = Boolean(allow);
    if (record.allowAiChat === nextAllow) {
      return { ...record };
    }
    record.allowAiChat = nextAllow;
    this.saveRegistryToDisk();
    this.notifyAllowAiChatChanged(record.id, nextAllow);
    this.emitChanged();
    return { ...record };
  }

  async removeExtension(id: string): Promise<RemoveBrowserExtensionResult> {
    const record = this.requireRecord(id);
    this.unloadRecordFromAllSessions(record);
    this.records.delete(record.id);
    this.removeRuntimeIdIndex(record);
    this.invalidateExtensionCache(record.id);
    this.notifyExtensionDeactivated(record.id);

    // Delete managed extracted directory ONLY — NEVER delete a user's external unpacked folder!
    if (record.source !== 'unpacked' && this.isManagedExtensionPath(record.path)) {
      try {
        fs.rmSync(record.path, { recursive: true, force: true });
      } catch {
        // ignore cleanup failure
      }
    }

    this.saveRegistryToDisk();
    this.notifyAllowedRuntimeIds();
    this.emitChanged();
    return { ok: true, id: record.id };
  }

  async triggerExtension(
    id: string,
    opts?: TriggerExtensionOptions,
  ): Promise<TriggerBrowserExtensionResult> {
    const record = this.requireRecord(id);
    if (!record.enabled) {
      throw new Error(`Extension "${record.name}" is disabled. Enable it in Browser Extensions first.`);
    }

    if (opts?.fromAi === true && record.allowAiChat !== true) {
      throw new Error(
        `Extension "${record.name}" is not enabled for AI Chat. Enable "Allow AI Chat" in Browser Extensions first.`,
      );
    }

    const effectiveRuntimeId = this.resolveRuntimeId(record);

    const openPanelOrTab = async (relPath: string): Promise<TriggerBrowserExtensionResult> => {
      const url = `chrome-extension://${effectiveRuntimeId}/${relPath}`;
      if (opts?.openPopup && !opts.openInTab) {
        const popup = (await opts.openPopup({ ...record }, url)) || undefined;
        const popupTabId =
          typeof popup?.tabId === 'string' && popup.tabId.trim() ? popup.tabId.trim() : undefined;
        const popupTitle =
          typeof popup?.title === 'string' && popup.title.trim() ? popup.title.trim() : undefined;
        return {
          ok: true,
          id: record.id,
          name: record.name,
          action: 'opened_popup',
          url: popup?.url || url,
          ...(popupTitle ? { title: popupTitle } : {}),
          ...(popupTabId ? { tabId: popupTabId } : {}),
          popupOpen: Boolean(popup?.open),
          ...(popup ? { popup } : {}),
        };
      }
      const tabId = opts?.openTabUrl ? (await opts.openTabUrl(url)) || undefined : undefined;
      return {
        ok: true,
        id: record.id,
        name: record.name,
        action: 'opened_popup',
        url,
        ...(tabId ? { tabId } : {}),
      };
    };

    if (record.defaultPopup) {
      return openPanelOrTab(record.defaultPopup);
    }

    // Extensions without default_popup receive chrome.action.onClicked.
    if (opts?.onActionClicked) {
      try {
        await opts.onActionClicked({ ...record });
      } catch {
        // Ignore action.onClicked dispatch errors so side panel fallback still runs.
      }
    }

    const rawSidePanelOverride = opts?.resolveSidePanelPath
      ? opts.resolveSidePanelPath({ ...record })
      : undefined;
    const safeSidePanelOverride =
      typeof rawSidePanelOverride === 'string'
        ? resolveSafeRelativeExtensionFile(record.path, rawSidePanelOverride)
        : undefined;
    const effectiveSidePanelPath = safeSidePanelOverride ?? record.sidePanelPath;

    if (effectiveSidePanelPath) {
      return openPanelOrTab(effectiveSidePanelPath);
    }

    if (record.optionsPage) {
      const url = `chrome-extension://${effectiveRuntimeId}/${record.optionsPage}`;
      const tabId = opts?.openTabUrl ? (await opts.openTabUrl(url)) || undefined : undefined;
      return {
        ok: true,
        id: record.id,
        name: record.name,
        action: 'opened_options',
        url,
        ...(tabId ? { tabId } : {}),
      };
    }

    return {
      ok: true,
      id: record.id,
      name: record.name,
      action: 'triggered',
    };
  }

  async openOptions(
    id: string,
    openTabUrl?: (url: string) => Promise<string | void>,
  ): Promise<OpenBrowserExtensionOptionsResult> {
    const record = this.requireRecord(id);
    if (!record.enabled) {
      throw new Error(`Extension "${record.name}" is disabled. Enable it in Browser Extensions first.`);
    }
    if (!record.optionsPage) {
      throw new Error(`Extension "${record.name}" does not define an options page.`);
    }
    const effectiveRuntimeId = this.resolveRuntimeId(record);
    const url = `chrome-extension://${effectiveRuntimeId}/${record.optionsPage}`;
    const tabId = openTabUrl ? (await openTabUrl(url)) || undefined : undefined;
    return {
      ok: true,
      url,
      ...(tabId ? { tabId } : {}),
    };
  }

  // -------------------------------------------------------------------------
  // Internal helpers
  // -------------------------------------------------------------------------

  private async installFromCrxBuffer(
    crxBuf: Buffer,
    opts: { expectedId?: string; source: BrowserExtensionSource; storeUrl?: string },
  ): Promise<BrowserExtensionRecord> {
    const parsed = parseCrxBuffer(crxBuf);
    const extId =
      opts.expectedId ??
      parsed.crxId ??
      deriveExtensionIdFromBytes(crxBuf);

    if (!EXTENSION_ID_RE.test(extId)) {
      throw new Error(`Derived invalid Chrome extension ID: ${extId}`);
    }

    fs.mkdirSync(this.baseDir, { recursive: true });
    const stagingDir = path.join(
      this.baseDir,
      `.stage-${extId}-${Date.now()}-${crypto.randomBytes(4).toString('hex')}`,
    );
    const finalDir = path.join(this.baseDir, extId);

    try {
      extractZipSafely(parsed.zipBuffer, stagingDir, MAX_ZIP_UNCOMPRESSED_BYTES);
      // Preserve the extension's exact Chrome Web Store ID by injecting the CRX
      // public key into manifest.json when not already present.
      injectManifestPublicKeyIfMissing(stagingDir, parsed.publicKeyBase64, extId);
      const parsedManifest = readExtensionManifestWithMeta(stagingDir);
      const manifest = parsedManifest.manifest;

      const existing = this.records.get(extId);
      if (existing) {
        this.unloadRecordFromAllSessions(existing);
        this.removeRuntimeIdIndex(existing);
      }
      this.invalidateExtensionCache(extId);

      if (fs.existsSync(finalDir)) {
        fs.rmSync(finalDir, { recursive: true, force: true });
      }
      fs.renameSync(stagingDir, finalDir);

      const record: BrowserExtensionRecord = {
        id: extId,
        runtimeId: existing?.runtimeId ?? '',
        name: manifest.name,
        version: manifest.version,
        description: manifest.description,
        ...(manifest.iconDataUrl ? { iconDataUrl: manifest.iconDataUrl } : {}),
        path: finalDir,
        source: opts.source,
        ...(opts.storeUrl ? { storeUrl: opts.storeUrl } : {}),
        enabled: true,
        allowAiChat: false, // Explicit human opt-in always defaults to false on fresh install!
        ...(manifest.defaultPopup ? { defaultPopup: manifest.defaultPopup } : {}),
        ...(manifest.sidePanelPath
          ? { sidePanelPath: manifest.sidePanelPath }
          : { sidePanelHydrated: true }),
        ...(manifest.optionsPage ? { optionsPage: manifest.optionsPage } : {}),
        installedAt: existing?.installedAt ?? this.now(),
      };
      if (existing) {
        record.allowAiChat = existing.allowAiChat;
      }

      this.records.set(extId, record);
      this.indexRecordRuntimeId(record);
      this.manifestMetaCache.set(extId, {
        path: record.path,
        version: record.version,
        permissions: parsedManifest.permissions,
        commands: parsedManifest.commands,
      });
      await this.loadRecordIntoAllSessions(record);
      this.saveRegistryToDisk();
      this.notifyAllowedRuntimeIds();
      this.emitChanged();
      return { ...record };
    } catch (err) {
      try {
        if (fs.existsSync(stagingDir)) {
          fs.rmSync(stagingDir, { recursive: true, force: true });
        }
      } catch {
        // ignore staging cleanup failure
      }
      throw err;
    }
  }

  private notifyExtensionDeactivated(extensionId: string): void {
    try {
      this.onExtensionDeactivated?.(extensionId);
    } catch {
      // ignore listener errors
    }
    for (const listener of this.extraDeactivatedListeners) {
      try {
        listener(extensionId);
      } catch {
        // ignore listener errors
      }
    }
  }

  private notifyAllowAiChatChanged(extensionId: string, allowAiChat: boolean): void {
    for (const listener of this.allowAiChatListeners) {
      try {
        listener(extensionId, allowAiChat);
      } catch {
        // ignore listener errors
      }
    }
  }

  private resolveRuntimeId(record: BrowserExtensionRecord): string {
    const runtimeId = String(record.runtimeId || '').trim().toLowerCase();
    if (EXTENSION_ID_RE.test(runtimeId)) {
      return runtimeId;
    }
    const id = String(record.id || '').trim().toLowerCase();
    if (EXTENSION_ID_RE.test(id)) {
      return id;
    }
    throw new Error(`Extension "${record.name}" is not loaded in a browser session yet.`);
  }

  private findRecord(idOrRuntimeId: string): BrowserExtensionRecord | undefined {
    const trimmed = String(idOrRuntimeId ?? '').trim();
    if (!trimmed) return undefined;
    const direct = this.records.get(trimmed);
    if (direct) return direct;
    const lower = trimmed.toLowerCase();
    const byLower = this.records.get(lower);
    if (byLower) return byLower;
    const mappedId = this.runtimeIdIndex.get(lower);
    if (mappedId) {
      const mapped = this.records.get(mappedId);
      if (mapped && mapped.runtimeId.toLowerCase() === lower) {
        return mapped;
      }
    }
    return undefined;
  }

  private indexRecordRuntimeId(record: BrowserExtensionRecord): void {
    const runtimeId = String(record.runtimeId || '').trim().toLowerCase();
    if (runtimeId) {
      this.runtimeIdIndex.set(runtimeId, record.id);
    }
  }

  private removeRuntimeIdIndex(record: BrowserExtensionRecord): void {
    const runtimeId = String(record.runtimeId || '').trim().toLowerCase();
    if (runtimeId && this.runtimeIdIndex.get(runtimeId) === record.id) {
      this.runtimeIdIndex.delete(runtimeId);
    }
  }

  private getOrLoadManifestMeta(record: BrowserExtensionRecord): CachedExtensionManifestMeta {
    const cached = this.manifestMetaCache.get(record.id);
    if (cached && cached.path === record.path && cached.version === record.version) {
      return cached;
    }
    const loaded = readExtensionManifestMeta(record.path);
    const meta: CachedExtensionManifestMeta = {
      path: record.path,
      version: record.version,
      permissions: loaded.permissions,
      commands: loaded.commands,
    };
    this.manifestMetaCache.set(record.id, meta);
    return meta;
  }

  private requireRecord(id: string): BrowserExtensionRecord {
    const trimmed = String(id ?? '').trim();
    const record = this.records.get(trimmed) ?? this.records.get(trimmed.toLowerCase());
    if (!record) {
      throw new Error(`Chrome extension not found: ${id}`);
    }
    return record;
  }

  private isManagedExtensionPath(extPath: string): boolean {
    const resolved = path.resolve(extPath);
    const rootWithSep = this.baseDir.endsWith(path.sep) ? this.baseDir : this.baseDir + path.sep;
    return resolved.startsWith(rootWithSep) && resolved !== this.baseDir;
  }

  private async loadRecordIntoAllSessions(record: BrowserExtensionRecord): Promise<void> {
    for (const ses of this.attachedSessions.values()) {
      await this.loadRecordIntoSession(record, ses);
    }
  }

  private async loadRecordIntoSession(
    record: BrowserExtensionRecord,
    ses: ExtensionSessionLike,
  ): Promise<boolean> {
    let loadedMap = this.loadedBySession.get(ses);
    if (!loadedMap) {
      loadedMap = new Map();
      this.loadedBySession.set(ses, loadedMap);
    }
    if (loadedMap.has(record.id)) {
      return false;
    }

    const lockKey = `${record.id}@${this.partitionKeyForSession(ses)}`;
    const existingPromise = this.loadingPromises.get(lockKey);
    if (existingPromise) {
      await existingPromise;
      return false;
    }

    let runtimeChanged = false;
    const promise = (async () => {
      if (!fs.existsSync(record.path)) {
        throw new Error(`Extension path does not exist on disk: ${record.path}`);
      }
      let loaded: LoadedElectronExtensionLike;
      if (ses.extensions && typeof ses.extensions.loadExtension === 'function') {
        loaded = await ses.extensions.loadExtension(record.path, { allowFileAccess: false });
      } else if (typeof ses.loadExtension === 'function') {
        loaded = await ses.loadExtension(record.path, { allowFileAccess: false });
      } else {
        throw new Error('Electron session does not support loadExtension');
      }

      const runtimeId = String(loaded?.id ?? '').trim();
      loadedMap.set(record.id, runtimeId || record.runtimeId || record.id);
      if (runtimeId && record.runtimeId !== runtimeId) {
        this.removeRuntimeIdIndex(record);
        record.runtimeId = runtimeId;
        this.indexRecordRuntimeId(record);
        runtimeChanged = true;
      }
      // Warm cached permissions, compiled host matchers, and commands once on load
      // so subsequent cookies.onChanged / cookies.* calls incur zero fs syscalls.
      this.getOrLoadManifestMeta(record);
    })();

    this.loadingPromises.set(lockKey, promise);
    try {
      await promise;
    } finally {
      this.loadingPromises.delete(lockKey);
    }
    return runtimeChanged;
  }

  private unloadRecordFromAllSessions(record: BrowserExtensionRecord): void {
    for (const ses of this.attachedSessions.values()) {
      const loadedMap = this.loadedBySession.get(ses);
      const runtimeId = loadedMap?.get(record.id) || record.runtimeId;
      loadedMap?.delete(record.id);
      if (!runtimeId) continue;
      try {
        if (ses.extensions && typeof ses.extensions.removeExtension === 'function') {
          ses.extensions.removeExtension(runtimeId);
        } else if (typeof ses.removeExtension === 'function') {
          ses.removeExtension(runtimeId);
        }
      } catch {
        // Ignore if session already removed or unloaded this extension.
      }
    }
  }

  private partitionKeyForSession(ses: ExtensionSessionLike): string {
    for (const [partition, s] of this.attachedSessions.entries()) {
      if (s === ses) return partition;
    }
    return 'unknown';
  }

  private loadRegistryFromDisk(): void {
    try {
      if (!fs.existsSync(this.registryPath)) {
        return;
      }
      const raw = JSON.parse(fs.readFileSync(this.registryPath, 'utf8')) as
        | Partial<PersistedRegistryFile>
        | BrowserExtensionRecord[];
      const list = Array.isArray(raw)
        ? raw
        : Array.isArray(raw?.extensions)
          ? raw.extensions
          : [];

      let registryNeedsPersist = false;
      for (const item of list) {
        if (!item || typeof item !== 'object') continue;
        const id = String(item.id ?? '').trim();
        const extPath = String(item.path ?? '').trim();
        const name = String(item.name ?? '').trim();
        const version = String(item.version ?? '').trim();
        if (!id || !extPath || !name || !version) continue;
        const source: BrowserExtensionSource =
          item.source === 'webstore' || item.source === 'crx' || item.source === 'unpacked'
            ? item.source
            : 'unpacked';
        let sidePanelPath =
          typeof item.sidePanelPath === 'string' && item.sidePanelPath
            ? item.sidePanelPath
            : undefined;
        let sidePanelHydrated =
          item.sidePanelHydrated === true ||
          item.sidePanelPath === null ||
          Boolean(sidePanelPath);
        if (!sidePanelHydrated && fs.existsSync(path.join(extPath, 'manifest.json'))) {
          try {
            sidePanelPath = readExtensionSidePanelPath(extPath);
            sidePanelHydrated = true;
            registryNeedsPersist = true;
          } catch {
            // ignore unreadable manifest during startup hydration
          }
        }
        const record: BrowserExtensionRecord = {
          id,
          runtimeId: typeof item.runtimeId === 'string' ? item.runtimeId.trim() : '',
          name,
          version,
          description: typeof item.description === 'string' ? item.description : '',
          ...(typeof item.iconDataUrl === 'string' && item.iconDataUrl.startsWith('data:image/')
            ? { iconDataUrl: item.iconDataUrl }
            : {}),
          path: extPath,
          source,
          ...(typeof item.storeUrl === 'string' && item.storeUrl ? { storeUrl: item.storeUrl } : {}),
          enabled: item.enabled !== false,
          allowAiChat: item.allowAiChat === true,
          ...(typeof item.defaultPopup === 'string' && item.defaultPopup
            ? { defaultPopup: item.defaultPopup }
            : {}),
          ...(sidePanelPath
            ? { sidePanelPath }
            : sidePanelHydrated
              ? { sidePanelHydrated: true }
              : {}),
          ...(typeof item.optionsPage === 'string' && item.optionsPage
            ? { optionsPage: item.optionsPage }
            : {}),
          installedAt:
            typeof item.installedAt === 'string' && item.installedAt
              ? item.installedAt
              : this.now(),
        };
        this.records.set(id, record);
        this.indexRecordRuntimeId(record);
      }
      if (registryNeedsPersist) {
        this.saveRegistryToDisk();
      }
    } catch {
      // Corrupt or unreadable registry file: start clean without crashing startup.
    }
  }

  private saveRegistryToDisk(): void {
    try {
      fs.mkdirSync(this.baseDir, { recursive: true });
      const payload: PersistedRegistryFile = {
        version: 1,
        extensions: this.listExtensions(),
      };
      const tmpPath = `${this.registryPath}.${process.pid}.tmp`;
      fs.writeFileSync(tmpPath, JSON.stringify(payload, null, 2) + '\n', {
        encoding: 'utf8',
        mode: 0o600,
      });
      fs.renameSync(tmpPath, this.registryPath);
    } catch (err) {
      console.error(
        '[edzet] Failed to persist browser extension registry:',
        err instanceof Error ? err.message : String(err),
      );
    }
  }

  private notifyAllowedRuntimeIds(): void {
    try {
      this.onAllowedRuntimeIdsChanged?.(this.getAllowedRuntimeIds());
    } catch {
      // ignore listener error
    }
  }

  private emitChanged(): void {
    try {
      this.onChanged?.(this.listExtensions());
    } catch {
      // ignore listener error
    }
  }
}
