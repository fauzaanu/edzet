# Edzet Browser Runtime Packaging

Edzet ships its native Chromium Embedded Framework (CEF) Chrome-runtime engine as an **on-demand download** so the main Edzet desktop installer stays small and has zero link-time CEF dependency.

The runtime is installed into `<appData>/browser-runtime/<cef-version>/` (outside any user vault) and verified against the pinned SHA-256 checksum in `internal/browser/runtime_manifest.go` before extraction.

## Supported Platforms & Archive Names

| Go Platform | Package Platform | Release Asset Name | Required Layout |
| --- | --- | --- | --- |
| `darwin/arm64` | `macos-arm64` | `Edzet-browser-runtime-macos-arm64.tar.gz` | `Chromium Embedded Framework.framework/Chromium Embedded Framework`, `Edzet Helper.app/Contents/MacOS/Edzet Helper` (plus GPU/Renderer/Plugin helpers) |
| `windows/amd64` | `windows-amd64` | `Edzet-browser-runtime-windows-amd64.zip` | `libcef.dll`, `edzet-browser-helper.exe`, `chrome_elf.dll`, `icudtl.dat`, `*.pak`, `locales/` |
| `linux/amd64` | `linux-amd64` | `Edzet-browser-runtime-linux-amd64.tar.gz` | `libcef.so`, `edzet-browser-helper`, `icudtl.dat`, `*.pak`, `locales/` |
| `linux/arm64` | `linux-arm64` | `Edzet-browser-runtime-linux-arm64.tar.gz` | `libcef.so`, `edzet-browser-helper`, `icudtl.dat`, `*.pak`, `locales/` |

## Reproducible Packaging

Stage the platform CEF Chrome-runtime binaries and Edzet helper executable into a source directory, then run:

```sh
./build/browser-runtime/package-runtime.sh \
  --platform macos-arm64 \
  --source-dir /path/to/staged-macos-arm64 \
  --out-dir release/browser-runtime
```

The script:
1. Strips Finder/AppleDouble files (`.DS_Store`, `._*`, `__MACOSX`).
2. Verifies the required CEF library and Edzet helper binary are present.
3. On macOS (`macos-arm64`), signs `Chromium Embedded Framework.framework` and `Edzet Helper*.app` and verifies with `codesign --verify --strict`.
4. Normalizes timestamps (`SOURCE_DATE_EPOCH`, default `1735689600`) and sorts archive entries (`LC_ALL=C`) with `gzip -n -9` / `zip -X -9` for reproducible builds.
5. Writes/updates `release/browser-runtime/SHA256SUMS.txt` and prints the exact byte size and SHA-256 digest.

## macOS Signing & Notarization

For local development builds, ad-hoc signing (`--sign-identity "-"`, the default) is sufficient:

```sh
./build/browser-runtime/package-runtime.sh \
  --platform macos-arm64 \
  --source-dir /path/to/staged-macos-arm64
```

For public release builds signed with a Developer ID certificate:

```sh
./build/browser-runtime/package-runtime.sh \
  --platform macos-arm64 \
  --source-dir /path/to/staged-macos-arm64 \
  --sign-identity "Developer ID Application: <Team Name> (<Team ID>)"
```

When `--sign-identity` is not `-`, the script enables Hardened Runtime (`--options runtime`) and secure timestamps (`--timestamp`). Before publishing to GitHub Releases, notarize the staged framework/helper bundles with `xcrun notarytool` if distributing outside ad-hoc development builds.

## Updating the Pinned Manifest

After packaging all target platforms:

1. Copy each printed `Size` and `SHA-256` into `pinnedManifests` in `internal/browser/runtime_manifest.go`.
2. Update `DefaultCEFVersion`, `DefaultChromiumVersion`, and `DefaultRuntimeReleaseTag` if bumping the CEF release.
3. Upload the archives and `SHA256SUMS.txt` to the matching release tag on `fauzaanu/edzet`.

## Testing Against a Local Mirror

Set `EDZET_BROWSER_RUNTIME_BASE_URL` to serve archives from a local HTTP directory or mirror during testing:

```sh
python3 -m http.server 8787 --directory release/browser-runtime
EDZET_BROWSER_RUNTIME_BASE_URL=http://127.0.0.1:8787 edzet
```
