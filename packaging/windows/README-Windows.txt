TierDesk Windows 版使用说明
================================

TierDesk 是 EasyTier 的异地组网管理工具，可在 Windows 电脑上加入虚拟网络，并访问 NAS 或其他节点。

一、安装
1. 下载 tierdesk_<版本>_windows_amd64_setup.exe（ARM64 设备请下载 arm64 版本）。
2. 双击安装程序；系统提示“是否允许此应用对你的设备进行更改”时选择“是”。
3. 按向导完成安装（默认安装到 C:\Program Files\TierDesk）。
4. 安装完成后，桌面和开始菜单会出现 TierDesk 快捷方式；安装向导最后一页可直接勾选“立即运行 TierDesk”。

二、运行环境
- Windows 10 / 11（64 位，x64 或 ARM64，请下载对应版本）
- 程序以管理员权限运行（用于创建 TUN 虚拟网卡与路由）
- 界面以原生桌面窗口运行（使用系统 WebView2）。Windows 11 已自带；Windows 10 若未安装
  WebView2 Runtime 会自动改用浏览器打开页面，也可安装后获得原生窗口体验。

三、启动与使用
1. 双击桌面上的 TierDesk 图标启动程序。
2. 程序直接打开 TierDesk 桌面窗口（无需浏览器）。
3. 在窗口「配置」页填写网络名称、网络密钥，并按需添加对端节点与子网代理，保存后到「概览」页启动。
4. 点击窗口右上角 X 会最小化到右下角系统托盘，程序与网络继续运行；需要退出时右键托盘图标选择“退出”，内核会一并停止。系统托盘图标：左键单击或菜单“打开 TierDesk”恢复窗口。

四、防火墙与端口
- 启动网络后 Windows 防火墙可能弹窗，请选择允许访问（专用/公用网络按需勾选）。
- 默认监听端口：EasyTier 11010/tcp+udp；WireGuard 接入 11013/udp（在配置中开启后）。
- 手机通过 WireGuard 接入时，需要路由器放行或转发 UDP 11013 端口。

五、数据与备份
- 配置和运行数据保存在：%APPDATA%\TierDesk\（可在资源管理器地址栏输入 %APPDATA%\TierDesk 打开）
- 备份时复制该目录下的 configs 文件夹即可。

六、升级与卸载
- 升级：在 TierDesk「关于」页点击「检测更新」，发现新版本后点击「立即更新」即可自动下载、校验并安装，安装完成后自动启动新版；也可以下载新版本安装程序直接安装，配置数据会保留。
- 内核更新：在「关于」页 EasyTier 内核一栏点击「检测更新」，发现新的稳定版内核后点击「立即更新」，会自动下载校验官方内核并替换；若网络正在运行会短暂断开并自动恢复，失败自动回滚。
- 卸载：在 Windows“设置 → 应用”中找到 TierDesk 卸载，或使用开始菜单 TierDesk 文件夹中的“卸载 TierDesk”；卸载时可选择是否同时删除配置数据。

七、常见问题
- 安装时提示架构不匹配：请确认下载的安装包与系统架构一致（x64 或 ARM64）。
- 弹出提示“未检测到 WebView2 Runtime”并改用浏览器打开：请安装 Microsoft Edge WebView2 Runtime
  （https://go.microsoft.com/fwlink/p/?LinkId=2124703），安装后重新打开 TierDesk 即可恢复原生窗口。
- 其他原因导致窗口未弹出：查看 %APPDATA%\TierDesk\logs\manager.log，并把错误信息反馈给开发者。
- 页面打不开：查看日志 %APPDATA%\TierDesk\logs\manager.log。
- 应用内更新下载失败：先确认网络可访问 GitHub；如使用代理，请在“设置 → 网络和 Internet → 代理”中启用系统代理，
  或设置 HTTPS_PROXY 环境变量。更新会自动重试并尝试备用线路，详细错误见 %APPDATA%\TierDesk\updates\update.log；
  也可以点击“前往下载”手动安装新版本。
- 创建网络失败：确认以管理员身份运行；检查日志页面的错误提示。
- 杀毒软件提示危险：程序内置的 wintun.dll、WinDivert64.sys 是 EasyTier 内核所需的网络驱动组件，请允许或添加信任。
- ARM64 版本说明：WinDivert 驱动暂不支持 ARM64，因此 ARM64 版的可选 faketcp 协议不可用（其余功能正常）。

八、安装目录文件说明
- TierDesk.exe              管理程序（原生桌面窗口 + 系统托盘，已内置图标与管理员清单）
- easytier-core.exe         EasyTier 组网内核
- easytier-cli.exe          EasyTier 命令行工具
- wintun.dll / WinDivert64.sys / Packet.dll  EasyTier 内核所需的网络驱动组件
- WebView2Loader.dll        WebView2 窗口加载器（用于显示原生窗口）
- Uninstall.exe             卸载程序
- README-Windows.txt        本说明
