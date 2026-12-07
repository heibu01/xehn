# Security Policy

xehn is a proxy client. It handles subscription URLs, WARP account material,
system proxy settings, TUN routing and downloaded core binaries, so security
reports are taken seriously.

## Reporting a vulnerability

Please do not publish exploit details, subscription URLs, tokens or account
material in a public issue.

Open a private security advisory on GitHub if that feature is enabled for the
repository. Otherwise, contact the maintainer privately first and include:

- affected platform and xehn version;
- a minimal reproduction;
- the impact you believe it has;
- logs with secrets removed.

## Sensitive data in logs

Before sharing logs, remove:

- subscription URLs and tokens;
- WARP private keys and account IDs;
- control codes;
- local file paths that reveal your user name, if that matters to you.

## Remote control

The Windows client can read a published remote stop list. Set
`XEHN_DISABLE_REMOTE_CONTROL=1` before starting xehn to opt out of that check
for the current install.
