# Dependencies and local patches

## Local replace directives

| module | replaced with | why |
|--------|---------------|-----|
| `github.com/lxn/walk` | `./third_party/walk` | `bufferedPaint` leaked one enhanced metafile (GDI handle + memory) per repaint: the per-frame buffered canvas was abandoned without `Dispose()`, so `MeasureTextPixels`' lazily created metafile was never closed. After roughly 10 minutes of repainting the process hit the 10000-handle GDI quota and drawing failed (sidebar icons disappeared, text overlapped). The local copy adds `defer buffered.Dispose()` in `third_party/walk/customwidget.go`. Verified present on current `main`; do not drop the replace without re-checking that fix upstream. |

## Pseudo-version dependencies

These direct dependencies are pinned to commits rather than releases.
Each one should be reviewed when upgrading: check whether a tagged
release now contains the needed change, and record the reason here.

| module | pinned | notes |
|--------|--------|-------|
| `github.com/Diniboy1123/connect-ip-go` | `v0.0.0-20260613064811-66cba32d7d33` | MASQUE / CONNECT-IP |
| `github.com/Diniboy1123/usque` | `v1.5.1-0.20260720063354-6aa03fc97d12` | WARP MASQUE client |
| `github.com/amnezia-vpn/amneziawg-go` | `v0.2.20-0.20260709022233-c1e9bb3758e7` | AmneziaWG |
| `github.com/lxn/walk` | `v0.0.0-20210112085537-c389da54e794` | replaced locally, see above |
| `github.com/lxn/win` | `v0.0.0-20210218163916-a377121e959e` | Win32 bindings for walk |

## Module name

`go.mod` still declares `module github.com/xhwarp/warp-client`, which does
not match the repository name. Renaming the module is a breaking change for
anyone importing it and for `-ldflags -X` paths, so it needs a deliberate
decision rather than a drive-by edit.
