TierDesk Windows 版使用说明
================================

TierDesk 是 EasyTier 的异地组网管理工具，可在 Windows 电脑上加入虚拟网络，并访问 NAS 或其他节点。

一、运行环境
- Windows 10 / 11（64 位，x64 或 ARM64，请下载对应版本）
- 首次运行需要管理员权限（用于创建 TUN 虚拟网卡与路由）
- 界面以原生桌面窗口运行（使用系统 WebView2）。Windows 11 已自带；Windows 10 若未安装
  WebView2 Runtime 会自动改用浏览器打开页面，也可从
  https://developer.microsoft.com/microsoft-edge/webview2/ 安装后获得窗口体验。

二、启动步骤
1. 将压缩包内的全部文件解压到同一个文件夹，不要单独移动 TierDesk.exe。
2. 双击 TierDesk.exe；系统提示“是否允许此应用对你的设备进行更改”时选择“是”。
3. 程序直接打开 TierDesk 桌面窗口（无需浏览器）。
4. 在窗口「配置」页填写网络名称、网络密钥，并按需添加对端节点与子网代理，保存后到「概览」页启动。

三、窗口与托盘
- 关闭窗口即退出程序，内核会一并停止。
- 系统托盘显示 TierDesk 图标：左键单击或菜单“打开 TierDesk”恢复窗口；右键菜单“退出”结束程序。
- 如需强制用浏览器打开页面，可运行：TierDesk.exe --browser

四、防火墙与端口
- 启动网络后 Windows 防火墙可能弹窗，请选择允许访问（专用/公用网络按需勾选）。
- 默认监听端口：EasyTier 11010/tcp+udp；WireGuard 接入 11013/udp（在配置中开启后）。
- 手机通过 WireGuard 接入时，需要路由器放行或转发 UDP 11013 端口。

五、数据与备份
- 配置和运行数据保存在：%APPDATA%\TierDesk\
  （可在资源管理器地址栏输入 %APPDATA%\TierDesk 打开）
- 备份时复制该目录下的 configs 文件夹即可。

六、常见问题
- 双击后没有任何反应：确认文件完整解压，且未被安全软件拦截；可右键 TierDesk.exe 选择“以管理员身份运行”。
- 窗口未弹出但浏览器打开了页面：系统缺少 WebView2 Runtime，安装后可恢复原生窗口体验。
- 页面打不开：查看日志 %APPDATA%\TierDesk\logs\manager.log；若端口 18080 被占用，程序会自动改用下一个端口。
- 创建网络失败：确认以管理员身份运行；检查日志页面的错误提示。
- 杀毒软件提示危险：包内的 wintun.dll、WinDivert64.sys 是 EasyTier 内核所需的网络驱动组件，请允许或添加信任。
- ARM64 版本说明：WinDivert 驱动暂不支持 ARM64，因此 ARM64 版的可选 faketcp 协议不可用（其余功能正常）。

七、文件说明
- TierDesk.exe              管理程序（原生桌面窗口 + 系统托盘）
- easytier-core.exe         EasyTier 组网内核
- easytier-cli.exe          EasyTier 命令行工具
- wintun.dll / WinDivert64.sys / Packet.dll  EasyTier 内核所需的网络驱动组件
- TierDesk.exe.manifest     应用程序清单（管理员权限与高 DPI 设置）
