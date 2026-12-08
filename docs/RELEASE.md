# Release checklist

Windows and Android ship on the same GitHub Release page, each with its
own version number and changelog section. Versions do not need to match:
Android uses `versionName` from `app/build.gradle.kts` (currently
0.2.115), Windows uses the release tag injected at build time.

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
