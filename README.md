<p align="center">
  <img src="fpk/app/ui/images/icon_256.png" alt="TierDesk 图标" width="96" height="96">
</p>

<h1 align="center">TierDesk</h1>

<p align="center"><strong>让异地组网，回归简单</strong></p>

<p align="center">
  <a href="https://github.com/cliii-one/TierDesk/releases/latest"><img src="https://img.shields.io/github/v/release/cliii-one/TierDesk?label=release&color=2563eb" alt="最新版本"></a>
  <img src="https://img.shields.io/badge/platform-fnOS%20%7C%20Windows-2563eb" alt="飞牛 fnOS 与 Windows 已支持">
  <img src="https://img.shields.io/badge/coming%20soon-iOS%20%7C%20Android%20%7C%20macOS-94a3b8" alt="iOS、Android、macOS 敬请期待">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-16a34a" alt="MIT License"></a>
</p>

> TierDesk 为 EasyTier 而生。它把网络配置、节点发现、子网代理与实时观测，收拢进一个克制而清晰的界面：不必背诵命令，也无需翻查文档，填好网络名称与密钥，剩下的交给它。启动之后，流量走向、连接拓扑、对端延迟与 NAT 类型尽收眼底——NAS 在书房，设备在千里之外，都像连在同一个局域网里。
>
> 飞牛 fnOS 与 Windows 已经就绪，iOS、Android 与 macOS 正在路上。TierDesk 想做的，不只是把组网搬到某个平台，而是让每一块屏幕都能平等地接入同一张网——无论你坐在 NAS 前，还是拿着手机走在路上，体验始终如一。

| 项目 | 说明 |
| --- | --- |
| 应用形态 | 飞牛 fnOS 原生应用（`.fpk`）；Windows 桌面程序（安装程序 + 原生窗口） |
| 内置内核 | 官方 EasyTier `easytier-core` / `easytier-cli` v2.7.2，随包分发并校验 SHA-256 |
| 运行依赖 | 无需 Docker；后端单个 Go 程序，前端文件内嵌，无额外运行时依赖 |
| 支持架构 | 飞牛 fnOS：ARM64 / x86_64；Windows：x64 / ARM64 |
| 开源许可 | TierDesk 基于 MIT License；EasyTier 内核遵循 LGPL-3.0 |

## 支持平台

| 平台 | 状态 | 安装包 | 架构 | 使用方式 |
| --- | --- | --- | --- | --- |
| 飞牛 fnOS | 已支持 | `tierdesk_<版本>_arm.fpk` / `_x86.fpk` | ARM64 / x86_64 | 应用中心手动安装，桌面图标打开页面 |
| Windows | 已支持 | `tierdesk_<版本>_windows_amd64_setup.exe` / `_arm64_setup.exe` | x64 / ARM64 | 运行安装程序一键安装，桌面图标启动原生窗口 |
| iOS / Android / macOS | 敬请期待 | 移动端与桌面端正在路上 | — | 后续版本支持 |

## 项目特色

- **全终端愿景**：飞牛 fnOS 与 Windows 已经就绪，iOS、Android 与 macOS 正在路上。同一套后端、前端与配置模型，让每一块屏幕都能平等地接入同一张网。
- **Windows 原生桌面体验**：标准安装程序一键安装，自动创建桌面与开始菜单快捷方式，可在系统设置中卸载；WebView2 原生窗口，无需浏览器；系统托盘常驻、关闭窗口最小化到托盘（托盘菜单「退出」才真正结束）；再次启动自动聚焦已有窗口；后台子进程不弹控制台、不闪屏。
- **飞牛原生应用**：`.fpk` 原生安装，通过飞牛统一网关访问并复用系统登录态；桌面入口、应用中心启停、数据目录与重启自动恢复均由系统统一管理。
- **开箱即用**：常用配置全部表单化，正向优化开关默认开启；表单与「高级 TOML」可随时切换，表单未展示的字段保存时原样保留。
- **状态一目了然**：实时流量曲线、连接拓扑、对端节点表（直连/中继、跳数、路径延迟）与 NAT 类型。
- **手机扫码接入**：内置 WireGuard 门户，管理客户端并导出 `.conf` 或二维码，自动推导连接地址（IPv6 优先）。
- **可靠与安全**：保存前校验并调用内核 `--check-config` 预检，启动失败自动回滚；飞牛版仅监听网关 Unix Socket，Windows 版仅监听本机回环；修改类请求需管理员身份。
- **多配置与自动恢复**：可保存多套配置，同一时间运行一个；启动过的配置在应用或 NAS 重启后自动恢复。
- **中文友好**：日志默认显示中文事件摘要，错误提示给出可操作建议。

## 功能

- **概览**：显示当前网络、虚拟 IP、NAT 类型、上下行速率和累计流量、连接拓扑、对端节点表；可以看到每个对端是直连还是经由节点中继，以及跳数和路径延迟。
- **配置**：保存、编辑、导入多套配置。表单和高级 TOML 可以互相切换，表单里没有的字段会原样保留；运行中的配置支持编辑，保存时会校验并重启网络，新配置启动失败会自动恢复原配置。
- **WireGuard 接入**：开启 WireGuard 门户、管理客户端，导出 `.conf` 或生成二维码供手机扫码连接。
- **临时凭证**：给访客生成限时、可撤销的接入凭证，可设置 ACL 分组、是否可复用、是否允许中继和代理网段。
- **日志**：查看内核日志，默认把常见事件显示为中文摘要，也可以切到原始日志。
- **关于**：品牌介绍与全终端平台展示（飞牛 fnOS、Windows 已支持，iOS/Android/macOS 敬请期待）、运行信息（应用版本、EasyTier 内核版本与「稳定版」标签、运行平台、实时内存占用）与致谢许可；应用与 EasyTier 内核分别支持检测更新，发现新版本后可直接「立即更新」，在线完成下载、SHA-256 校验、安装与重启（内核更新失败自动回滚）。
- **自动恢复**：启动过网络后，重启应用或 NAS 会自动恢复上次运行的配置；手动点击「停止」后不再自动启动。

对端节点支持 EasyTier 官方协议：连接协议 `tcp`、`udp`、`ws`、`wss`、`wg`、`quic`、`faketcp`、`derp`，发现地址 `http`、`https`、`txt`、`srv`，以及本机协议 `ring`、`unix`；监听地址支持 `tcp`、`udp`、`ws`、`wss`、`wg`、`quic`、`faketcp`、`ring`、`unix`，也支持 `协议:端口` 简写（如 `wg:11011`）与纯端口号（如 `11010`，保存时自动展开为多协议监听）。使用 `derp` 中继时，网络名称需为 3-64 个字符且网络密钥至少 16 字节。

## 工作方式

### 飞牛 fnOS

```
浏览器
  │  /app/tierdesk/
  ▼
飞牛统一网关（校验登录状态，转发 X-Trim-* 请求头）
  │  Unix Socket
  ▼
tierdesk-manager
  ├─ 配置与状态：$TRIM_PKGVAR/configs/*.toml、state.json
  ├─ 内核进程：easytier-core
  └─ 状态查询：easytier-cli → 127.0.0.1:15888-15897
```

- 只监听飞牛统一网关的 Unix Socket，不额外暴露 TCP 端口。
- 修改类请求要求 `X-Trim-Isadmin: true`，并拒绝跨站请求。
- 启动内核前先用 `easytier-core --check-config` 检查配置。
- 状态查询根据当前页面裁剪，并做了短缓存，减少 `easytier-cli` 进程调用。

### Windows

```
TierDesk.exe（原生窗口 + 系统托盘）
  ├─ 本地服务：127.0.0.1:18080（仅本机回环，跳过网关鉴权）
  ├─ 配置与状态：%APPDATA%\TierDesk\configs\*.toml、state.json
  ├─ 内核进程：easytier-core.exe（无控制台窗口）
  └─ 状态查询：easytier-cli.exe → 127.0.0.1:15888-15897
```

- 安装程序把程序安装到 `C:\Program Files\TierDesk`，创建桌面与开始菜单快捷方式，并注册卸载项。
- 默认使用 WebView2 原生窗口显示界面（不打开浏览器）；点击窗口关闭按钮会最小化到系统托盘继续运行，托盘菜单「退出」才真正结束程序；系统托盘可恢复窗口或退出。
- 端口被占用时自动改用下一个空闲端口；程序已在运行时再次启动会聚焦已有窗口。
- 未安装 WebView2 Runtime 或指定 `--browser` 时回退到系统浏览器。

## 目录结构

```
TierDesk/
├── VERSION / go.mod / go.sum
├── CHANGELOG.md                   # 各版本更新内容
├── main.go                        # 入口：参数、监听、自动恢复、优雅退出
├── main_platform_*.go             # 平台入口适配（桌面模式、数据目录、打开浏览器）
├── internal/easytier/             # 配置模型、TOML、校验、存储、进程管理、CLI
├── internal/api/                  # HTTP 接口、鉴权、运行状态、配置、门户、日志、内存统计
├── internal/desktop/              # Windows 原生窗口（WebView2；其他平台回退浏览器）
├── internal/tray/                 # Windows 系统托盘（其他平台为空实现）
├── web/                           # 内嵌前端（原生 JS/CSS，无构建链）
├── tools/genicon/                 # 生成应用图标
├── design-system/MASTER.md        # UI 设计记录
├── fpk/                           # fnOS 应用包源码（manifest、cmd、config、wizard、ui）
├── packaging/windows/             # Windows 安装程序脚本、应用清单、资源定义与使用说明
├── scripts/build.sh               # 双架构构建与打包
├── scripts/build-windows.sh       # Windows 版构建与打包
├── scripts/dev-run.sh             # 本地开发运行
└── README.md
```

## 构建

需要 Go 1.24+、fnpack（1.3.3+）、`unzip`、`curl`、`sha256sum`，在 Linux 上构建即可，ARM 和 x86 可以互相交叉编译。

```bash
# 默认同时构建 ARM 和 x86
bash scripts/build.sh

# 只构建一个架构
bash scripts/build.sh --arch arm
bash scripts/build.sh --arch amd64

# 已导入 fnOS 开发者证书时打签名包，否则默认未签名
bash scripts/build.sh --signed

# 国内网络可以指定下载镜像
GITHUB_MIRROR=https://ghproxy.vip/ bash scripts/build.sh
```

构建脚本会：

1. 编译 `build/<arch>/tierdesk-manager`（静态链接）；
2. 下载官方 EasyTier 内核压缩包到 `build/cache/`，并用内置的 SHA-256 校验；
3. 解压 `easytier-core`、`easytier-cli` 到 `build/<arch>/core/`，检查文件架构；
4. 按架构组装 fpk 目录、写入对应的 `platform`，调用 `fnpack` 打包。

产物在 `dist/` 下：

- `tierdesk_<version>_arm.fpk`，`platform=arm`
- `tierdesk_<version>_x86.fpk`，`platform=x86`

ARM 和 x86 不能共用一个包。`platform=all` 只适用于不含架构相关二进制的应用，这两个包都叫 `appname=tierdesk`，按设备架构选择安装。

### Windows 版

需要 NSIS（`makensis`）与 `go-winres`（未安装时脚本会用 `go run` 临时拉取）。

```bash
# 默认构建 x64 安装程序；可加 --arch arm64 或 --arch all
bash scripts/build-windows.sh
bash scripts/build-windows.sh --arch all

# 额外产出便携 zip（默认不产出，只产出安装程序）
bash scripts/build-windows.sh --portable
```

产物在 `dist/` 下：`tierdesk_<version>_windows_amd64_setup.exe`、`tierdesk_<version>_windows_arm64_setup.exe`。安装程序用 NSIS 封装，内含：

- `TierDesk.exe`（图标、管理员清单、版本信息已通过 go-winres 嵌入 exe，不再需要外置 `.manifest`）
- EasyTier Windows 内核 `easytier-core.exe`、`easytier-cli.exe`
- TUN/抓包驱动组件 `wintun.dll`、`WinDivert64.sys`、`Packet.dll`
- WebView2 加载器 `WebView2Loader.dll`
- 中文使用说明 `README-Windows.txt`、卸载程序 `Uninstall.exe`

安装程序会安装到 `C:\Program Files\TierDesk`，在桌面与开始菜单创建 TierDesk 快捷方式，并注册系统「应用与功能」中的卸载项；卸载时可选择是否删除配置数据。

Windows 版默认以原生窗口运行（WebView2，Windows 11 自带；Windows 10 如未安装 WebView2 Runtime 会弹窗提示并回退到浏览器，安装 WebView2 Runtime 后即可获得原生窗口体验）。`WebView2Loader.dll` 随安装包分发，`TierDesk.exe` 内也保留内嵌加载器作为兜底。上面的构建命令用于本地构建与调试，正式安装包请从 [Releases](https://github.com/cliii-one/TierDesk/releases) 下载。

## 安装

### Windows 版

1. 在 [Releases](https://github.com/cliii-one/TierDesk/releases) 下载对应架构的安装程序：`tierdesk_<version>_windows_amd64_setup.exe`（或 `arm64`）。
2. 双击安装程序，在 UAC 提示中选择「是」；按向导完成安装（默认安装到 `C:\Program Files\TierDesk`）。
3. 安装完成后，桌面和开始菜单会出现 **TierDesk 快捷方式**；向导最后一页可勾选「立即运行 TierDesk」。
4. 之后双击桌面图标即可启动，直接弹出 TierDesk 原生窗口（WebView2）；点击窗口右上角 X 会最小化到右下角系统托盘，程序与网络继续运行；需要退出时右键托盘图标选择「退出」。程序已在运行时再次点击桌面图标，会把已有窗口切回前台。若未安装 WebView2 Runtime 会弹窗提示并自动用浏览器打开页面，也可加 `--browser` 强制使用浏览器。
5. 托盘图标常驻：左键/菜单「打开 TierDesk」恢复窗口，右键菜单「退出」结束程序并停止内核。
6. 升级：在「关于」页点击「检测更新」，发现新版本后点击「立即更新」即可自动下载、校验并安装，安装完成后自动启动新版；也可以直接安装新版本安装程序，配置保留。卸载可在「设置 → 应用」或开始菜单 TierDesk 文件夹中操作。

> Windows 数据保存在 `%APPDATA%\TierDesk\`（配置在 `configs\`，日志在 `logs\`）。首次启动网络时若弹出防火墙提示，请允许访问；手机通过 WireGuard 接入时需在路由器放行或转发 UDP `11013`。

### 飞牛 fnOS 版

#### 环境要求

- 飞牛 fnOS 1.1.3100 及以上
- 根据 NAS 架构选择安装包：ARM64 选 `_arm.fpk`，x86_64 选 `_x86.fpk`

#### 安装步骤

1. 在 [Releases](https://github.com/cliii-one/TierDesk/releases) 下载对应架构的 `.fpk` 安装包。
2. 打开飞牛「应用中心 → 手动安装」，选择下载的安装包。
3. 未签名的包会提示“未经验证应用”，确认继续即可完成安装。
4. 安装完成后，飞牛桌面会出现 TierDesk 图标，点击打开即可使用。

也可以在 root shell 下通过命令行安装：

```bash
appcenter-cli install-fpk /path/to/tierdesk_<version>_<arm|x86>.fpk
```

#### 权限说明

应用以 `run-as: root` 运行，因为创建 TUN 虚拟网卡和路由需要 root 权限；应用不会修改系统默认网关。由于需要 root 权限，本应用仅支持本地手动安装，不上架应用商店。

#### 升级与卸载

- **升级**：在「关于」页点击「检测更新」，发现新版本后点击「立即更新」，TierDesk 会自动下载并校验安装包，停服备份后替换程序与 manifest、校验新版本并重启，启动失败会自动回滚到旧版本，配置与运行数据保留；升级完成后还会把应用中心数据库中的安装版本同步为新版本，应用中心列表显示保持一致。也可以在应用中心选择新版本 `.fpk` 覆盖安装。
- 注意：0.3.1 及更早版本的飞牛端更新逻辑无法真正替换版本，0.3.3 及更早版本的应用内升级不会同步应用中心显示的版本号；首次升级到 0.3.4 需先在应用中心手动覆盖安装一次，之后的版本即可在应用内直接更新并自动同步应用中心版本。
- **卸载**：在应用中心卸载会清空应用数据；卸载前请先备份数据目录下的 `configs/`（见「数据目录」）。

## 使用

### 快速开始

1. 打开「配置」页，点击「新建配置」，填写网络名称和网络密钥；同一网络中的所有节点必须保持一致。
2. 在「对端节点」填写共享节点或其他节点的地址，例如 `tcp://public.easytier.top:11010`。
3. 默认开启 DHCP 自动分配 IP；需要固定地址时关闭 DHCP，填写 `10.126.126.1/24` 这样的地址。
4. 需要让其他节点访问 NAS 所在局域网时，添加子网代理，例如 `192.168.1.0/24`。
5. 保存后到「概览」页点击「启动」。点击配置卡片可以只读预览完整 TOML。

> 运行中的配置可以编辑，保存时会重新校验并重启内核；如果新配置校验或启动失败，会恢复原配置并重新启动原网络。

### 高级选项

配置弹窗的「高级选项」覆盖 EasyTier 官方配置中的常用进阶字段：

- **IPv6 与 DHCPv6**：默认由内核自动分配虚拟 IPv6（DHCPv6，可自定义网段，默认 `fd6b:8c2d:91e4::/64`）；关闭后手动填写虚拟 IPv6。
- **行为开关**：按「基础与协议 / P2P 与 NAT 穿透 / 代理与加速」分组的常用 flags。正向优化开关默认开启（延迟优先、多线程、私有模式、加密、IPv6、绑定网卡、KCP/QUIC 代理、UDP FEC），限制/禁用类开关默认关闭，方便新手开箱即用。
- DHCP 支持自定义 IPv4 网段；WireGuard 客户端可填写 ACL 分组。

不常用的进阶字段（Secure Mode 私钥/公钥、临时凭证接入、TCP/UDP 端口白名单、映射监听地址、出口节点、手动路由、SOCKS5 代理、默认连接协议、压缩/加密算法、MTU、TUN 网卡名、中继网络白名单、带宽限制、多线程数量、socket_mark、实例名称、网络命名空间、公网 IPv6 分配/获取、自定义 STUN 服务器等）不在表单中展示，可在「高级 TOML」里直接编辑并原样保留。

这些字段在「高级 TOML」中手写启用同样有效：保存、启动校验与内核预检都会正常处理，表单保存时原样保留、不会被清掉（包括凭证接入配合 WireGuard 接入的场景）。

ACL、自定义 DNS、对端 `peer_public_key`、子网代理 `allow` 等嵌套结构仍在「高级 TOML」中编辑，表单保存时会原样保留。

### WireGuard 客户端接入

1. 编辑配置并开启「WireGuard 客户端接入」，确认监听地址（默认 `0.0.0.0:11013`），添加客户端名称和虚拟 IP，例如 `alice` / `10.14.14.2/24`，保存并启动。
2. 打开「WireGuard」页，选择手机连接地址：自动模式优先使用公网 IPv6，没有时回退 IPv4；也可以手填 DDNS 或 NAS 局域网地址。
3. 点击客户端二维码扫码接入，或下载 `.conf` 文件导入手机。连接地址需要手机能访问；外网使用时记得在路由器放行或转发 UDP `11013`。
4. 在手机上打开 WireGuard 的隧道开关，等待十几秒后刷新页面即可看到在线状态。

> 重新生成服务器私钥后，之前导出的客户端配置都会失效，需要重新导出。管理器会自动为 WireGuard 客户端网段添加回程路由；如果手机显示在线但访问不了 NAS，先确认 `AllowedIPs` 和访问地址是否正确。

### 关于与更新检测

- 「关于」页展示品牌介绍、支持平台（飞牛 fnOS、Windows 已支持，iOS、Android、macOS 敬请期待）、运行信息（应用版本、EasyTier 内核版本、运行平台、实时内存占用）与致谢许可。
- 内存占用为 TierDesk 管理器进程与运行中的 EasyTier 内核进程的常驻内存（RSS）之和，由后端实时读取进程统计（Linux 读取 `/proc/<pid>/statm`，Windows 调用 `GetProcessMemoryInfo`）；停留关于页期间每 2 秒自动刷新，悬停可查看管理器与内核各自的明细。
- 应用版本与 EasyTier 内核的「检测更新」彼此独立：点击哪个就只检测哪个，结果用弹窗提示，点击右上角 `×` 关闭；发现新版本时均提供「立即更新」与「前往下载」。内核只跟随稳定版通道，预发布版与 nightly 不会提示更新；关于页内核版本显示为精简日期格式（如 `2.7.2-20261223`），顶栏右上角只显示大版本号（如 `2.7.2`），悬停可查看完整版本。
- 应用内更新流程：自动下载当前平台与架构的安装包并校验 SHA-256（优先取 GitHub Release 附件摘要，取不到时读取 `SHA256SUMS.txt`）；校验失败立即中止并清理文件。飞牛版解包校验后停服、备份并替换程序与 manifest，通过 `cmd/main stop/start` 完成重启，并同步应用中心数据库中的版本号；Windows 版静默运行安装程序并在完成后自动启动新版。更新进度、安装日志与结果（`install.result`、`install.target`、`install.error`）保存在数据目录 `updates/` 下。
- 内核在线更新流程：下载 EasyTier 官方内核压缩包并校验 SHA-256（GitHub Release 附件摘要或官方 `SHA256SUMS`），解压校验新内核版本后停止内核、备份并替换内核文件，再按原配置重启网络；启动失败或版本不符会自动恢复旧内核并重新拉起原网络，配置与数据不受影响。
- 检测目标为各自 GitHub 仓库的最新 Release，内核当前版本实时读取随包 `easytier-core --version`，不依赖写死的版本号。
- 下载与网络：更新下载支持断点续传与失败重试；直连 GitHub Release 失败时会自动尝试备用镜像（安装包必须通过发布方 SHA-256 校验才会安装），也可通过环境变量 `TIERDESK_GITHUB_MIRROR` 指定自定义镜像并优先尝试。Windows 版会自动识别系统代理（设置 → 网络和 Internet → 代理），也支持 `HTTPS_PROXY` / `HTTP_PROXY` 环境变量；每次下载尝试与底层错误记录在数据目录 `updates/update.log`。

### 运行与日志

- 启动成功后管理器会记住当前配置，应用或 NAS 重启后自动恢复；界面点击「停止」会清除这个记录。
- 日志页读取 `logs/easytier.log*` 和 `logs/console.log`。「简明事件」显示中文摘要，「原始日志」保留接口返回的原文。

## 数据目录

| 平台 | 数据目录 |
| --- | --- |
| 飞牛 fnOS | `$TRIM_PKGVAR`，通常为 `/vol*/@appdata/tierdesk/` |
| Windows | `%APPDATA%\TierDesk\` |

两个平台的目录结构一致：

```
configs/<配置名>.toml   # 配置文件
state.json              # 期望运行状态
logs/                   # 内核日志与 console.log
xdg/                    # 内核使用的 XDG_DATA_HOME
updates/                # 应用内更新下载的安装包、update.log 与安装日志/结果
```

> 备份时复制 `configs/` 目录即可。飞牛应用中心卸载会清空应用数据，重装前请先备份。

## 本地开发

```bash
# 构建飞牛版（ARM 和 x86）
bash scripts/build.sh

# 构建 Windows 版（默认 x64）
bash scripts/build-windows.sh

# 本地开发运行：监听 127.0.0.1:18080，数据目录 .dev-data，跳过网关鉴权
bash scripts/dev-run.sh

# 桌面模式（Linux 上回退为打开浏览器，用于验证桌面模式逻辑：自动选端口、单实例检测）
go run . --desktop --data-dir .dev-data --bin-dir build/arm/core
```

开发模式下的接口示例：

```bash
curl -s http://127.0.0.1:18080/api/meta
curl -s http://127.0.0.1:18080/api/configs
curl -s http://127.0.0.1:18080/api/memory   # 当前管理器与内核的内存占用（RSS）
```

生产模式经统一网关访问，需要带身份请求头，例如 `X-Trim-Userid: 1000`、`X-Trim-Isadmin: true`。

本地调试应用内更新时，可用 `TIERDESK_GITHUB_BASE`、`TIERDESK_GITHUB_API_BASE` 指向模拟发布服务，并在临时目录模拟飞牛安装布局后设置 `TRIM_APPNAME`、`TRIM_APPDEST`、`TRIM_PKGVAR`（可选 `TRIM_APP_ROOT`）指向该目录，避免触发真实升级。

单元测试文件（`*_test.go`）按仓库约定不提交到 GitHub，需要时在本地保留并运行：

```bash
go test ./...
go vet ./...
```

## 注意事项

- 同一时间只运行一个网络配置。
- 飞牛版只监听网关 Unix Socket（权限 `0666`），身份校验依赖飞牛统一网关注入的请求头；本机其他用户直接连接 Socket 时可伪造身份头，这与飞牛其他统一网关应用是相同的信任边界。
- Windows 版只监听本机回环 `127.0.0.1` 并跳过网关鉴权，仅本机用户可访问；以管理员身份运行，点击关闭按钮会最小化到托盘，通过托盘「退出」菜单退出（异常结束进程时系统会自动结束内核）。
- 当前版本不支持系统服务安装、退出节点或默认路由改写、内核在线升级、多网络同时运行；移动端请使用 WireGuard 客户端接入。
- 启动失败时先查看错误提示和日志：端口被占用可在配置的监听地址里点「使用空闲端口」；WireGuard 客户端一直离线时，重点检查手机隧道开关、Endpoint 地址和 UDP 门户端口是否放行。

## 致谢与许可

TierDesk 的组网能力来自开源项目 [EasyTier](https://github.com/EasyTier/EasyTier)：随包分发的 `easytier-core` / `easytier-cli` 负责虚拟网络建立、节点发现、路由与数据转发，TierDesk 负责提供图形化管理界面与配置管理。感谢 EasyTier 项目及其贡献者持续维护这一优秀的去中心化组网工具。

| 项目 | 说明 |
| --- | --- |
| [EasyTier](https://github.com/EasyTier/EasyTier) | 组网内核与 CLI，随包分发并校验 SHA-256 |
| [LightTier](https://github.com/BeafJerky/LightTier) | 交互与安全设计参考 |
| 飞牛 fnOS 应用开发文档与 fnpack | 飞牛应用打包与系统集成参考 |
| `ui-ux-pro-max` | 界面风格与设计系统参考 |

**许可证**：TierDesk 基于 [MIT](LICENSE) 许可证开源；EasyTier 内核遵循其原项目许可证（LGPL-3.0），详见 [EasyTier 仓库](https://github.com/EasyTier/EasyTier)。
