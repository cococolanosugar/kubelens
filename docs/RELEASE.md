# Release trust chain

How Kubelens ships installers and signed updates. Secrets never belong in git.

## Trigger

- Push a semver tag matching `mygo.json` `version` (e.g. `v0.0.1`), or run **Actions → Release → Run workflow** for a dry-run (artifacts only, no GitHub Release).
- Workflow: [`.github/workflows/release.yml`](../.github/workflows/release.yml).

## Secrets (repository)

| Secret | Purpose |
|---|---|
| `MYGO_UPDATER_PRIVATE_KEY` | Exact contents of `build/signing/mygo-update.key` (pairs with `updates.publicKey` in `mygo.json`). CI writes the file before `mygo build`. |
| `WINDOWS_CODESIGN_PFX_BASE64` | Optional. Base64 of a real Authenticode `.pfx`. With `WINDOWS_CODESIGN_PASSWORD`, CI skips the self-signed mint. |
| `WINDOWS_CODESIGN_PASSWORD` | Optional. PFX password for the above. |
| `APPLE_CERTIFICATE_BASE64` | Optional. Developer ID Application `.p12` (base64). |
| `APPLE_CERTIFICATE_PASSWORD` | Optional. Password for the `.p12`. |
| `APPLE_API_KEY` | Optional. App Store Connect API key `.p8` contents (for `notarytool`). |
| `APPLE_API_KEY_ID` | Optional. Key id. |
| `APPLE_API_ISSUER` | Optional. Issuer UUID. |
| `APPLE_TEAM_ID` | Optional. Team id used when signing/notarizing. |

Unset update / codesign secrets still produce builds: update archives are unsigned, Windows uses a **self-signed** cert (SmartScreen warns), macOS stays ad-hoc / soft-fail until Apple secrets are wired. Partial `WINDOWS_CODESIGN_*` or `APPLE_*` sets fail the job instead of silently degrading.

When all `APPLE_*` secrets are set, `tools/ci-macos-prepare-signing.sh prepare` runs **before** `mygo build`: it imports the Developer ID `.p12` into a temporary keychain, stores a `notarytool` profile, and injects `macos.signingIdentity` + `macos.notarize` into the workspace `mygo.json` so mygo signs the `.app` (including nested code), notarizes+staples it, then packs/signs/notarizes the `.dmg`. Cleanup deletes the keychain (`if: always()`).

## `mygo.json` updates feed

- `updates.publicKey` — embedded in clients; must match the private key used to sign feeds.
- `updates.url` — currently a **placeholder** (`https://updates.kubelens.invalid/kubelens`). Replace with a real HTTPS feed host before shipping auto-update to end users. Override at runtime with `KUBELENS_UPDATE_URL` for local verification (`tools/feedserver`, `tools/verify-update.ps1`).
- `updates.privateKey` — local path only; never commit the key file.

## Artifacts

| Platform | Primary | Also |
|---|---|---|
| Windows | signed NSIS `*-setup-*.exe` | zip / update archive / `update-*.json` |
| macOS | universal `.dmg` (notarize when Apple secrets present) | zip fallback |
| Linux | **`.deb`** (documented primary) | `.rpm`, `.tar.gz`, AppImage if mygo emits it |
| MCP | `kubelens-mcp` binaries (linux amd64/arm64, windows amd64, darwin amd64/arm64); version from tag / `mygo.json` via `-X main.serverVersion` | attached to the same draft Release |

## Checklist before a public tag

1. [ ] `mygo.json` version matches the tag (`v` prefix).
2. [ ] `MYGO_UPDATER_PRIVATE_KEY` set in GitHub; local `build/signing/mygo-update.key` backed up offline.
3. [ ] `updates.url` points at a live feed (not `.invalid`), or document that auto-update is off.
4. [ ] Prefer real `WINDOWS_CODESIGN_*` over self-signed for public Windows builds.
5. [ ] Prefer Apple secrets + notarization for public macOS builds.
6. [ ] Smoke the draft Release assets; publish only after checksums look right.
