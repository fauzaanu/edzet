# Edzet Browser Runtime Packaging

For platforms using CEF, Edzet packages its native Chromium Embedded Framework (CEF) Chrome-runtime engine as an **on-demand download** so the main Edzet desktop installer stays small (~31 MB) and has zero link-time CEF dependency.

The runtime is installed into `<appData>/browser-runtime/<cef-version>/` (outside any user vault) and verified against the pinned SHA-256 checksum in `internal/browser/runtime_manifest.go` before extraction.

Windows amd64 and arm64 use the system Microsoft Edge WebView2 Runtime already required by the desktop shell. Edzet checks the installed version through the WebView2 loader. No CEF download, mirror, or helper is needed on Windows.

## Supported Platforms & Archive Names

| Go Platform | Package Platform | Release Asset Name | Required Layout |
| --- | --- | --- | --- |
| `darwin/arm64` | `macos-arm64` | `Edzet-browser-runtime-macos-arm64.tar.gz` | `Chromium Embedded Framework.framework/Chromium Embedded Framework`, `Edzet Helper.app`, `Edzet Helper (GPU).app`, `Edzet Helper (Renderer).app`, `Edzet Helper (Plugin).app`, `Edzet Helper (Alerts).app` |
| `linux/amd64` | `linux-amd64` | `Edzet-browser-runtime-linux-amd64.tar.gz` | `libcef.so`, `edzet-browser-helper`, `icudtl.dat`, `*.pak`, `locales/` |
| `linux/arm64` | `linux-arm64` | `Edzet-browser-runtime-linux-arm64.tar.gz` | `libcef.so`, `edzet-browser-helper`, `icudtl.dat`, `*.pak`, `locales/` |

## Building & Packaging macOS arm64 (CEF 156)

Download the official Spotify CEF 156 minimal macOS arm64 distribution outside the repository, then point `package-runtime.sh` directly at `Release/Chromium Embedded Framework.framework`:

```sh
./build/browser-runtime/package-runtime.sh \
  --platform macos-arm64 \
  --source-dir "/tmp/edzet-cef-156/cef_binary_156.0.35+gee5e2fa+chromium-156.0.8078.149_macosarm64_minimal/Release/Chromium Embedded Framework.framework" \
  --out-dir release/browser-runtime
```

The script:
1. Compiles `build/browser-runtime/helper_darwin.c` (`clang -arch arm64 -mmacosx-version-min=15.0 -O2`) against the vendored C API headers in `internal/browser/cef/cefheaders/` (zero link-time CEF dependency; dynamically loads `Chromium Embedded Framework.framework` via `dlopen`).
2. Builds all 5 macOS helper `.app` bundles (`Edzet Helper.app`, `Edzet Helper (GPU).app`, `Edzet Helper (Renderer).app`, `Edzet Helper (Plugin).app`, `Edzet Helper (Alerts).app`) with linted `Info.plist` files (`LSUIElement=true`, `LSBackgroundOnly=true`).
3. Strips Finder/AppleDouble files (`.DS_Store`, `._*`, `__MACOSX`).
4. Signs `Chromium Embedded Framework.framework` (including nested `Libraries/*.dylib`) and all 5 Helper `.app` bundles with `EDZET_CODESIGN_IDENTITY` / `--sign-identity` (default `-` ad-hoc) and verifies each bundle with `codesign --verify --strict`.
5. Normalizes timestamps (`SOURCE_DATE_EPOCH`, default `1735689600`) and sorts archive entries (`LC_ALL=C`) with `gzip -n -9` / `zip -X -9` for reproducible builds.
6. Writes/updates `release/browser-runtime/SHA256SUMS.txt` and prints the exact byte size and SHA-256 digest.

## macOS Signing & Notarization

For local development builds, ad-hoc signing (`--sign-identity "-"`, the default) is sufficient:

```sh
./build/browser-runtime/package-runtime.sh \
  --platform macos-arm64 \
  --source-dir "/path/to/Chromium Embedded Framework.framework"
```

For public release builds signed with a Developer ID certificate:

```sh
EDZET_CODESIGN_IDENTITY="Developer ID Application: <Team Name> (<Team ID>)" \
./build/browser-runtime/package-runtime.sh \
  --platform macos-arm64 \
  --source-dir "/path/to/Chromium Embedded Framework.framework"
```

When the signing identity is not `-`, the script enables Hardened Runtime (`--options runtime`) and secure timestamps (`--timestamp`). Before publishing to GitHub Releases, notarize the staged framework/helper bundles with `xcrun notarytool` if distributing outside ad-hoc development builds.

## Updating the Pinned Manifest

After packaging target platforms:

1. Copy each printed `Size` and `SHA-256` into `pinnedManifests` in `internal/browser/runtime_manifest.go`.
2. Update `DefaultCEFVersion`, `DefaultChromiumVersion`, and `DefaultRuntimeReleaseTag` if bumping the CEF release.
3. Upload the archives and `SHA256SUMS.txt` to the matching release tag on `fauzaanu/edzet`.

## Testing Against a Local Mirror

Set `EDZET_BROWSER_RUNTIME_BASE_URL` to serve archives from a local HTTP directory or mirror during testing:

```sh
python3 -m http.server 8787 --directory release/browser-runtime
EDZET_BROWSER_RUNTIME_BASE_URL=http://127.0.0.1:8787 edzet
```
