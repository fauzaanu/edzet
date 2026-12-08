# Self-update design (#68)

## Flow

`Check` reads `/repos/fauzaanu/edzet/releases/latest` (the release list when the
running version is a prerelease). `Start` then, in the background:

1. Resolves the expected SHA-256 from `asset.digest` and `SHA256SUMS.txt`.
2. Downloads into an owner-only temporary folder, hashing as it streams.
3. Unpacks into `.edzet-update-*` beside the installed app (same filesystem),
   through `os.Root`, refusing links, escapes and oversized archives.
4. Validates the staged app: bundle ID, version, executable architecture and
   `codesign --verify --strict` (macOS), or executable architecture.
5. Swaps. macOS exchanges the two bundles with `renamex_np(RENAME_SWAP)`,
   falling back to move-aside (`Edzet.app.edzet-backup`) and move-in. Linux
   hard-links a backup and renames over the program. Windows renames the running
   program to `.old`. A failed check after the swap restores the old one.

Restart is a detached helper that waits for this process to exit (its input
pipe closing; `Wait-Process` on Windows), then opens the app.

## Trust

Integrity comes from HTTPS to GitHub plus the release's own SHA-256. The macOS
signature is ad hoc, so it proves the bundle is intact, not who built it:
anyone able to publish a release on the repository can ship an update. Signing
releases with a key kept off GitHub, or Developer ID signing with a team ID
check, would close that.

## Limits

- The repository is private (checked 2026-12-08). Releases are read
  anonymously and no token is ever used, so checks report "no published release
  is visible" until the repository or its releases are public.
- CI builds no Windows or Intel macOS package; those platforms see the release
  without an installable asset.
- macOS "App Management" privacy protection may refuse an ad-hoc signed app
  replacing itself in `/Applications`. That ends in an error with the old app
  intact, and has not been exercised on a desktop (verification is headless).
- Linux updates replace only the `edzet` program, not the desktop file or icon,
  and need a folder the user can write.
