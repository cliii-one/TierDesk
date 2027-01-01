# TierDesk（飞牛 fnOS 原生版）

参考 [LightTier](https://github.com/BeafJerky/LightTier) 的功能取舍，为**飞牛 fnOS（ARM64）** 打造的轻量 EasyTier 组网管理器：

- **原生应用**：直接以 `.fpk` 安装，**不使用 Docker**；Go 单二进制 + 内嵌前端，ARM64 原生运行，内存/CPU 占用低。
- **可视化界面**：卡片式仪表盘、连接拓扑图、Peer 表格、配置表单/高级 TOML 双模式、日志查看；浅/深色自适应，适配桌面与手机浏览器（通过飞牛 App 打开）。
- **WireGuard 客户端接入**：界面内启用 WireGuard 门户、管理客户端、查看在线状态，一键导出客户端配置、下载 `.conf` 与生成二维码（手机扫码接入）。
- **开机恢复**：应用/NAS 重启后自动恢复上次运行的网络。
- 仅使用官方 `easytier-core` / `easytier-cli` v2.7.2（随包内置，按官方 SHA-256 校验）。

## 功能一览

| 页面 | 能做什么 |
|---|---|
| **概览** | 当前网络、主机名、虚拟 IP、网络名、NAT 类型；上传与下载双线分时图、累计流量；整行连接拓扑（延迟着色，普通节点与公共节点用不同图标，显示每个对端的到达路径：直连或经由谁中转、跳数、路径延迟；代理子网数量在头部标签显示）；对端表格含“路径”列与启停操作 |
| **配置** | 多个配置的保存与管理；点击配置卡片可只读预览；新建/编辑弹窗支持「表单」与「高级 TOML」双向切换；字段级中文校验；支持子网代理与端口转发（协议、本机监听、目标地址、备注）结构化编辑；运行中配置始终置顶并支持编辑“保存并重启”（失败自动回滚恢复原网络）；删除/启动操作；从 TOML 导入 |
| **WireGuard** | 门户概况、连接地址选择、设备列表；自定义地址记忆到浏览器；查看配置、下载 `.conf`、扫码接入 |
| **凭证** | 为访客生成限时、可撤销的临时接入凭证；支持 ACL 分组、可复用/一次性、允许中继与允许代理网段；密钥只在生成时显示一次，可复制与撤销；凭证持久化，重启网络后仍有效 |
| **日志** | 默认按事件查看常见消息的中文摘要，可筛选警告和错误、展开原文、切换文件和行数，复制摘要或原文 |

### 配置表单覆盖字段

- 基础：配置名、主机名、网络名称、网络密钥
- 网络：DHCP 自动分配 / 手动虚拟 IPv4（CIDR）、对端节点与监听地址（结构化行：先选协议再填地址，支持 tcp/udp/ws/wss/wg/quic/faketcp/derp 连接协议与 http/https/txt/srv 发现地址、ring/unix）、子网代理（结构化行：源网段 + 可选映射网段）
- **WireGuard 接入**：启用开关、监听地址（默认 `0.0.0.0:11013`）、服务器私钥（留空自动生成，可显示/复制/重新生成）、客户端列表（名称 + 虚拟 IP，如 `alice` / `10.14.14.2/24`）
- 高级开关：延迟优先、多线程、私有模式、启用加密、魔法 DNS、不创建 TUN（no-tun）
- 未在表单中的字段（`acl`、`port_forward`、`dns`、`vpn_portal_config.clients[].groups` 等）可在**高级 TOML** 中编辑并原样保留

## 架构

```mermaid
flowchart LR
  UI["可视化 Web 界面<br/>core.js · config.js · wg.js · logs.js · app.js · style.css（内嵌进 Go 二进制）"]
  GW["飞牛统一网关 /app/tierdesk/<br/>已登录，转发 X-Trim-* 头"]
  subgraph APP["tierdesk 原生应用（root）"]
    MGR["Go 管理器（tierdesk-manager）<br/>Unix Socket → TRIM_APPDEST/tierdesk.sock"]
    FS["数据目录 TRIM_PKGVAR<br/>configs/*.toml · state.json · logs/ · xdg/"]
    CORE["easytier-core 子进程（v2.7.2）"]
    CLI["easytier-cli（按需查询）"]
  end
  UI -->|"相对路径 fetch"| GW --> MGR
  MGR -->|"原子写 TOML / state.json"| FS
  MGR -->|"启动/停止/监视"| CORE
  MGR -->|"node / peer / stats show / vpn-portal（1.5s 缓存）"| CLI
  CLI -->|"RPC 127.0.0.1:1588x"| CORE
```

- **无 TCP 端口暴露**：只监听统一网关的 Unix Socket，免自建登录；鉴权依赖阿牛网关注入的 `X-Trim-Userid` / `X-Trim-Isadmin` 头。
- **重复登录防护**：非 GET 写操作要求 `X-Trim-Isadmin: true`，并拒绝 `Sec-Fetch-Site: cross-site`。
- **按需查询**：概览与 WireGuard 页约每 3 秒读取整体状态，状态缓存 1.5 秒。网络运行且概览可见时，另通过 `/api/traffic` 约每秒读取本机收发计数；切换页面或进入后台会停止这项高频查询。
- **网络状态**：使用当前 EasyTier 实例的 `traffic_bytes_self_tx` / `traffic_bytes_self_rx` 计数，不是 NAS 全部网卡流量。首次显示累计量，两次不同时间的计数可计算出第一个速率点，第二个速率点到达即连线。上传（蓝色实线）和下载（绿色虚线）共用时间与速率刻度。实时曲线仅在页面内存中保留最近 20 个采样点，不写入历史记录。悬停、轻触或用方向键查看真实采样值。拓扑动效仅表示链路路径，不表示流量大小。
- **内核安全**：启动前执行 `easytier-core --check-config` 预检；参数全部为常量，用户输入只落在 TOML 文件里，不拼 shell。

## 目录结构

```
TierDesk/
├── VERSION / go.mod / go.sum
├── CHANGELOG.md                   # 各版本更新内容（Release 说明来源）
├── main.go                        # 入口：参数、监听、自动恢复、优雅退出
├── internal/easytier/             # 配置模型、TOML、校验、密钥、门户解析、存储、进程管理、CLI
├── internal/api/                  # HTTP 路由、鉴权、配置/运行态/门户/日志处理器
├── web/                           # 内嵌前端（原生 JS/CSS，无构建链）
├── tools/genicon/                 # 纯 Go 生成应用图标
├── design-system/MASTER.md        # UI 设计系统（配色/字体/组件/无障碍规范）
├── fpk/                           # fnOS 应用包源码（manifest、cmd、config、wizard、ui）
├── scripts/build.sh               # 一键构建：编译 + 内核下载校验 + 图标 + 打包 fpk
├── scripts/dev-run.sh             # 本地开发运行（127.0.0.1 TCP + 跳过网关鉴权）
├── .github/workflows/build.yml    # GitHub Actions 双架构构建与 Release 发布
└── README.md
```

## 构建

环境要求（当前构建机已具备）：Linux（aarch64 或 x86_64 均可交叉编译）、Go 1.24+（`/usr/local/go/bin/go`）、`fnpack`（v1.3.3）、`unzip`、`curl`、`sha256sum`。

```bash
# 完整构建：默认同时产出 ARM 与 x86 两个包
#   dist/tierdesk_0.1.45_arm.fpk  （platform=arm）
#   dist/tierdesk_0.1.45_x86.fpk  （platform=x86）
bash scripts/build.sh

# 只构建某一个架构
bash scripts/build.sh --arch arm
bash scripts/build.sh --arch amd64

# 国内网络可指定镜像前缀（如 https://ghproxy.vip/ 或 https://gh-proxy.org/）
GITHUB_MIRROR=https://ghproxy.vip/ bash scripts/build.sh

# 已导入 fnOS 开发者证书时可签名打包（反之默认 --nosign，本地安装会有未经验证提示）
bash scripts/build.sh --signed
```

脚本会：
1. 按架构交叉编译 `build/<arch>/tierdesk-manager`（`CGO_ENABLED=0 GOOS=linux GOARCH=arm64|amd64`，静态链接）；
2. 分别下载 `easytier-linux-aarch64-v2.7.2.zip`（SHA-256 `61e122eb...`）与 `easytier-linux-x86_64-v2.7.2.zip`（SHA-256 `5778924e...`）到 `build/cache/`（支持断点续传）并校验；
3. 仅解压 `easytier-core`、`easytier-cli` 到 `build/<arch>/core/` 并校验为对应架构可执行文件（ARM aarch64 / x86-64）；
4. 生成图标 → 同步版本 → 按架构组装 `build/fpk-<suffix>/` 并写入对应 `platform` → `fnpack build` → 产出 `dist/tierdesk_<version>_arm.fpk` 与 `dist/tierdesk_<version>_x86.fpk`。

> ARM 与 x86 不能共用同一个包：`platform=all` 只适用于不含架构相关二进制的应用。两个包都是 `appname=tierdesk`，请按 NAS 架构选择对应安装包；x86 飞牛安装 `_x86` 包，ARM 飞牛安装 `_arm` 包。

## GitHub 自动构建与签名

仓库内置工作流 [`.github/workflows/build.yml`](.github/workflows/build.yml)：

- **触发方式**：推送 `main` 分支、推送 `v*` 标签（如 `v0.1.45`）、或在 Actions 页面手动运行 `构建 fnOS 安装包（ARM + x86）`。
- **构建内容**：`ubuntu-latest` 上安装 Go 与 fnpack 1.3.4，调用 `scripts/build.sh` 交叉编译 ARM 与 x86 两个安装包，上传为 Actions Artifacts。
- **标签发布**：推送的标签必须与 `VERSION` 一致，且 `CHANGELOG.md` 中要有对应版本章节；标签构建成功后自动创建 GitHub Release，Release 说明取自 `CHANGELOG.md` 当前版本的更新内容，并附上 `_arm.fpk` 与 `_x86.fpk`。
- **签名证书（可选）**：在仓库 `Settings → Secrets and variables → Actions` 添加两个 Secrets：
  - `FNOS_DEVELOPER_KEY`：`developer.key` 的 PEM 文本（或 base64 单行）
  - `FNOS_DEVELOPER_CRT`：`developer.crt` 的 PEM 文本（或 base64 单行）
  
  配置后工作流会通过 `fnpack cert import` 导入并执行 `scripts/build.sh --signed`，产出已验证签名的安装包；未配置时自动降级为未签名包并给出警告。
- **安全约定**：签名证书、私钥（`*.key` / `*.crt` / `*.csr` 等）、本地运行数据、构建产物、测试文件与截图均已写入 `.gitignore`，**禁止提交到仓库**；证书只通过 GitHub Secrets 注入并在构建结束后清理。

**发布新版本流程**

1. 更新 `VERSION`、`fpk/manifest`（`version` 与 `changelog`）以及 `CHANGELOG.md`（新增当前版本章节，写明本次更新内容）；
2. 提交并推送 `main`；
3. 打并推送标签（如 `git tag v0.1.46 && git push origin v0.1.46`）。

工作流会校验标签与 `VERSION` 一致、校验 `CHANGELOG.md` 有该版本记录，自动构建两个**签名**包、创建 GitHub Release（说明为该版本更新内容）并上传 `.fpk`。

## 安装到飞牛 fnOS

### 从 EasyTier Lite 迁移（首次更名）

飞牛根据包名区分应用。旧包 `easytier-fnos` 和新包 `tierdesk` 使用不同的数据目录，不能按原包覆盖升级。新版不会访问旧应用的私有目录。

1. 如果现在是通过该虚拟网络远程管理 NAS，请先切换到局域网或其他可用的管理连接，以免停止网络后失联。
2. 在旧版概览中停止网络，逐个打开「配置 → 编辑 → 高级 TOML」，将完整内容和配置名安全备份到本地。配置含网络密钥及可能的 WireGuard 私钥，勿公开分享。
3. 在飞牛应用中心停止旧应用，暂时保留它。手动安装 TierDesk，进入「配置 → 从 TOML 导入」，使用原名逐个导入。不要同时启动两套内核。
4. 选择原配置，点击「重启」。核对对端、虚拟 IP 和 WireGuard 连接后再决定是否卸载旧应用。配置导入不包含日志和系统运行状态，回退时先停止 TierDesk。

### 安装新包

**方式一（推荐）**：下载对应架构的安装包（ARM 设备选 `dist/tierdesk_0.1.45_arm.fpk`，x86 设备选 `dist/tierdesk_0.1.45_x86.fpk`），打开飞牛「应用中心 → 手动安装」选择该文件；如提示“未经验证应用”，确认继续即可。

> 也可以从 GitHub Actions 的 Artifacts 或 Releases 页面下载对应架构的 `.fpk`。

**方式二（本机 root shell）**：

```bash
appcenter-cli install-fpk /path/to/tierdesk_0.1.45_arm.fpk   # ARM 设备
appcenter-cli install-fpk /path/to/tierdesk_0.1.45_x86.fpk   # x86 设备
```

安装后在飞牛桌面出现 **TierDesk** 图标，点击即通过统一网关打开 `/app/tierdesk/`。

> 本应用以 `run-as: root` 运行（创建 TUN 虚拟网卡/路由需要），仅适合本机手动安装使用，不能上架应用商店；它**不会修改系统默认网关**。当前会话为普通用户时无法直接调用 `appcenter-cli`，请用应用中心界面安装。

## 使用指南

### 1. 新建配置并启动

1. 打开「配置」页 → 新建配置（或从 TOML 导入）。
2. 填写：
   - **网络名称** + **网络密钥**（同一网络的所有节点必须一致）
   - **对端节点**：可填共享节点（如 `tcp://public.easytier.top:11010`）或其他节点的公网地址；每行一个
   - 自动分配 IP（DHCP）保持开启即可；需要固定地址时关闭并填写 `10.126.126.1/24`
   - 想让其他节点访问 NAS 所在局域网：在「子网代理」填写家里网段（如 `192.168.1.0/24`）
3. 保存后回到「概览」选择配置，点击「重启」；运行后按钮切换为「停止」。

### 2. WireGuard 客户端接入（手机/电脑无需安装 EasyTier）

前置条件：网络密钥已填写；手机能访问 NAS 的 **UDP 门户端口**（默认 `11013`）——同一 Wi-Fi 直接用 NAS 内网 IP，外网需在路由器把 UDP `11013` 端口转发到 NAS 内网 IP，或使用公网 IPv6/DDNS。

1. 「配置」→ 编辑配置 → **WireGuard 接入** → 打开「启用 WireGuard 客户端接入」。
2. 监听地址保持 `0.0.0.0:11013`（可改）；服务器私钥留空会自动生成（也可点刷新按钮重新生成）。
3. 添加客户端：例如名称 `alice`，虚拟 IP `10.14.14.2/24`；再加一个为 `bob` / `10.14.14.3/24`（同一网段、地址唯一；不要填网络地址 `.0` 或广播地址 `.255`）。最多 64 个。
4. 保存并启动配置。
5. 打开「WireGuard」页：
   - 「手机连接地址」选择「自动」优先使用公网 IPv6，没有时回退 IPv4。点 IPv6 或 IPv4 可固定当前检测到的地址；「自定义」可填 DDNS 域名或 NAS 局域网地址和端口。预览默认打码，点击眼睛查看。更改只影响新导出的配置，不会修改手机上已有的隧道。
   - 用 IPv6 时需满足：手机所在网络（流量或 Wi-Fi）有 IPv6；路由器/防火墙允许外网向 NAS 的 UDP 门户端口（默认 `11013`）入站。内核的门户监听 `0.0.0.0:11013` 会同时绑定 `[::]:11013`，IPv4/IPv6 都能接入。家用宽带 IPv6 前缀会变化，长期使用建议填写 IPv6 DDNS 或定期更新地址。
   - 在客户端列表点击二维码图标查看实际 Endpoint、复制配置或扫码；点击旁边的下载图标保存 `tierdesk-<客户端名>.conf`。二维码含私钥，请勿分享。
   - 手机安装 WireGuard 客户端，扫码添加隧道 → **在 App 里打开该隧道开关**（只添加不开启不会在线）→ 等待 10~30 秒刷新本页，客户端状态应变为「在线」。

配置示例（界面自动生成，无需手写）：

```ini
[Interface]
PrivateKey = <客户端私钥>
Address = 10.14.14.2/32

[Peer]
PublicKey = <服务器公钥>
AllowedIPs = 10.14.14.0/24, 10.10.100.0/24, 192.168.1.0/24
Endpoint = mynas.example.com:11013
# 或 IPv6：Endpoint = [2001:db8::1000]:11013
PersistentKeepalive = 25
```

说明：
- 客户端私钥由内核按客户端名称从服务器私钥派生；**重新生成服务器私钥后，已导入的客户端配置都会失效**，需要重新导出。
- 导出配置里的 `AllowedIPs` 会自动包含：门户网段（`10.14.14.0/24`）、EasyTier 虚拟网段（如 `10.10.100.0/24`）以及配置的子网代理网段。手机端旧配置需要重新扫码或手动补上 EasyTier 虚拟网段，才能访问 `10.x` 虚拟网络里的设备与 NAS 的虚拟 IP。
- `groups`（ACL 分组）不在表单里，可在高级 TOML 的 `[[vpn_portal_config.clients]]` 中添加 `groups = ["admin"]`，但必须在 `[acl]` 中声明对应分组，否则内核会拒绝启动。
- 旧版（v2.6 及以前）`client_cidr` 门户格式在 v2.7 内核中已失效：本应用会明确提示，表单保存时会迁移为新结构，请确认迁移后的客户端列表。
- **手机显示在线但打不开 NAS 页面**：0.1.14 开始，管理器启动内核后会自动为 WireGuard 门户客户端网段（如 `10.14.14.0/24`）补一条指向 EasyTier 虚拟网卡的回程路由（`ip route replace 10.14.14.0/24 dev <虚拟网卡> scope link`），无需手动配置。修复前表现为客户端能握手/显示在线，但访问 `http://10.10.100.1:5666` 等地址一直超时。
- **手机访问飞牛 OS**：连接 WireGuard 后，浏览器打开 `http://<NAS 虚拟 IP>:5666`（如 `http://10.10.100.1:5666`，HTTPS 用 `5667`）；也可在配置里加子网代理 `10.10.10.0/24` 后用 `http://10.10.10.100:5666` 访问。
- **一直显示“离线”的排查顺序**：
  1. 看手机 WireGuard App 是否已经打开隧道开关，且握手时间在更新；
  2. 确认弹窗里的 `Endpoint` 地址手机能访问：同一 Wi-Fi 改成 NAS 内网 IP:11013 重新生成二维码测试；
  3. 外网使用：IPv4 需在路由器只把 **UDP 11013** 转发到 NAS 内网 IP（不是 TCP）；有公网 IPv6 时直接用 IPv6 地址/DDNS（用页面上的 IPv6 快速填入或手动填 `[IPv6]:11013`），并确认路由器防火墙放行 UDP 11013 入站；
  4. 改完 Endpoint 后重新点击二维码图标扫码导入（或手动编辑手机端 Endpoint），旧二维码不会自动更新；
  5. 仍离线时查看「日志」中的内核错误（已自动过滤查询产生的 RPC 提示）。

### 3. 自动启动（默认行为，无需设置）

- 通过「重启」成功启动一次网络后，管理器会自动记住当前配置；之后**重启应用、重启 NAS、升级应用**都会自动恢复运行，无需再手动点击启动。
- 在界面点击「停止」会清除自动恢复标记；浏览器仍记住上次的配置名，方便点击「重启」恢复该网络。

### 4. 日志

「日志」页读取 `<数据目录>/logs/` 下的 `easytier.log*`（内核滚动日志）与 `console.log`（内核控制台输出捕获）。启动失败时，错误信息会包含内核输出的最后几行。

「简明事件」按新到旧显示，时间转换为浏览器本地时间；相邻同级别、同内容记录合并计次，筛选数量按合并前事件计算。已识别的消息显示中文，其他消息显示简短原文。展开可查看详情；「原始日志」保留接口返回的顺序及内容，可能含敏感信息，请勿直接公开分享。

## 数据目录与备份

- 运行数据位于 `TRIM_PKGVAR`（通常为 `/vol*/@appdata/tierdesk/`）：
  - `configs/<配置名>.toml`（配置真相源，可直接拷贝备份）
  - `state.json`（期望运行状态）
  - `logs/`（内核日志）
  - `xdg/`（`XDG_DATA_HOME`，供内核写入 machine-id 等）
- 备份：复制 `configs/` 目录即可；也可在界面里查看高级 TOML 并自行保存。
- 卸载后重新安装会被应用中心清空应用数据，重装前请先备份。

## 本地开发与测试

> 按仓库约定，`*_test.go` 单元测试文件、测试截图与构建产物不提交到 GitHub（见 `.gitignore`）；如需保留测试，请放在本地。干净克隆下执行 `go test ./...` 只做包编译检查。

```bash
# 运行全部 Go 单元测试（无需 root/TUN，使用假内核脚本）
TMPDIR="$PWD/.tmp" GOPROXY=https://goproxy.cn,direct /usr/local/go/bin/go test ./...
TMPDIR="$PWD/.tmp" /usr/local/go/bin/go vet ./...

# 开发模式运行（本机 127.0.0.1:18080，跳过网关鉴权）
# 需要 build/tierdesk-manager 与 build/core/{easytier-core,easytier-cli}
bash scripts/build.sh
bash scripts/dev-run.sh
```

无浏览器验证 API（开发模式）：

```bash
curl -s http://127.0.0.1:18080/api/meta
curl -s http://127.0.0.1:18080/api/configs
# 生产模式（经网关或本机 socket 测试）需带身份头：
# -H 'X-Trim-Userid: 1000' -H 'X-Trim-Isadmin: true'
```

## 安全说明与边界

- **root 运行**：为创建 TUN 虚拟网卡与路由；不修改系统默认网关；不能上架商店。
- **仅统一网关访问**：不监听 TCP 端口；Socket 权限 0666（与飞牛网关应用惯例一致，网关以另一用户连接）。本机其他用户若直连 Socket 可伪造身份头——与飞牛其他网关应用相同的信任边界，普通家庭 NAS 场景可接受。
- **写操作最小权限**：非 GET 请求要求管理员身份头；跨站请求被拒。
- **内核完整性**：随包内核来自官方 Release，构建时校验 SHA-256；启动前经 `--check-config` 预检。
- **不提供的功能**：系统服务安装（nssm/systemd）、退出节点/默认路由改写、内核在线升级、多网络同时运行、Windows/Android/macOS 版本。

## 排障

| 现象 | 排查 |
|---|---|
| 应用中心提示“未经验证应用” | fpk 使用 `--nosign` 打包；本地手动安装确认继续即可，或导入开发者证书后用 `--signed` 重新打包 |
| 点击卡片打开空白 | 查看 `<数据目录>/logs/manager.log`；确认 `fpk/cmd/main start` 能成功（`status` 返回 0） |
| 启动失败并提示配置校验失败 | 按错误里内核输出的原因修改配置（常见：缺网络名称、旧版 WireGuard 格式、不支持 flag） |
| 端口冲突（`Address in use` / `监听端口被占用`） | 常见于 NAS 上已安装其他 EasyTier 应用（如 EasyTier-EUI）占用了默认 `11010`。在「配置 → 编辑 → 监听地址」点“使用空闲端口”自动换用可用端口并保存重启，或停止占用端口的应用；RPC 端口 15888-15897 被占时自动顺延 |
| 界面显示“已停止”且状态徽标为红色 | 查看概览页错误条；修复配置后重新启动 |
| WireGuard 客户端连不上 | 检查 Endpoint 是否为手机可达的公网 IP/DDNS:端口；路由器/防火墙放行对应 UDP 端口；确认已点击「重启」且门户状态为“已启用”；查看客户端卡片错误信息与日志 |
| 客户端状态一直离线 | 确认手机隧道已打开；服务端监听地址未写成 `127.0.0.1`；服务器私钥与客户端配置来自同一份导出 |
| 手机导入二维码失败 | 重新生成二维码并确认 Endpoint 地址不含空格/中文；也可下载 `.conf` 手动导入 |

## 参考与致谢

- [EasyTier](https://github.com/EasyTier/EasyTier)（LGPL-3.0）：组网内核与 CLI
- [LightTier](https://github.com/BeafJerky/LightTier)：交互与安全设计参考
- 飞牛 fnOS 应用开发规范（统一网关、生命周期脚本、fnpack）
- UI 设计系统由 `ui-ux-pro-max` 生成并收敛（见 `design-system/MASTER.md`）
