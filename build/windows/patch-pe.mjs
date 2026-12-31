#!/usr/bin/env node
/**
 * Stamps Edzet.ico (RT_GROUP_ICON / RT_ICON) and Windows PE VersionInfo
 * (RT_VERSION: FixedInfo + StringFileInfo + VarFileInfo) into a Windows
 * PE32+ executable (both x64 and arm64) using pure-JS `resedit` from
 * `electron/node_modules`. Zero network calls, zero native toolchains.
 *
 * Usage (patch):
 *   node build/windows/patch-pe.mjs \
 *     --exe release/.../Edzet.exe \
 *     --icon build/windows/Edzet.ico \
 *     --version 0.4.55 \
 *     [--version4 0.4.55.0] \
 *     [--out release/.../Edzet.exe]
 *
 * Usage (verify):
 *   node build/windows/patch-pe.mjs --verify \
 *     --exe release/.../Edzet.exe \
 *     --expect-version 0.4.55 \
 *     [--expect-version4 0.4.55.0] \
 *     [--expect-icon build/windows/Edzet.ico] \
 *     [--expect-product Edzet] \
 *     [--expect-original-filename Edzet.exe]
 */

import fs from 'node:fs';
import { createRequire } from 'node:module';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);

const EN_US_LANG = 1033; // 0x0409
const UNICODE_CODEPAGE = 1200; // 0x04B0
const RT_ICON = 3;
const RT_GROUP_ICON = 14;
const RT_VERSION = 16;
const VOS_NT_WINDOWS32 = 0x00040004;
const VFT_APP = 0x00000001;

let cachedResEdit = null;

export async function loadResEdit() {
  if (cachedResEdit) {
    return cachedResEdit;
  }
  const electronPkgPath = path.resolve(__dirname, '../../electron/package.json');
  const electronRequire = createRequire(electronPkgPath);
  let resolvedEntry;
  try {
    resolvedEntry = electronRequire.resolve('resedit');
  } catch (err) {
    throw new Error(
      `Unable to resolve 'resedit' from ${electronPkgPath}. Run 'npm ci --ignore-scripts --prefix electron' first. (${err instanceof Error ? err.message : String(err)})`,
    );
  }
  cachedResEdit = await import(pathToFileURL(resolvedEntry).href);
  return cachedResEdit;
}

/**
 * Parses a numeric version string (e.g. "0.4.55", "0.4.55-beta.1", "1.2.3.4")
 * into a Windows VS_FIXEDFILEINFO 4-tuple [major, minor, patch, revision],
 * with each component validated as an integer in 0..65535.
 */
export function parseVersionTuple(rawVersion) {
  const trimmed = String(rawVersion ?? '').trim();
  const numericHead = trimmed.split('-')[0].split('+')[0];
  if (!/^[0-9]+(?:\.[0-9]+){0,3}$/.test(numericHead)) {
    throw new Error(`Invalid Windows PE version string: "${rawVersion}"`);
  }
  const parts = numericHead.split('.').map((p) => Number.parseInt(p, 10));
  while (parts.length < 4) {
    parts.push(0);
  }
  for (const part of parts) {
    if (!Number.isInteger(part) || part < 0 || part > 65535) {
      throw new Error(`Windows PE version component out of range (0..65535): "${rawVersion}"`);
    }
  }
  return parts;
}

function formatFixedVersion(ms, ls) {
  const major = (ms >>> 16) & 0xffff;
  const minor = ms & 0xffff;
  const patch = (ls >>> 16) & 0xffff;
  const rev = ls & 0xffff;
  return [major, minor, patch, rev];
}

export async function inspectPeExecutable(exePath) {
  const ResEdit = await loadResEdit();
  const raw = fs.readFileSync(exePath);
  const exe = ResEdit.NtExecutable.from(raw, { ignoreCert: true });
  const res = ResEdit.NtExecutableResource.from(exe);

  const iconEntriesByLang = new Map();
  for (const entry of res.entries) {
    if (entry.type === RT_ICON && typeof entry.id === 'number') {
      const key = String(entry.lang);
      let set = iconEntriesByLang.get(key);
      if (!set) {
        set = new Set();
        iconEntriesByLang.set(key, set);
      }
      set.add(entry.id);
    }
  }

  const iconGroups = ResEdit.Resource.IconGroupEntry.fromEntries(res.entries).map((group) => {
    const langSet = iconEntriesByLang.get(String(group.lang)) ?? new Set();
    let resolvedIconCount = 0;
    for (const icon of group.icons) {
      if (langSet.has(icon.iconID)) {
        resolvedIconCount += 1;
      }
    }
    return {
      id: group.id,
      lang: group.lang,
      iconCount: group.icons.length,
      resolvedIconCount,
    };
  });

  const versionInfos = ResEdit.Resource.VersionInfo.fromEntries(res.entries).map((vi) => {
    const langs = vi.getAllLanguagesForStringValues();
    const tables = langs.map((lang) => ({
      lang: lang.lang,
      codepage: lang.codepage,
      values: vi.getStringValues(lang),
    }));
    return {
      lang: vi.lang,
      fixedFileVersion: formatFixedVersion(
        vi.fixedInfo.fileVersionMS,
        vi.fixedInfo.fileVersionLS,
      ),
      fixedProductVersion: formatFixedVersion(
        vi.fixedInfo.productVersionMS,
        vi.fixedInfo.productVersionLS,
      ),
      translations: vi.getAvailableLanguages(),
      tables,
    };
  });

  return {
    is32Bit: exe.is32bit(),
    machine: exe.newHeader.fileHeader.machine,
    iconGroups,
    versionInfos,
  };
}

export async function patchPeExecutable(options) {
  const {
    exePath,
    outPath = exePath,
    iconPath,
    version,
    version4,
    productName = 'Edzet',
    fileDescription = 'Edzet',
    companyName = 'Edzet',
    originalFilename = 'Edzet.exe',
    internalName = 'Edzet',
    legalCopyright = 'Edzet',
  } = options ?? {};

  if (!exePath) throw new Error('patchPeExecutable requires exePath');
  if (!iconPath) throw new Error('patchPeExecutable requires iconPath');
  if (!version || !String(version).trim()) {
    throw new Error('patchPeExecutable requires version');
  }

  const displayVersion = String(version).trim();
  const [major, minor, patch, revision] = parseVersionTuple(version4 || displayVersion);

  const ResEdit = await loadResEdit();
  const exeBuf = fs.readFileSync(exePath);
  const iconBuf = fs.readFileSync(iconPath);
  const origMode = fs.statSync(exePath).mode;

  const iconFile = ResEdit.Data.IconFile.from(iconBuf);
  if (!iconFile.icons || iconFile.icons.length === 0) {
    throw new Error(`Icon file contains no icons: ${iconPath}`);
  }
  const iconItems = iconFile.icons.map((item) => item.data);

  const exe = ResEdit.NtExecutable.from(exeBuf, { ignoreCert: true });
  const res = ResEdit.NtExecutableResource.from(exe);

  // 1. Replace ALL icon groups (preserving Electron's default icon group ID 1,
  //    or adding ID 1 / en-US if the input binary had no icon group).
  const existingGroups = ResEdit.Resource.IconGroupEntry.fromEntries(res.entries);
  const seenGroupKeys = new Set();
  const targetGroups = [];
  for (const g of existingGroups) {
    const key = `${g.id}:${g.lang}`;
    if (!seenGroupKeys.has(key)) {
      seenGroupKeys.add(key);
      targetGroups.push({ id: g.id, lang: g.lang });
    }
  }
  if (targetGroups.length === 0) {
    targetGroups.push({ id: 1, lang: EN_US_LANG });
  }

  // Strip all previous RT_ICON and RT_GROUP_ICON entries so no default Electron
  // atom frames can remain in the resource table.
  for (let i = res.entries.length - 1; i >= 0; --i) {
    const t = res.entries[i]?.type;
    if (t === RT_ICON || t === RT_GROUP_ICON) {
      res.entries.splice(i, 1);
    }
  }

  for (const group of targetGroups) {
    ResEdit.Resource.IconGroupEntry.replaceIconsForResource(
      res.entries,
      group.id,
      group.lang,
      iconItems,
    );
  }

  // 2. Replace RT_VERSION (FixedInfo + StringFileInfo + VarFileInfo).
  const existingVis = ResEdit.Resource.VersionInfo.fromEntries(res.entries);
  const vi = existingVis.length > 0 ? existingVis[0] : ResEdit.Resource.VersionInfo.createEmpty();

  // Strip all prior RT_VERSION entries to avoid stale multi-language Electron metadata.
  for (let i = res.entries.length - 1; i >= 0; --i) {
    if (res.entries[i]?.type === RT_VERSION) {
      res.entries.splice(i, 1);
    }
  }

  vi.lang = EN_US_LANG;
  if (!vi.fixedInfo.fileOS) {
    vi.fixedInfo.fileOS = VOS_NT_WINDOWS32;
  }
  if (!vi.fixedInfo.fileType) {
    vi.fixedInfo.fileType = VFT_APP;
  }

  for (const lang of vi.getAllLanguagesForStringValues()) {
    vi.removeAllStringValues(lang, true);
  }

  vi.setFileVersion(major, minor, patch, revision, EN_US_LANG);
  vi.setProductVersion(major, minor, patch, revision, EN_US_LANG);

  const enUsUnicode = { lang: EN_US_LANG, codepage: UNICODE_CODEPAGE };
  vi.setStringValues(
    enUsUnicode,
    {
      CompanyName: companyName,
      FileDescription: fileDescription,
      FileVersion: displayVersion,
      InternalName: internalName,
      LegalCopyright: legalCopyright,
      OriginalFilename: originalFilename,
      ProductName: productName,
      ProductVersion: displayVersion,
    },
    true,
  );
  vi.replaceAvailableLanguages([enUsUnicode]);
  vi.outputToResourceEntries(res.entries);

  // 3. Emit updated PE resource section and write atomically via temp file.
  res.outputResource(exe);
  const patchedBytes = Buffer.from(exe.generate());

  const resolvedOut = path.resolve(outPath);
  const tmpPath = `${resolvedOut}.${process.pid}.${Date.now()}.tmp`;
  fs.mkdirSync(path.dirname(resolvedOut), { recursive: true });
  try {
    fs.writeFileSync(tmpPath, patchedBytes, { mode: origMode });
    fs.renameSync(tmpPath, resolvedOut);
  } catch (err) {
    try {
      fs.unlinkSync(tmpPath);
    } catch {
      // ignore cleanup error
    }
    throw err;
  }

  return inspectPeExecutable(resolvedOut);
}

export async function verifyPeExecutable(options) {
  const {
    exePath,
    expectVersion,
    expectVersion4,
    expectIconPath,
    expectMinIcons = 1,
    expectProduct = 'Edzet',
    expectDescription = 'Edzet',
    expectCompany = 'Edzet',
    expectOriginalFilename = 'Edzet.exe',
    expectInternalName = 'Edzet',
  } = options ?? {};

  if (!exePath) throw new Error('verifyPeExecutable requires exePath');

  const info = await inspectPeExecutable(exePath);
  if (info.is32Bit) {
    throw new Error(`Expected PE32+ (64-bit) executable, got 32-bit PE: ${exePath}`);
  }

  let minIcons = Number(expectMinIcons) || 1;
  if (expectIconPath) {
    const ResEdit = await loadResEdit();
    const iconFile = ResEdit.Data.IconFile.from(fs.readFileSync(expectIconPath));
    minIcons = Math.max(minIcons, iconFile.icons.length);
  }

  if (info.iconGroups.length === 0) {
    throw new Error(`Patched executable has no RT_GROUP_ICON resource: ${exePath}`);
  }
  for (const group of info.iconGroups) {
    if (group.iconCount < minIcons) {
      throw new Error(
        `Icon group ${group.id} (lang ${group.lang}) has ${group.iconCount} icons, expected at least ${minIcons}`,
      );
    }
    if (group.resolvedIconCount !== group.iconCount) {
      throw new Error(
        `Icon group ${group.id} (lang ${group.lang}) references ${group.iconCount} icons but only ${group.resolvedIconCount} RT_ICON entries exist`,
      );
    }
  }

  if (info.versionInfos.length === 0) {
    throw new Error(`Patched executable has no RT_VERSION resource: ${exePath}`);
  }
  const vi = info.versionInfos[0];
  const enUsTable = vi.tables.find(
    (t) => t.lang === EN_US_LANG && t.codepage === UNICODE_CODEPAGE,
  );
  if (!enUsTable) {
    throw new Error(`Patched executable missing en-US Unicode StringFileInfo table: ${exePath}`);
  }
  const hasTranslation = vi.translations.some(
    (t) => t.lang === EN_US_LANG && t.codepage === UNICODE_CODEPAGE,
  );
  if (!hasTranslation) {
    throw new Error(`Patched executable missing en-US Unicode VarFileInfo translation: ${exePath}`);
  }

  const expectedStrings = {
    ProductName: expectProduct,
    FileDescription: expectDescription,
    CompanyName: expectCompany,
    OriginalFilename: expectOriginalFilename,
    InternalName: expectInternalName,
  };
  if (expectVersion) {
    expectedStrings.FileVersion = expectVersion;
    expectedStrings.ProductVersion = expectVersion;
  }

  for (const [key, want] of Object.entries(expectedStrings)) {
    const got = enUsTable.values[key];
    if (got !== want) {
      throw new Error(
        `PE VersionInfo mismatch for ${key}: got ${JSON.stringify(got)}, expected ${JSON.stringify(want)}`,
      );
    }
  }

  if (expectVersion4 || expectVersion) {
    const wantTuple = parseVersionTuple(expectVersion4 || expectVersion);
    if (JSON.stringify(vi.fixedFileVersion) !== JSON.stringify(wantTuple)) {
      throw new Error(
        `PE FixedFileVersion mismatch: got ${vi.fixedFileVersion.join('.')}, expected ${wantTuple.join('.')}`,
      );
    }
    if (JSON.stringify(vi.fixedProductVersion) !== JSON.stringify(wantTuple)) {
      throw new Error(
        `PE FixedProductVersion mismatch: got ${vi.fixedProductVersion.join('.')}, expected ${wantTuple.join('.')}`,
      );
    }
  }

  return info;
}

function parseCliArgs(argv) {
  const args = { verify: false };
  for (let i = 0; i < argv.length; i += 1) {
    const flag = argv[i];
    if (flag === '--verify') {
      args.verify = true;
      continue;
    }
    const next = argv[i + 1];
    if (!next || next.startsWith('--')) {
      throw new Error(`Missing value for argument ${flag}`);
    }
    i += 1;
    switch (flag) {
      case '--exe':
        args.exePath = next;
        break;
      case '--out':
        args.outPath = next;
        break;
      case '--icon':
        args.iconPath = next;
        break;
      case '--version':
        args.version = next;
        break;
      case '--version4':
        args.version4 = next;
        break;
      case '--product-name':
        args.productName = next;
        break;
      case '--file-description':
        args.fileDescription = next;
        break;
      case '--company-name':
        args.companyName = next;
        break;
      case '--original-filename':
        args.originalFilename = next;
        break;
      case '--internal-name':
        args.internalName = next;
        break;
      case '--legal-copyright':
        args.legalCopyright = next;
        break;
      case '--expect-version':
        args.expectVersion = next;
        break;
      case '--expect-version4':
        args.expectVersion4 = next;
        break;
      case '--expect-icon':
        args.expectIconPath = next;
        break;
      case '--expect-min-icons':
        args.expectMinIcons = Number.parseInt(next, 10);
        break;
      case '--expect-product':
        args.expectProduct = next;
        break;
      case '--expect-original-filename':
        args.expectOriginalFilename = next;
        break;
      default:
        throw new Error(`Unknown argument: ${flag}`);
    }
  }
  return args;
}

const isDirectExecution =
  process.argv[1] && path.resolve(process.argv[1]) === path.resolve(__filename);

if (isDirectExecution) {
  try {
    const cli = parseCliArgs(process.argv.slice(2));
    if (cli.verify) {
      const info = await verifyPeExecutable(cli);
      const primaryGroup = info.iconGroups[0];
      const primaryVi = info.versionInfos[0];
      const strings = primaryVi.tables[0]?.values ?? {};
      console.log(
        `Verified PE resources in ${cli.exePath}: machine=0x${info.machine.toString(16)}, ` +
          `icons=${primaryGroup.iconCount} (group ${primaryGroup.id}), ` +
          `ProductName="${strings.ProductName}", FileVersion="${strings.FileVersion}"`,
      );
    } else {
      const info = await patchPeExecutable(cli);
      const primaryGroup = info.iconGroups[0];
      console.log(
        `Stamped PE resources into ${cli.outPath || cli.exePath}: machine=0x${info.machine.toString(16)}, ` +
          `iconGroups=${info.iconGroups.length} (${primaryGroup.iconCount} icons), ` +
          `version=${cli.version}`,
      );
    }
  } catch (err) {
    console.error(`[patch-pe] ${err instanceof Error ? err.message : String(err)}`);
    process.exit(1);
  }
}
