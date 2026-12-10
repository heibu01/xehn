══════════════════════════════════════════════════════════════
  WARP Client — Linux amd64 桌面版（GTK3）
  适用于 Xubuntu 26.04 / Ubuntu 26.04 及同类 x86_64 发行版
══════════════════════════════════════════════════════════════

【与 Windows 版一致的功能】

  · 首页：连接状态、出口 IP、地区/节点、延迟、实时吞吐、
    本次会话流量、60 秒延迟曲线、连接/断开、协议选择、
    TUN 全局捕获。
  · 节点：WARP 端点缓存列表（延迟/丢包）、手动指定默认节点、
    自动选择最快、收藏、重新扫描；订阅模式（Clash YAML /
    ss:// vmess:// trojan://）导入（URL / 文件 / 剪贴板 /
    二维码图片）、刷新、延迟测试、设为当前节点、自动选最快。
  · 设置：隧道协议（wg/awg/wwarp/masque/masque-h2/masque-mm）、
    WARP-in-WARP 内外层、系统代理或 TUN、IPv4/IPv6/双栈、
    Psiphon 出口、OpenVPN（VPN Gate）出口与固定节点、
    路由预设与直连/代理域名、DNS、本地代理端口、局域网共享
    （含认证）、自动修复、开机自启、启动后自动连接、
    核心检查/下载。
  · 日志：运行日志与连接事件、复制、清空、打开数据目录、
    载入 xehn.log、诊断信息。
  · 关于：版本、核心版本、控制码、远程控制检查、
    更新检查、第三方许可说明。

【Psiphon 出口（可选，需自备组件）】

  Psiphon 是外部出口组件，不随包分发。启用前把两个官方文件放进 core/：

    core/psiphon         Linux 版 psiphon-tunnel-core 可执行文件（chmod +x）
    core/client.config   Psiphon 官方 client.config 凭据

  也可用环境变量 PSIPHON_EXE、PSIPHON_CONFIG 指向它们。缺少时连接会报
  "psiphon executable not found" 或 "未找到官方 client.config"。

【安装依赖】

  GTK3 运行时是唯一的系统依赖（Xubuntu 默认已带）：

    sudo apt install libgtk-3-0

  兼容性：程序按 x86-64 基线构建，不要求 AVX2；Sandy Bridge
  （如 i5-2540M）等只支持 x86-64-v2 的老机器也能运行。

【快速开始】

  1. 解压：
       tar -xzf XEHN-<版本>-linux-amd64-desktop.tar.gz
       cd XEHN-<版本>-linux-amd64-desktop

  2. 启动图形界面：
       ./xehn gui

     也可以不带参数直接运行（默认进入图形界面）：
       ./xehn

  3. 在「设置」里选择协议与捕获模式，回到首页点「连接」。

【TUN 全局模式】

  TUN 会创建虚拟网卡并修改路由，需要 root 或 CAP_NET_ADMIN：

    sudo -E ./xehn gui

  普通用户只建议使用「系统代理端口」模式，然后在浏览器或
  系统代理里填 127.0.0.1:7890（端口可在设置里改）。

【安装到应用菜单（可选）】

  在当前解压目录执行：

    mkdir -p ~/.local/share/applications
    sed "s|@DIR@|$PWD|g" XEHN.desktop \
      > ~/.local/share/applications/xehn.desktop
    update-desktop-database ~/.local/share/applications 2>/dev/null || true

  之后即可在应用菜单里搜索 XEHN。

【命令行仍然可用】

  桌面版保留了完整的命令行客户端：

    ./xehn version
    ./xehn register
    ./xehn connect
    ./xehn status
    ./xehn disconnect

【目录说明】

  xehn                  主程序（图形界面 + 命令行）
  core/mihomo           Clash 核心（已内置，可直接替换更新）
  core/geosite.dat      Geo 数据 —「绕过大陆」分流预设需要
  core/geoip.metadb     Geo 数据
  README.txt            本文件
  XEHN.desktop          应用菜单模板
  share/icons/...       图标

【常见问题】

  · 启动报 “cannot open display”：请在图形桌面会话内运行，
    而不是纯 SSH 终端；TUN 模式请用 sudo -E 保留 DISPLAY。
  · 连接成功但浏览器不代理：本版本不自动修改 Linux 系统代理，
    请把浏览器/应用代理指向 127.0.0.1:<本地代理端口>，
    或使用 TUN 模式。
  · 系统代理端口被占用：设置里换一个端口后重连。
  · 核心下载失败：网络受限时可手动把 mihomo 放到 core/ 下。

  项目主页（免费下载/反馈）：https://github.com/heibu01/xehn
