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
- [x] Further improve recovery when the core crashes during capability
      probing: a crash or timeout on `mihomo -v` now short-circuits the
      per-protocol probes instead of relaunching the crashing core once
      (plus a retry) per protocol; the unknown verdict is not cached, so
      the next call re-probes after the core is allowlisted or replaced.
- [x] Android: added an "Allow QUIC / UDP" setting (0.2.115) that disables
      the UDP-reject fallback rule for apps that do not fall back to TCP.
- [ ] Publish Windows and Android builds together in one Release, each with
      SHA-256 checksums and its own version/changelog section (see
      `docs/RELEASE.md`).
- [x] Allow opting out of the remote stop list with
      `XEHN_DISABLE_REMOTE_CONTROL=1`, cap the stop-list response size and cap
      the displayed stop message.
- [ ] Consider signing the remote stop list, or removing the global stop
      switch entirely.

## P1: engineering

- [x] GitHub Actions CI added by the repository owner (the GitHub App
      cannot write `.github/workflows/`); first run passed `go vet`, tests
      and the Windows build. All Go files are gofmt-clean, so a formatting
      step can be added to the workflow later.
- [x] Add issue templates, a pull request template, `CONTRIBUTING.md` and
      `SECURITY.md`.
- [x] Licence position clarified without relicensing upstream code: no root
      `LICENSE` added; README "Rights and licence" states upstream rights,
      personal-use fork modifications, and third-party GPL boundaries.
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
      they reach the GUI log. The GUI log sink (`appendLog`) now scrubs
      every line again as defense in depth, proxy URLs (socks/http userinfo)
      are covered, and the `-proxy` parse error no longer echoes credentials.
