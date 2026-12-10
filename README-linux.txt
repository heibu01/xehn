══════════════════════════════════════════════════════════════
  WARP Client — Linux amd64
  适用于 Xubuntu 26.04 / Ubuntu 26.04 及同类 x86_64 发行版
══════════════════════════════════════════════════════════════

【使用须知】

  · 本软件开源免费，仅供学习交流使用，禁止售卖！
  · 项目主页(免费下载/反馈): https://github.com/heibu01/xehn
  · 每台设备首次运行会生成一个控制码；若该控制码被远程停用，
    客户端将无法连接。
  · 程序只在本机配置一条加密隧道，不提供、不代理任何服务器资源。
  · 本包是命令行客户端；需要与 Windows 一致的图形界面时，
    请下载同版本的 XEHN-<版本>-linux-amd64-desktop.tar.gz。

【快速开始】

  1. 解压到任意可写目录：
       tar -xzf XEHN-<版本>-linux-amd64.tar.gz
       cd XEHN-<版本>-linux-amd64

  2. 查看版本与帮助：
       ./xehn version
       ./xehn -h

  3. 注册本设备的 WARP 账号：
       ./xehn register

  4. 连接（创建 TUN 通常需要 root 或 CAP_NET_ADMIN）：
       sudo ./xehn connect

  5. 查看状态 / 断开：
       ./xehn status
       sudo ./xehn disconnect

【目录说明】

  xehn                 主程序（命令行）
  core/
    mihomo             Clash 核心（已内置，可直接替换更新）
    geosite.dat        Geo 数据 — 「绕过大陆」分流预设需要
    geoip.metadb       Geo 数据 — 同上
  licenses/
    GPL-3.0.txt        GPL-3.0 许可证全文（mihomo 为 GPL-3.0）
  THIRD_PARTY_NOTICES.md  第三方组件清单与再分发义务

  运行时自动生成（都在本目录内，删除即重置）：
    warpscout-account.json   本设备的 WARP 账号
    cache.json               扫描结果缓存
    state.json               连接状态
    core/config.yaml         mihomo 配置
    xehn.log                 日志

【常见问题】

  · 提示权限不足或无法创建 TUN：使用 sudo 运行 connect/disconnect，
    或给 xehn 授予 CAP_NET_ADMIN。
  · 没有 mihomo：本包已内置 core/mihomo；若被删除，程序会提示下载。
  · 系统代理：Linux 版不会自动修改桌面代理设置，需要时请手动把
    应用指向 xehn 的本地 SOCKS/HTTP 端口。
