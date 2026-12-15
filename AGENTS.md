# AGENTS.md — 仓库协作规则

给在本仓库工作的 AI/协作者看的约定。项目本身的文档在 `docs/`。

## 上游同步（重要）

本仓库是 `hezhanleiok/xehn` 的 fork。上游有**两条平行分支，代表两个独立客户端**：

| 分支 | 客户端 | 代码形态 |
|---|---|---|
| `main` | Windows GUI + Linux CLI/GTK3 桌面 | Go（`client.go`、`subscribe.go`、`internal/core/`…） |
| `xehn-android` | 安卓 App | Kotlin + 独立 Go `engine/` 模块（gomobile 编 AAR） |

两者代码**不共用**：`main` 的 `client.go` / `subscribe.go` / `redact.go` 等在安卓分支不存在，安卓的 `engine.go` / `subout/` / `warp/` 在 main 也不存在。

**规则：查看上游时两个分支都要看，不能只比 `main`。** 逐笔评估后，有用的移植到我们仓库；**移植不得影响、覆盖、回退我们自己独立于上游的改动**。

流程：

1. 取回上游两条分支，不要只取 main：

   ```sh
   git fetch https://github.com/hezhanleiok/xehn.git \
       "refs/heads/main:refs/remotes/up-tmp/main" \
       "refs/heads/xehn-android:refs/remotes/up-tmp/xehn-android"
   ```

   本仓库 `remote.origin.fetch` 已放宽为 `+refs/heads/*:refs/remotes/origin/*`，`git fetch origin` 会取回全部自有分支；但上游要用上面的 URL 单独取。

2. 分别列出上游新增提交：

   ```sh
   git log --oneline main..up-tmp/main
   git log --oneline origin/xehn-android..up-tmp/xehn-android
   ```

3. 逐笔判断：修的是我们同样存在的缺陷 / 与我们无关 / 我们已独立修过。读提交正文，上游的根因与实测数据通常写在里面。

4. 有用的按提交移植，**先做冲突预检**再动手：

   ```sh
   git merge-tree --write-tree main up-tmp/main
   git cherry-pick -n <sha>
   ```

5. 冲突时以**我们的改动为准**，只补上游真正新增的逻辑。我们的安全加固、版本号策略、发布流程不因同步而改变。

6. 移植后必须双平台验证（GUI 文件带 `_windows`/`_linux` 后缀，Linux 主机编译不到 Windows 代码）：

   ```sh
   gofmt -l <changed files>
   go build ./...
   GOOS=windows go build ./...
   GOOS=windows go vet -unsafeptr=false ./...   # CI 用的正是这个参数
   go test -short ./...
   ```

7. 收尾清理临时引用：`git update-ref -d refs/remotes/up-tmp/main` 等。

## 已知待办：安卓侧（下次更新一起做）

`xehn-android` 分支有两项已评估确认、约定随下次更新实施：

1. **订阅 URL 强制 HTTPS**：`engine/subout/subscription.go` 的 `Fetch` 不校验 scheme，用户导入 `http://` 订阅时 `?token=` 会明文上网（内置源 `subBase` 已硬编码 https，可不受此限）。
2. **日志脱敏**：`VpnLog.kt` 把每行日志写入 `filesDir/logs/vpn.log` 并镜像到 logcat（tag `XEHN`），支持「分享日志」导出；而 `OnLog` 与返回给 Kotlin 的 JSON `error` 字段均未脱敏 —— 订阅拉取失败时 Go 的 http 错误会把完整 URL（含 `?token=`）带进去。可参考 main 分支 `redact.go` 的做法：保留 scheme/host/path，丢弃 userinfo/query/fragment，再兜一遍裸 `token=`/`password=` 片段。

3. **一键清理日志（2026-12-15 用户提出）**：功能已存在，但入口不够直接 —— 设置页「清空日志」行（`app/.../ui/SettingsScreen.kt:516`）→ 二次确认弹窗（`:600`）→ `EngineBridge.clearLogs()`（`EngineBridge.kt:893`，同时清环形缓冲并调 `VpnLog.clear()` 删除 `vpn.log` / `crash.log`）。下次改安卓时要确认是否把入口做成真正的一键：例如在日志面板上直接放清除按钮，或去掉确认步骤。


## 版本与发布

- 版本号来自 **release tag**，仓库里没有版本常量文件；`main.version` 由 CI 用 `-ldflags -X` 注入。
- 推送 tag 本身不触发构建，创建/发布 GitHub Release 才会（`release: types: [published]`）。
- 一个 Release 页挂三端产物：Windows ZIP、Linux 两包、Android APK。`android` 任务固定 checkout `xehn-android` 分支，版本号取自该分支 `app/build.gradle.kts`。安卓没改版本号时，APK 只是同一份代码的重复构建。
- 失败重跑优先用「Re-run failed jobs」；但若期间动过 tag，checkout 会因 ref 与记录的 SHA 不一致而拒绝，此时改用 `workflow_dispatch` 完整重跑。

## 通用约束

- 未经用户明确确认，不 commit、不 push、不改写 git 历史。
- 只改被要求的范围，不顺手重构。
- 凭据（PAT、账号私钥、订阅 token）不进仓库、不进日志、不写进提交信息。
