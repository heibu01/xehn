# Release checklist

Windows and Android ship on the same GitHub Release page, each with its
own version number and changelog section. Versions do not need to match:
Android uses `versionName` from `app/build.gradle.kts` (currently
0.2.115), Windows uses the release tag injected at build time.

## Automated release

[`.github/workflows/release.yml`](../.github/workflows/release.yml) runs when a
release is published (or on manual dispatch with an existing tag):

1. `windows` checks out the tag on `main`, runs `go vet` and `go test`,
   downloads the pinned mihomo Windows core (`MIHOMO_VERSION`, verifying its
   published SHA-256), runs `pack.ps1` (which injects that version as
   `BundledCoreVersion`), and uploads `XEHN-<windows-version>.zip`.
2. `android` checks out `xehn-android`, builds `engine.aar` with gomobile and
   the APK, and uploads `xehn-<android-version>.apk`.
3. `publish` fails unless both succeeded, writes one `SHA256SUMS.txt`, uploads
   all three files to the release, and rewrites the release body with a
   Windows commit section and the Android `CHANGELOG.md` section.

Only the `publish` job has `contents: write`; the build jobs are read-only.
The workflow does not sign either binary; code signing remains a
manual/legal step.

### Re-running a failed release

Use **Re-run failed jobs**, not **Re-run all jobs**. The Windows job builds a
fresh `xehn.exe`; a new build changes the SHA-256, and SmartScreen reputation is
tied to the exact hash (see the warning in `pack.ps1`). Re-running only the
failed `publish` job reuses the existing artifacts and is safe.

The `publish` job replaces the release body instead of appending to it, so a
re-run does not duplicate notes.

## Assets

- `XEHN-<windows-version>.zip` — portable Windows package
  (`xehn.exe`, `core/mihomo.exe`, licences, `THIRD_PARTY_NOTICES.md`,
  `README.txt`). No account, settings, cache or log files inside.
- `xehn-<android-version>.apk` — Android build.
- `SHA256SUMS.txt` — SHA-256 of both assets above.

## Before publishing

1. `go vet ./...` and `go test ./...` pass; CI is green.
2. Windows package assembled from a clean staging tree and verified to
   contain no credentials or runtime state.
3. GPL-3.0 text and `THIRD_PARTY_NOTICES.md` included; upstream source
   links for the bundled mihomo/Psiphon versions noted in the release
   description.
4. Release notes have separate Windows and Android sections, each with
   its version and changes.
5. Legal review before public redistribution (see README "Rights and
   licence").
