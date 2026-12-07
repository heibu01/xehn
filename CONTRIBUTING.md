# Contributing

## Branches

- `main` is the Windows desktop client.
- `xehn-android` is the Android client.

The two branches have largely separate file trees. Please base changes on the
branch for the platform you are fixing, and say which platform you tested.

## Before opening a pull request

For Go changes:

```sh
gofmt -w <changed-files>
go vet ./...
go test ./...
```

For Windows GUI changes, also build for Windows and attach screenshots for
visible UI changes. For Android changes, build the Android app and note the
device / Android version used for testing.

## Security-sensitive areas

Changes to subscription parsing, core downloading, self-update, system proxy,
TUN routing, DNS handling or remote control need extra care. Explain the trust
boundary in the pull request: what data comes from the network, what is
executed, and what happens when the download or parse fails.

Never commit real subscription URLs, tokens, WARP keys or account material.
