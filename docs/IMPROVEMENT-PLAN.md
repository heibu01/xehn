# Improvement plan

This fork tracks work to make xehn more stable, transparent and easier to
maintain. It is intentionally separate from upstream; changes here are for
this fork unless explicitly proposed upstream later.

## P0: stability and trust

- [ ] Verify the Windows GDI repaint leak is fixed on current `main`; add a
      long-running repaint regression check if it is not.
- [x] Prefer the standard mihomo core asset over the `-compatible` build when
      downloading a core, and list available assets when none match.
- [ ] Add checksum verification for downloaded core binaries.
- [ ] Improve recovery when the core is missing, quarantined by antivirus or
      crashes during capability probing.
- [ ] Android: add a QUIC interception switch for bypass-mainland mode, or let
      custom rules exempt QUIC traffic.
- [ ] Publish Windows and Android builds together in Releases with checksums
      and a single changelog.
- [x] Allow opting out of the remote stop list with
      `XEHN_DISABLE_REMOTE_CONTROL=1`, cap the stop-list response size and cap
      the displayed stop message.
- [ ] Consider signing the remote stop list, or removing the global stop
      switch entirely.

## P1: engineering

- [x] Add GitHub Actions CI for formatting, `go vet`, tests and a Windows
      build.
- [x] Add issue templates, a pull request template, `CONTRIBUTING.md` and
      `SECURITY.md`.
- [ ] Clarify the project licence and third-party GPL boundaries in a root
      `LICENSE` decision. Do not guess a licence for upstream code.
- [ ] Split the largest root-package files into internal packages.
- [ ] Document every `replace` directive and local third-party patch.
- [ ] Make the active exit path explicit in the UI: mode, transport, final
      exit and routing rule.

## P2: experience and maintenance

- [ ] Reproduce and fix UI readability / DPI scaling reports.
- [ ] Explain the Windows and Android branches and download locations at the
      top of the README.
- [ ] Keep Android README version numbers in sync with releases.
- [ ] Audit logs for subscription URLs, tokens and account material.
