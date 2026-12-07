# Improvement plan

This fork tracks work to make xehn more stable, transparent and easier to
maintain. It is intentionally separate from upstream; changes here are for
this fork unless explicitly proposed upstream later.

## P0: stability and trust

- [x] Verified the Windows GDI repaint leak fix is present on current
      `main` (`defer buffered.Dispose()` in the local walk patch; see
      `docs/DEPENDENCIES.md`). A long-running repaint regression check on
      real Windows is still worthwhile.
- [x] Prefer the standard mihomo core asset over the `-compatible` build when
      downloading a core, and list available assets when none match.
- [x] Verify the GitHub-published SHA-256 digest of downloaded core
      archives when present, and reject archives without the core exe.
- [x] Quarantine an unusable or non-executable core aside (`.bad-<time>`)
      instead of letting it block re-download.
- [ ] Further improve recovery when the core crashes during capability
      probing.
- [x] Android: added an "Allow QUIC / UDP" setting (0.2.115) that disables
      the UDP-reject fallback rule for apps that do not fall back to TCP.
- [ ] Publish Windows and Android builds together in Releases with checksums
      and a single changelog.
- [x] Allow opting out of the remote stop list with
      `XEHN_DISABLE_REMOTE_CONTROL=1`, cap the stop-list response size and cap
      the displayed stop message.
- [ ] Consider signing the remote stop list, or removing the global stop
      switch entirely.

## P1: engineering

- [ ] Add GitHub Actions CI for formatting, `go vet`, tests and a Windows
      build. The workflow file is prepared locally and all Go files are now
      gofmt-clean, but the GitHub App used for this fork cannot write
      `.github/workflows/` (403, verified repeatedly), so the file still
      needs to be created by the repository owner in the GitHub web UI.
- [x] Add issue templates, a pull request template, `CONTRIBUTING.md` and
      `SECURITY.md`.
- [ ] Clarify the project licence and third-party GPL boundaries in a root
      `LICENSE` decision. Do not guess a licence for upstream code.
- [ ] Split the largest root-package files into internal packages.
- [x] Document every `replace` directive and local third-party patch
      (`docs/DEPENDENCIES.md`).
- [ ] Make the active exit path explicit in the UI: mode, transport, final
      exit and routing rule.

## P2: experience and maintenance

- [ ] Reproduce and fix UI readability / DPI scaling reports.
- [x] Explain the Windows and Android branches and download locations at the
      top of the README.
- [x] Android README/CHANGELOG version synced (0.2.115).
- [x] Scrub subscription URLs (including tokens) from fetch errors before
      they reach the GUI log; continue auditing other log paths.
