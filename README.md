# TierDesk

TierDesk 是飞牛 fnOS 上的 EasyTier 异地组网管理应用。它把 EasyTier 的组网能力做成开箱即用的 Web 界面：在浏览器里填写网络名称、密钥、对端节点和子网代理即可完成组网，启动后可以查看实时流量、连接拓扑和对端状态，也可以用 WireGuard 让手机扫码接入。

应用以原生 `.fpk` 安装，不依赖 Docker，随包携带官方 `easytier-core` / `easytier-cli` v2.7.2，支持 ARM64 与 x86_64 两种架构。

## 项目特色

- **原生 fnOS 应用**：以 `.fpk` 原生安装，不依赖 Docker；后端是单个 Go 程序，前端文件内嵌其中，无额外运行时依赖。
- **与飞牛系统深度集成**：通过飞牛统一网关访问，复用系统登录态；桌面入口、应用中心启停、数据目录与重启自动恢复均由系统统一管理。
- **开箱即用**：常用配置全部表单化，正向优化开关默认开启；表单与「高级 TOML」可随时切换，表单未展示的字段保存时原样保留。
- **状态一目了然**：实时流量曲线、连接拓扑、对端节点表（直连/中继、跳数、路径延迟）与 NAT 类型。
- **手机扫码接入**：内置 WireGuard 门户，管理客户端并导出 `.conf` 或二维码，自动推导连接地址（IPv6 优先）。
- **可靠与安全**：保存前校验并调用内核 `--check-config` 预检，启动失败自动回滚；只监听网关 Unix Socket，不额外暴露 TCP 端口；修改类请求要求管理员身份。
- **多配置与自动恢复**：可保存多套配置，同一时间运行一个；启动过的配置在应用或 NAS 重启后自动恢复。
- **中文友好**：日志默认显示中文事件摘要，错误提示给出可操作建议。

## 功能

- **概览**：显示当前网络、虚拟 IP、NAT 类型、上下行速率和累计流量、连接拓扑、对端节点表；可以看到每个对端是直连还是经由节点中继，以及跳数和路径延迟。
- **配置**：保存、编辑、导入多套配置。表单和高级 TOML 可以互相切换，表单里没有的字段会原样保留；运行中的配置支持编辑，保存时会校验并重启网络，新配置启动失败会自动恢复原配置。
- **WireGuard 接入**：开启 WireGuard 门户、管理客户端，导出 `.conf` 或生成二维码供手机扫码连接。
- **临时凭证**：给访客生成限时、可撤销的接入凭证，可设置 ACL 分组、是否可复用、是否允许中继和代理网段。
- **日志**：查看内核日志，默认把常见事件显示为中文摘要，也可以切到原始日志。
- **自动恢复**：启动过网络后，重启应用或 NAS 会自动恢复上次运行的配置；手动点击「停止」后不再自动启动。

对端节点支持 EasyTier 官方协议：连接协议 `tcp`、`udp`、`ws`、`wss`、`wg`、`quic`、`faketcp`、`derp`，发现地址 `http`、`https`、`txt`、`srv`，以及本机协议 `ring`、`unix`；监听地址支持 `tcp`、`udp`、`ws`、`wss`、`wg`、`quic`、`faketcp`、`ring`、`unix`，也支持 `协议:端口` 简写（如 `wg:11011`）与纯端口号（如 `11010`，保存时自动展开为多协议监听）。使用 `derp` 中继时，网络名称需为 3-64 个字符且网络密钥至少 16 字节。

## 工作方式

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

## 目录结构

```
TierDesk/
├── VERSION / go.mod / go.sum
├── CHANGELOG.md                   # 各版本更新内容
├── main.go                        # 入口：参数、监听、自动恢复、优雅退出
├── internal/easytier/             # 配置模型、TOML、校验、存储、进程管理、CLI
├── internal/api/                  # HTTP 接口、鉴权、运行状态、配置、门户、日志
├── web/                           # 内嵌前端（原生 JS/CSS，无构建链）
├── tools/genicon/                 # 生成应用图标
├── design-system/MASTER.md        # UI 设计记录
├── fpk/                           # fnOS 应用包源码（manifest、cmd、config、wizard、ui）
├── scripts/build.sh               # 双架构构建与打包
├── scripts/dev-run.sh             # 本地开发运行
├── .github/workflows/build.yml    # GitHub Actions 构建与发布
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

## GitHub Actions 与发布

仓库内的工作流是 `.github/workflows/build.yml`：

- 推送到 `main`、推送 `v*` 标签或手动运行时，工作流会安装 Go 和 fnpack 1.3.4，构建 ARM 与 x86 两个安装包并上传到 Actions Artifacts。
- 推送 `v*` 标签时，要求标签名和 `VERSION` 一致，并且 `CHANGELOG.md` 里有对应版本的章节。构建成功后自动创建 GitHub Release，把两个 `.fpk` 作为附件，Release 说明取该版本的更新内容。
- 签名是可选的。在仓库的 Actions Secrets 里配置 `FNOS_DEVELOPER_KEY`（`developer.key`）和 `FNOS_DEVELOPER_CRT`（`developer.crt`），内容可以是 PEM 文本或 base64 单行。配置后会用 `--signed` 构建，没配置则产出未签名包。

证书、私钥、构建产物、测试文件等都写进了 `.gitignore`，不要提交到仓库：

- `build/`、`dist/`、`fpk/app/bin/`、`*.fpk`
- `*.key`、`*.crt`、`*.csr`、`*.pem`、`.env*`、`fnos-signing/`
- `*_test.go`、`/tests/`、`/test/`、测试截图
- 本地运行数据、日志、`state.json`、`credentials.json`

发布新版本：

1. 更新 `VERSION`、`fpk/manifest` 的 `version` 和 `changelog`，并在 `CHANGELOG.md` 顶部添加本次版本章节；
2. 提交并推送到 `main`；
3. 打标签推送，例如 `git tag v0.1.46 && git push origin v0.1.46`。

## 安装

### 环境要求

- 飞牛 fnOS 1.1.3100 及以上
- 根据 NAS 架构选择安装包：ARM64 选 `_arm.fpk`，x86_64 选 `_x86.fpk`

### 安装步骤

1. 在 [Releases](https://github.com/cliii-one/TierDesk/releases) 下载对应架构的 `.fpk` 安装包。
2. 打开飞牛「应用中心 → 手动安装」，选择下载的安装包。
3. 未签名的包会提示“未经验证应用”，确认继续即可完成安装。
4. 安装完成后，飞牛桌面会出现 TierDesk 图标，点击打开即可使用。

也可以在 root shell 下通过命令行安装：

```bash
appcenter-cli install-fpk /path/to/tierdesk_<version>_<arm|x86>.fpk
```

### 权限说明

应用以 `run-as: root` 运行，因为创建 TUN 虚拟网卡和路由需要 root 权限；应用不会修改系统默认网关。由于需要 root 权限，本应用仅支持本地手动安装，不上架应用商店。

### 升级与卸载

- **升级**：在应用中心选择新版本 `.fpk` 覆盖安装即可，配置与运行数据保存在应用数据目录，升级后保留。
- **卸载**：在应用中心卸载会清空应用数据；卸载前请先备份数据目录下的 `configs/`（见「数据目录」）。

## 使用

### 快速开始

1. 打开「配置」页，点击「新建配置」，填写网络名称和网络密钥；同一网络中的所有节点必须保持一致。
2. 在「对端节点」填写共享节点或其他节点的地址，例如 `tcp://public.easytier.top:11010`。
3. 默认开启 DHCP 自动分配 IP；需要固定地址时关闭 DHCP，填写 `10.126.126.1/24` 这样的地址。
4. 需要让其他节点访问 NAS 所在局域网时，添加子网代理，例如 `192.168.1.0/24`。
5. 保存后到「概览」页点击「启动」。点击配置卡片可以只读预览完整 TOML。

运行中的配置可以编辑，保存时会重新校验并重启内核；如果新配置校验或启动失败，会恢复原配置并重新启动原网络。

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

注意：重新生成服务器私钥后，之前导出的客户端配置都会失效，需要重新导出。管理器会自动为 WireGuard 客户端网段添加回程路由；如果手机显示在线但访问不了 NAS，先确认 `AllowedIPs` 和访问地址是否正确。

### 运行与日志

- 启动成功后管理器会记住当前配置，应用或 NAS 重启后自动恢复；界面点击「停止」会清除这个记录。
- 日志页读取 `logs/easytier.log*` 和 `logs/console.log`。「简明事件」显示中文摘要，「原始日志」保留接口返回的原文。

## 数据目录

运行数据保存在 `TRIM_PKGVAR`，通常是 `/vol*/@appdata/tierdesk/`：

```
configs/<配置名>.toml   # 配置文件
state.json              # 期望运行状态
logs/                   # 内核日志与 console.log
xdg/                    # 内核使用的 XDG_DATA_HOME
```

备份时复制 `configs/` 目录即可。卸载后重新安装，应用中心会清空应用数据，重装前请先备份。

## 本地开发

```bash
# 构建（ARM 和 x86）
bash scripts/build.sh

# 本地开发运行：监听 127.0.0.1:18080，数据目录 .dev-data，跳过网关鉴权
bash scripts/dev-run.sh
```

开发模式下的接口示例：

```bash
curl -s http://127.0.0.1:18080/api/meta
curl -s http://127.0.0.1:18080/api/configs
```

生产模式经统一网关访问，需要带身份请求头，例如 `X-Trim-Userid: 1000`、`X-Trim-Isadmin: true`。

单元测试文件（`*_test.go`）按仓库约定不提交到 GitHub，需要时在本地保留并运行：

```bash
go test ./...
go vet ./...
```

## 注意事项

- 同一时间只运行一个网络配置。
- 应用只监听网关 Unix Socket（权限 `0666`），身份校验依赖飞牛统一网关注入的请求头；本机其他用户直接连接 Socket 时可伪造身份头，这与飞牛其他统一网关应用是相同的信任边界。
- 当前版本不支持系统服务安装、退出节点或默认路由改写、内核在线升级、多网络同时运行，也没有 Windows/macOS/Android 客户端。
- 启动失败时先查看错误提示和日志：端口被占用可在配置的监听地址里点「使用空闲端口」；WireGuard 客户端一直离线时，重点检查手机隧道开关、Endpoint 地址和 UDP 门户端口是否放行。

## 致谢

- [EasyTier](https://github.com/EasyTier/EasyTier)：组网内核与 CLI
- [LightTier](https://github.com/BeafJerky/LightTier)：交互与安全设计参考
- 飞牛 fnOS 应用开发文档与 fnpack
- UI 设计参考 `ui-ux-pro-max`

## 许可证

[MIT](LICENSE)
