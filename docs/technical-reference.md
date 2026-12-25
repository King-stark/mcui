# MCUI 技术参考文档

本文档汇总 MCUI 的入站协议参数细节、订阅与 Clash（Mihomo）兼容性说明、Agent 安装脚本与命令行参数、内核运行与遥测机制，以及源码构建与真实内核回归测试说明。

## 目录

- [入站协议与参数](#入站协议与参数)
  - [通用编排机制](#通用编排机制)
  - [SOCKS5 认证入站](#socks5-认证入站)
  - [Xray-core 协议参数](#xray-core-协议参数)
  - [Xray-core 路由与出站配置](#xray-core-路由与出站配置)
  - [sing-box 协议参数](#sing-box-协议参数)
  - [Mieru (mita) 协议参数](#mieru-mita-协议参数)
  - [Tsubasa 多用户隧道](#tsubasa-多用户隧道)
- [证书管理与 ACME](#证书管理与-acme)
- [运维增强与安全加固](#运维增强与安全加固)
- [订阅中心](#订阅中心)
- [订阅格式与 Clash 兼容](#订阅格式与-clash-兼容)
- [Agent 部署与命令行参数](#agent-部署与命令行参数)
  - [Docker Agent](#docker-agent)
  - [install-agent.sh 脚本行为](#install-agentsh-脚本行为)
  - [关闭证书校验作用域](#关闭证书校验作用域)
  - [二进制命令行参数](#二进制命令行参数)
- [内核运行与遥测机制](#内核运行与遥测机制)
  - [配置校验与 LKG 安全撤回](#配置校验与-lkg-安全撤回)
  - [节点遥测与 CPU 指数平滑](#节点遥测与-cpu-指数平滑)
- [开发构建与真实内核测试](#开发构建与真实内核测试)

---

## 入站协议与参数

### 通用编排机制

- **安装前置检查**：新建入站前，目标节点对应的内核插槽（Core Slot）必须已完成安装，否则 Master 会拒绝创建。
- **表单与 JSON 双模式**：入站表单根据所选内核的能力动态展示协议、传输层、安全层与密钥生成工具；也可随时切换至 **「JSON 配置」** 模式直接编辑 `settings` 与 `streamSettings`（适用于扩展内核或自定义高级字段）。
- **列表快捷启停、排序与跨节点克隆/迁移**：入站列表支持一键启用/停用、按「自定义排序 / ID / 备注 / 端口 / 协议」排列（自定义排序顺序直接作用于订阅输出，并可通过 `PUT /api/inbounds/reorder` 调整），同时支持一键将入站 **克隆到本节点/其他节点**（可选同步复制客户端绑定与 Host 规则）或 **原子迁移到目标节点**（自动同步源与目标双节点配置）。
- **订阅与转发覆写（Host Rules）**：任意入站可配置多条 Host 覆写规则（支持多地址展开、单地址独立端口 `host:port` / `[IPv6]:port` 与规则级默认端口回退、安全层、SNI、Host 请求头、Path/ServiceName、ALPN、uTLS 指纹、AllowInsecure 与排除指定订阅格式），满足 CDN 优选与多中转机不同端口转发场景；端口优先级为「地址独立端口 > 规则默认端口 > 入站端口」；存在启用规则时按规则顺序展开订阅，清空或全部停用后回退至节点默认公网地址。
- **默认连接 IP**：每个入站可选择 IPv4 或 IPv6，创建时默认 IPv4；入站列表启用开关后方可快捷切换。分享链接及聚合订阅会按此设置选择节点对应的公网 IP；IPv6 分享链接与 Clash 节点名称会以 `[IPv6] <节点名>` 开头，分享弹窗中的节点标签保留原名。节点配置了连接域名时仍优先使用该域名；未配置连接域名且所选类型公网 IP 尚未上报时，该入站不会生成分享链接。此项只决定客户端连接地址，Xray 入站的 `listen` 仍需单独配置为支持 IPv6 的地址，Mieru 则监听所有网络接口。
- **端口冲突检查**：同一节点下所有入站（含 Mieru 和 Tsubasa 端口范围）会由 Master 自动校验端口区间是否重叠。

### SOCKS5 认证入站

1. 先更新 Master 和节点 Agent。在「入站管理」选择 Xray 或 sing-box，协议选 **SOCKS5**，填写监听地址和端口（例如 `1080`）。建议只监听内网地址或回环地址，必要时通过 Host 规则指定客户端可达的地址和端口。
2. 在「客户端」创建专用客户端并绑定入站。用户名为客户端标识 `email`，密码为连接密码 `password`（新建时留空自动生成），各为 1–255 字节。禁用、过期、已超额的客户端不会下发；没有活跃客户端时不启动该监听。**SOCKS5 账号密码及代理流量没有协议层加密，不要在不可信网络中裸传，也不要与其他协议共用密码。**
3. 在客户端分享弹窗复制 `socks5://用户名:密码@主机:端口#备注`，特殊字符会自动编码。如果客户端不识别该链接，可手动填写原始账号密码或使用 Clash / Mihomo YAML、sing-box JSON 订阅。两种内核的出站均能导入 `socks5://` 和 `socks://`。在 Clash、sing-box 订阅中可用 `skip=socks` 或 `skip=socks5` 排除此协议。

API 的 `protocol` 为 `socks`（创建、更新也接受 `socks5`），`streamSettings` 为 `{"network":"tcp","security":"none"}`，不支持 TLS、REALITY 或 WS 等外层封装。`settings` 可留空或填 `{"auth":"password"}`，不能指定匿名认证或手写账号列表。Xray 可选 `settings.udp: true` 开启 UDP 转发，默认关闭；sing-box 原生支持 UDP，无需该字段。UDP 转发需要客户端支持 UDP ASSOCIATE，且防火墙与 NAT 允许访问内核返回的 UDP 中继地址和端口。

### Xray-core 协议参数

- **支持协议**：`VLESS`、`Trojan`、`VMess`、`Shadowsocks`、[SOCKS5](#socks5-认证入站)
- **传输层（Network）**：`TCP (Raw)`、`WebSocket (WS)`、`gRPC`、`XHTTP (SplitHTTP)`、`HTTPUpgrade`（均提供可视化表单与 JSON 双模式）。
- **安全层（Security）**：`REALITY`、`TLS`、`无加密 (None)`。
- **高级选项（Sniffing / Sockopt / Fallbacks）**：Xray 入站表单内置折叠高级区块，支持可视化配置流量嗅探（`enabled`、`destOverride`、`routeOnly`、`domainsExcluded`）、`streamSettings.sockopt`（`acceptProxyProtocol`、`tcpFastOpen`、`tcpMptcp`、`tproxy`、`mark`、`tcpcongestion`）以及 VLESS / Trojan 回落配置 `settings.fallbacks`（`dest`、`name`、`alpn`、`path`、`xver`）。
- **REALITY Watch 自动巡检与候选目标扫描**：针对 REALITY 入站，Master 可通过节点 Agent 隧道（`POST /v1/probe/reality`）从节点本地网络真实发起 TLS 1.3 握手探测；支持开启每 10 分钟后台巡检、配置最多 10 个备用目标并在连续 3 次失败后自动切换目标、触发节点对账与推送通知，同时支持一键扫描候选目标（`POST /api/xray/reality-scan`）。

#### VLESS Encryption

- 默认值为 `none`。
- 在面板点击 **「生成加密参数」** 可生成匹配的 X25519 认证参数，也可填写 `xray vlessenc` 生成的参数：
  - `decryption` 下发至服务端 Xray 配置；
  - `encryption` 写入客户端分享链接与聚合订阅。
- 服务端 `decryption` 与客户端 `encryption` 必须同时启用或同时为 `none`。
- 需要使用支持 VLESS Encryption 的 Xray 与客户端；重新生成参数后需更新客户端订阅。

#### REALITY

- 支持配置回落目标（`dest`）、伪装域名（`serverNames` / SNI）、X25519 公私钥对、Show 调试日志、uTLS 客户端指纹（`chrome` / `firefox` / `safari` / `ios` / `android` / `edge` / `360` / `qq` / `random` / `randomized`）、最大时间差（毫秒，`0` 表示不限制）、`SpiderX`（须以 `/` 开头）与多个 `Short ID`（每个为 2–16 位偶数长度十六进制字符）。
- 新建入站或点击 **「重新生成密钥对」** 时会自动生成 4 个随机 Short ID；也可自行增删，分享链接与 Clash 配置默认使用第一个 Short ID。
- 修改密钥或 Short ID 后需更新客户端订阅。

#### Shadowsocks 与 Shadowsocks 2022

- **支持加密方法**：
  - 传统 AEAD：`chacha20-ietf-poly1305`、`aes-256-gcm`、`aes-128-gcm`
  - Shadowsocks 2022：`2022-blake3-aes-128-gcm`、`2022-blake3-aes-256-gcm`、`2022-blake3-chacha20-poly1305`
- **SS 2022 入站密钥规则**：
  - 密钥须为标准 Base64 编码：`2022-blake3-aes-128-gcm` 需 16 字节，`2022-blake3-aes-256-gcm` 和 `2022-blake3-chacha20-poly1305` 需 32 字节。
  - 可在入站表单中查看、修改或点击生成；新建入站或切换加密方法时留空会自动生成随机密钥，编辑同加密方法的已有入站时留空则保留原密钥。
  - 修改服务端密钥后需所有绑定客户端更新订阅。
- **多用户 vs 单用户模式**：
  - **SS 2022 AES**（`2022-blake3-aes-128-gcm` / `2022-blake3-aes-256-gcm`）：多用户模式会基于客户密码派生各自的 PSK，并在订阅中组合 `<serverKey>:<userKey>`。请为客户设置高强度密码。
  - **SS 2022 ChaCha20**（`2022-blake3-chacha20-poly1305`）：Xray 上游仅支持**共享密钥单用户模式**，所有绑定客户共享同一入站密钥，无法单独撤销某客户或统计其独立流量；当入站没有绑定任何启用客户时，该入站不会启动。如需独立客户控制请选择 SS 2022 AES。

### 多内核路由与出站入口

侧边栏「路由与出站」采用与入站管理一致的 **「先选节点，再选内核 (Core)」** 级联交互：先选定目标节点（展示在线状态与已安装内核标签），再选择该节点上的 Xray 或 sing-box 进行编排；首次进入时默认选择首个已安装受支持内核的节点及其首个已安装内核，此后会自动将当前所选节点与内核持久化至浏览器本地存储（`mcui.routing.lastSelection`），在切换到其他页面后再返回「路由与出站」时自动恢复切换前的节点与内核；切换节点时若新节点未安装当前内核，会自动回退到其已安装的受支持内核。节点内核卡片可直接进入对应配置（Xray 与 sing-box 均显式携带对应 `core` 参数），旧 sing-box 路由链接会跳转到统一入口。两个内核页面统一标题与保存文案（`保存并下发` / `Save & Deploy`）；各 Core 的配置和下发状态独立；存在未保存修改时顶部会显示提示条（支持一键放弃修改或立即保存并下发），切换节点、切换内核、重新加载、点击侧栏/品牌链接离开或关闭/刷新标签页（`beforeunload`）时均会提示确认防止误丢草稿。

sing-box 路由与出站页面（`/routing?core=sing-box`）已与 Xray 对齐，采用 4 标签页结构：
- **出站管理**：支持分享链接一键解析填充（`vless://`、`vmess://`、`trojan://`、`ss://`、`hy2://`、`tuic://`、`socks://`、`http://`）、批量链接 / Base64 订阅导入、从面板其他节点导入链式出站、JSON 导入/导出、完整协议及 TLS/REALITY/传输层表单、上游 `detour` 链式代理，以及 `endpoints`（如 WireGuard / WARP）折叠编辑；重命名或删除标签时自动检查并联动更新引用（`route.final`、规则 `outbound`、出站 `detour`、出站组 `outbounds`、规则集 `download_detour`、DNS `detour`）。
- **路由与 SRS 规则集**：支持 `route.final` 默认出站、常用分流预设（嗅探、DNS 劫持、拦截 BT/私有 IP/广告、中国直连）、完整条件表单（入站/认证用户/域名/IP/端口/协议/SRS 规则集/反选）及可视化 `rule_set`（remote/local SRS）管理与预设快捷添加。
- **出站组与测速**：可视化管理 `urltest`（自动测速选优）与 `selector`（手动策略组）出站，直接在路由规则中引用。
- **DNS 配置**：可视化管理 `dns.servers`、`dns.final`、`dns.strategy` 及常用 DNS 预设；高级 JSON 视图支持按区块（`all`、`outbounds`、`endpoints`、`route`、`ruleSet`、`dns`）编辑，并支持通过 `DELETE /api/nodes/{id}/singbox-config` 一键恢复默认配置。

Xray 与 sing-box 出站列表均内置 **节点侧出站连通性与延迟测速**（`POST /api/nodes/{id}/probe-outbounds`，经 Yamux 隧道由目标节点 Agent 发起 TCP / TLS / HTTP 探活并返回毫秒延迟与错误明细）。Xray 删除出站时检查引用，改名时提示影响并更新已有联动字段。新增支持路由或出站管理的 Core 时，应将其编辑器接入统一入口，按该 Core 的配置能力实现对应界面、保存下发、引用提示和文档。

### Xray-core 路由与出站配置

每个节点的 Xray-core 实例可独立配置 `outbounds`、`routing` 及可选的 `dns`、`fakedns`、`observatory`、`burstObservatory`、`reverse`（数据持久化于 Master `node_xray_configs` 表，通过 `GET/PUT/DELETE /api/nodes/{id}/xray-config` 管理，并在对账时随 `DesiredCoreSpec` 下发至 Agent）。

- **默认配置兼容**：未自定义出站与路由的节点继续使用 MCUI 内置默认配置：
  - `outbounds`：`direct`（`freedom`）与 `blocked`（`blackhole`）；
  - `routing`：`domainStrategy: "AsIs"`，内置 `ip: ["geoip:private"] -> blocked` 规则。
- **保留标签与内部 API 保护**：
  - `mcui-api` 为系统保留标签，Master 与 Agent 均拒绝将其用作自定义出站 `tag`、负载均衡器 `tag`、规则 `outboundTag`/`balancerTag` 或 `inboundTag`。
  - Agent 渲染最终 `config.json` 时始终将 `inboundTag: ["mcui-api"] -> outboundTag: "mcui-api"` 置于 `rules[0]`，确保流量统计与管理 API 通道不受自定义规则影响。
- **出站协议、分享链接解析与链式代理**：
  - 添加/编辑出站弹窗支持 **「可视化表单 / JSON 配置」** 双向同步，并在弹窗顶部内置 **分享链接实时解析**：粘贴 `vless://`、`vmess://`、`trojan://`、`ss://`、`hy2://` / `hysteria2://`、`wireguard://` / `wg://`、`socks://`、`http://` 可直接解析填充至表单与 JSON（支持 ECH、REALITY `pqv`、XHTTP `extra`、`finalmask` 等参数，同时支持多行与 Base64 订阅批量导入，以及从面板已有节点入站生成链式出站）。
  - 支持 `freedom`（含 `domainStrategy`、`redirect`、`fragment`、`noises`）、`blackhole`、`vless`、`vmess`、`trojan`、`shadowsocks`（含 UoT）、`hysteria`（v2）、`wireguard`（含 `reserved` 等 WARP 字段及多 Peer）、`socks`、`http`、`dns`、`loopback`，以及 `streamSettings.sockopt`（`dialerProxy` 多跳前置代理、TFO、MPTCP、HappyEyeballs）与 `mux`；`outbounds[0]` 为默认出站。
- **RoutingBasic、规则启停与高级模块**：
  - **基础分流 (`RoutingBasic`)**：快捷配置默认出站、一键屏蔽 BT/私有 IP/广告、国内 IP 与域名直连、以及强制 IPv4 分流（自动同步 `direct`/`blocked`/`IPv4` 出站）；更改出站 `tag` 时自动联动重命名关联规则、`balancers` 及 `dialerProxy`。
  - **路由规则**：支持规则 `enabled` 开关（停用规则保留在面板但不写入 Agent `config.json`）、`comment` 备注、`sourceIP`（渲染时规范化为 `source`）、`sourcePort`、`localPort`、`vlessRoute`、HTTP `attrs`，并支持规则 JSON 批量导入/复制。
  - **负载均衡器与测速**：支持 `random`、`roundRobin`、`leastPing`、`leastLoad`（含 `baselines`/`costs`）、跨均衡器 `fallbackTag` 自动维护 `_bl_` 回环出站与路由规则，并自动联动生成/清理 `observatory` 与 `burstObservatory`。
  - **DNS 与 FakeDNS**：支持开关节点内置 Xray DNS、管理 `DNS Servers`（含 Cloudflare / Google / Quad9 / AdGuard / Control D 快速预设）、静态 `hosts` 与 `fakedns` 地址池，并在「高级 JSON」视图中按区块直接编辑完整模板。
- **Master 校验与 Agent 预检**：
  - Master 在保存前校验 `tag` 唯一性、`dialerProxy` 与均衡器 `fallbackTag` 引用有效性、`domainStrategy` / `domainMatcher` 合法性以及路由规则目标与匹配条件完整性，并校验可选顶层 JSON 对象结构。
  - Agent 渲染最终配置时自动剔除已禁用规则与面板元数据（`enabled`、`comment`），将 `sourceIP` 规范化为 `source`；下发到在线 Agent 后仍需经过 `xray run -test -config` 预检，若预检失败且未发生入站凭据撤回，Agent 会保留原运行进程并将错误通过 `syncStatus: "pending"` / `syncErrors` 回传面板。

---

### sing-box 协议参数

- **最低版本要求**：`sing-box >= 1.12.0`（推荐 `1.13+` / `1.14+`）。默认从 `hurried9326/singbox_v2ray_api` 获取版本与安装包，包名为 `sing-box-<版本>-linux-<架构>.tar.gz`。可选 `SagerNet/sing-box` 官方源或自定义仓库。Master 使用 GitHub Release Asset 的 SHA-256 校验安装包。
- **支持协议与特性**：
  - **[SOCKS5 (`socks`)](#socks5-认证入站)**：使用已绑定的活跃客户端生成 `users`，支持 TCP 和 UDP。
  - **Hysteria 2 (`hysteria2`)**：支持多用户 `users`、`up_mbps` / `down_mbps`（留空则由内核默认 BBR 控制）、`ignore_client_bandwidth`、Salamander 混淆（`obfs`）与可选 `hopPorts`（订阅链接与 Clash 配置自动附带 `mport` / `ports`）。可在入站中打开 Agent 防火墙托管，Linux Agent 会用 nftables 或 iptables 将端口段转发到监听端口，关闭或删除托管后清理 MCUI 规则链。
  - **TUIC v5 (`tuic`)**：支持多用户 `UUID + Password`、拥塞控制（`bbr` / `cubic` / `new_reno`）、`zero_rtt_handshake`、心跳间隔与 `udp_relay_mode`（`native` / `quic`）。
  - **AnyTLS (`anytls`)**：支持多用户 `password` 与自定义 `padding_scheme`（每行一条规则，留空沿用 sing-box 内置策略）。
  - **VLESS (`vless`)**：支持 `xtls-rprx-vision` 与 `REALITY`（自动转换面板 `realitySettings.dest` 为 sing-box `handshake.server` / `server_port`）、`TLS` 与 `TCP` / `WebSocket` / `gRPC` / `HTTPUpgrade`。
  - **Shadowsocks 2022 (`shadowsocks`) + ShadowTLS v3**：
    - `2022-blake3-aes-128-gcm` 与 `2022-blake3-aes-256-gcm` 支持多用户 `users`（与 Xray 一致的派生 PSK 规则）；`2022-blake3-chacha20-poly1305` 与传统 AEAD 采用单密码模式，无活跃客户时自动跳过下发以撤回凭证。
    - 启用 **ShadowTLS v3** 外壳时，Agent 自动生成内部 Shadowsocks 入站（`<tag>-ss`）与对外监听的 ShadowTLS v3 入站（`detour: "<tag>-ss"`），支持 `handshakeServer` / `handshakePort` 与 `strict_mode`。
  - **Trojan (`trojan`) / VMess (`vmess`) / NaiveProxy (`naive`)**：支持对应传输层与 TLS 配置（VMess 不支持 REALITY）。
- **双栈监听与 TLS 自签支持**：
  - `listen` 设为 `::` 时在 Linux 上同时监听 IPv4 与 IPv6；配合入站的「默认连接 IP」即可独立生成 IPv4 或 IPv6 分享链接。
  - `Hysteria 2`、`TUIC`、`AnyTLS`、`NaiveProxy` 必须启用 TLS；可在表单指定节点本地证书/私钥路径，或在测试阶段开启 **「自动生成自签证书」**（Agent 在 `cores/sing-box/certs/` 生成 ECDSA 自签证书并在订阅中附加 `insecure=1` / `skip-cert-verify: true`）。
  - sing-box 可视化表单会在保存启用的 TLS 入站前检查证书和私钥路径，或允许使用自签证书；生成自签证书时不使用之前填写的路径。自签订阅跳过证书验证，正式使用建议配置可信证书。JSON 模式仍可直接配置内核支持的其他证书方式。
- **流量统计双模式适配**：
  - 安装或启动时，Agent 通过 `sing-box version` 检测编译标签 `Tags:`：
    - 若包含 `with_v2ray_api`，自动启用 `experimental.v2ray_api` 并通过 HTTP/2 gRPC `StatsService/QueryStats`（`reset=true`）拉取精确的每用户（`UserTraffic`）与每入站（`InboundTraffic`）流量增量；
    - 官方 `SagerNet/sing-box` 预编译二进制默认仅包含 `with_clash_api`（不含 `with_v2ray_api`），此时 Agent 自动切换至 `experimental.clash_api`（通过 WebSocket + HTTP `/connections` 追踪各入站连接增量），避免在官方发行版下触发 `sing-box check` 失败。
- **自定义 sing-box 发行包**：节点内核卡片可填写 GitHub `owner/repository`、压缩包文件名和 SHA-256。Master 校验压缩包后经 Yamux 隧道传输。包需包含名为 `sing-box` 的可执行文件，且版本不低于 `1.12.0`；GitHub Release 未提供 `digest` 时需手动填写 64 位 SHA-256。官方版通过连接快照粗略统计入站流量，短连接和采样间关闭的连接可能漏计，无法按用户统计或执行流量配额。
- **节点级 sing-box 配置**：侧边栏的 **sing-box 路由** 独立管理 `endpoints`、`outbounds`、`route`、`dns` 和 `rule_set`。规则集在编辑器中单独填写，保存时合并进 `route.rule_set`。默认路由识别并拒绝 BT 流量和私有目标 IP，其他流量交给 `direct`。WARP WireGuard endpoint、链式出站、远程 SRS URL 等由 sing-box 原生配置支持。保存后 Agent 使用该节点当前内核执行 `sing-box check`，校验成功再应用。

---

## 证书管理与 ACME

**复用 Cloudflare 凭据并快速解析**

1. 在「证书管理 → Cloudflare 凭据」为每组 API Token 命名，只授予目标区域 Zone Read、DNS Edit 权限。凭据保存在 Master 的 `acme/cloudflare-credentials.json`（明文、权限 `0600`，包含在 ACME 备份中，请加密备份）。管理接口只返回 ID 和名称，不向节点下发 Token。更新 Token 会影响引用它的所有证书下次续期；仍有关联记录（包括签发失败）时不可删除。旧版及手动填写的 Token 仍按证书独立使用，不自动导入共享库。
2. 在「申请证书」选择 DNS-01 和凭据，填写一个非泛域名，选择下发节点，再在「快速解析」选一个启用的下发节点，核对并勾选节点上报的公网 IPv4、IPv6 或两者。若地址已变化，刷新后重选。留空时仅进行 TXT 验证，仍支持泛域名和多域名。
3. 提交后先创建 DNS-only A / AAAA（TTL 120 秒），再进行 DNS-01 签发和下发。相同记录复用，所选类型地址冲突、同名 CNAME 或代理记录会阻止操作，不修改未选类型。**staging 也会修改真实 DNS**；双栈部分成功、签发失败或删除证书均不回滚地址记录。请在 Cloudflare 核对后重试；仅签发失败可在原证书上点「续期」，仅下发失败可重新「下发」。续期不再写入 A / AAAA，节点换 IP 后需手动更新。

管理 API（`admin`）：`GET/POST /api/cloudflare-credentials` 列出或保存，`PUT/DELETE /api/cloudflare-credentials/{id}` 替换或删除，写入字段为 `name`、`token`。`POST /api/certificates` 的 DNS-01 请求二选一提交 `cloudflareCredentialId` 或 `cloudflareToken`；按需同时提供 `dnsNodeId` 和 `dnsAddresses`（所选 IP 字符串数组）。

- **集中申请与下发（域名 & 双栈公网 IP）**：侧边栏 **证书管理** 支持 Let’s Encrypt 生产与 staging 环境；DNS-01 通过 Cloudflare API Token 创建 TXT 记录，支持通配符域名。HTTP-01 要求公网 80 端口可达并由反向代理将 `/.well-known/acme-challenge/` 转发至 Master，现已支持普通域名以及 **公网 IPv4 / IPv6 双栈短期 IP 证书**（自动使用 RFC 8738 IP identifier 与 IP SAN CSR，拒绝私网与回环 IP）。主控一键安装脚本 `install-master.sh` 的 IP 证书模式同样支持自动探测并同时签发 IPv4 + IPv6 双栈证书（`--listen-v4 --listen-v6`）。
- **自动续期**：Master 每 6 小时检查证书：域名证书在到期前 30 天开始续期，短期 IP 证书（约 6 天有效）在到期前 48 小时自动续期并在 24 小时内临期告警。手动输入的 DNS Token 与 ACME 账户密钥、证书私钥保存在数据库目录下的 `acme/<certificate-id>/`，以仅所有者可读写的文件保存；SQLite 只存共享凭据 ID、域名/IP、状态、过期时间、节点和下发路径等元数据。备份/迁移 Master 时须一并保留该 `acme/` 目录。Cloudflare Token 需要 Zone Read 与 DNS Edit 权限。
- **Yamux 下发与入站引用**：证书和私钥经现有 Yamux 隧道推送到 Agent 的 `<agent dataDir>/certificates/<certificate-id>/`。Agent 原子替换证书文件、将私钥权限设为 `0600`，并重启正在运行的 Xray / sing-box。入站 TLS 表单选择已下发到当前节点的证书后，保存 `managedCertificateId`；Agent 渲染时将其解析为节点本地 `fullchain.pem` / `privkey.pem` 路径，后续自动续期无需逐个修改入站。
- **运维注意**：HTTP-01 需要反向代理保留 ACME challenge 路径，且续期验证时 Master 需公网可达。删除证书会删除 Master 上的私钥与记录，但不会主动删除节点文件，避免破坏仍引用它的入站；节点文件可在确认无入站引用后人工清理。ACME 申请与续期会受 CA 速率限制，首次配置建议先使用 staging 验证 DNS/反代链路。

---

## 运维增强与安全加固

### 公开状态页

在「设置 → 公开状态页」选择节点，逐一填写对外别名并排序（支持上移/下移），设置标题、卡片 / 列表布局和跟随系统 / 浅色 / 深色主题。开启前请确认标题与别名不含内部信息。默认关闭（404）；开启后无需登录即可访问主控根路径 `/status` 或 `/status?lang=en`，不带面板安全路径，不由独立订阅监听端口提供。反代需单独转发此路径；与面板或订阅前缀冲突时已有路径优先，不能启用公开页。

- 页面提供总体运行状态横幅（全部正常 / 部分异常 / 全部离线 / 空态）、在线节点分段条与在线率汇总、UTC 数据快照时间、分段中英切换与手动刷新按钮；每分钟自动刷新（含纯 CSS 进度条并尊重 `prefers-reduced-motion`），按来源 IP 限流，每分钟至多 60 次。使用内联 SVG 状态图标与独立浅色 / 深色令牌（`CSP` 限制仅允许内联样式与 `data:` 图标），不引入外部资源或管理 API 请求。
- 服务端只渲染所选启用节点的公开别名与实时隧道连接状态，可分别勾选公开 CPU、内存、磁盘占用百分比（以阈值着色进度条及总体均值展示，仅当隧道在线且最近 90 秒有上报时展示；离线或指标未就绪时显示占位说明）。不发布节点 ID、内部名称、IP、原始错误或资产信息。禁用节点会隐藏，重新启用会恢复；删除最后一个选中节点会自动关闭状态页。
- 管理接口 `GET/PUT /api/settings/public-status` 仅限管理员。保存字段为 `enabled`、`title`、`layout`（`cards/list`）、`theme`（`system/light/dark`）、`cpu/memory/disk` 布尔开关和 `nodes`（按展示顺序的 `{nodeId, alias}`，最多 100 个，别名不重复）。设置随数据库备份和恢复，迁移后请复核公开范围。

### 服务器资产与月流量

- 在「节点 → 节点详情 → 编辑资产」维护地区、服务商、最多 16 个标签、三字母币种和每期费用、付款周期（月 / 季 / 半年 / 年 / 一次性）。节点卡片显示地区、服务商和标签，可按这些信息搜索。续费日期单独指定，按 UTC 日历日判断，提前 0–90 天提醒，留空关闭。付款周期仅作记录，**不会自动扣费或顺延续费日**，付款后请手动更新日期。
- **月流量**按 UTC 自然月统计 Agent 主机网卡累计发送、接收的增量（可能包含虚拟网卡），不是入站或客户端计费流量。可设置双向合计、仅上行或仅下行的 GiB 额度，0 不限。首次升级上报、跨月、重新注册、检测到重启或计数回退时建立新基线，不回填缺失用量；断线跨月或采样缺失可能少计。多 Agent 同机可能重复统计，账单以服务商为准。**仅提醒，不限速、不停机**。
- 概览按续费日和月用量 80% / 100% 列出待办，停用节点仍可产生账单提醒。外部推送默认关闭。在「设置 → 告警与 Bot」启用服务器续费、月流量事件及所需通道。主控启动时及每 15 分钟检查；临期与到期分别提醒，月流量按当前达到的最高档提醒，成功后按月份、方向、额度和档位记录去重标记。通道失败下轮重试，多通道部分失败可能重复送达。
- `GET /api/node-assets`（`readonly` 及以上）返回资产和当月用量，`PUT /api/nodes/{id}/asset`（`admin`）整体替换配置：`region`、`provider`、`tags`、`currency`、`costCents`（币种单位的百分之一）、`cycle`（空、`once/monthly/quarterly/semiannual/yearly`）、`renewalDate`（YYYY-MM-DD）、`remindDays`、`monthlyBytes`、`direction`（`both/upload/download`）。资产随节点备份和删除，不在公开状态页、`monitor` 节点响应或 WebSocket 节点快照中返回。

### 节点性能历史

节点详情提供 CPU、内存、磁盘使用率和网卡上下行速率（字节/秒）曲线。主控每分钟从启用、隧道在线且最近 90 秒内有上报的节点采样，按 UTC 小时保存总值与样本数。24 小时 / 7 天 / 30 天视图分别按 1 小时 / 6 小时 / 1 天展示采样加权平均，含当前未结束的时段。缺失数据留空；内存或磁盘总量未知时单独排除对应样本，不以 0 补齐。网卡速率不是入站计费流量。

`GET /api/nodes/{id}/performance?range=24h|7d|30d` 需要 `monitor` 或更高权限。节点详情内的保留策略对所有节点生效，管理员通过 `PUT /api/settings/performance` 设置 `retentionDays`（1–365，默认 90）。缩短后查询立即受限，后台每 6 小时清理旧记录，清理后延长策略不会恢复已删除的数据。流量与在线率仍独立保留 90 天。性能历史随数据库备份，删除节点时一并清理。

### 概览运维待办

概览每 30 秒刷新一次当前问题，支持手动刷新、按类型筛选和分页。紧急项排在前面，点击条目可进入节点详情或按 ID 筛选的客户端、证书列表。待办根据当前数据计算，问题解决后自动消失，不代表告警发送历史。

- **节点与内核**：只统计启用节点。曾上报的节点隧道离线且距最后上报达到离线冷静期才列出；仅在线节点显示 `error` 内核，不把正常停机或待配置当作异常。
- **客户端**：启用账号已用流量达到 80% 或 7 天内到期时提示；额度用尽或已到期时即使已停用也保留，以免遗漏自动停用的账号。不限流量、永不过期的对应指标不告警。
- **证书**：签发或续期失败优先显示异常；普通证书提前 7 天、短期 IP 证书提前 24 小时提示。`GET /api/overview/tasks` 仅限登录管理员或 `readonly` / `admin` Token；不对 `monitor` 或匿名请求开放，不返回客户端密钥、原始错误或证书材料。

### 流量周期自动重置与历史趋势统计

- **自动重置周期**：客户端支持配置 `trafficReset`（`never` / `daily` / `weekly` / `monthly`）与 `trafficResetDay`（每周 `1–7` 或每月 `1–31`，超出当月天数时自动钳位至月末）。后台循环每分钟检查到期周期边界（UTC 00:00），自动将已用上/下行与 80%/100% 告警标记清零，并标记关联节点待对账。手动清零和周期重置都只解除流量限制；续期只解除到期限制。调高配额或延长有效期时也会重新检查限制。
- **停用原因**：`enable` 是实际启停状态。停用时返回只读 `disableReason`：`manual`（手动）、`unknown`（旧数据原因未知）、`ldap`、`expired` 或 `quota`。编辑时「允许启用」表示管理员许可，不代表已解除自动限制。API 更新省略 `enable` 保留许可，传 `false` 手动停用，传 `true` 解除手动或未知原因的停用。LDAP 拒绝状态独立保存，目录重新允许不会覆盖手动停用。
- **升级与旧备份**：建议先备份。Master 启动时自动补列，不改变原启停状态；恢复旧快照时也兼容缺列。旧库无法区分手动停用和配额停用，即使已用满也不猜测。请在「客户端」筛选停用账号，核对标记为「原因未知」的记录，按需开启「允许启用」并保存。
- **时序聚合与清理**：Agent 上报的节点/客户端流量增量按 UTC 小时写入 `traffic_stats`，节点在线心跳每分钟采样写入 `node_uptime_stats`；系统每 6 小时自动清理 90 天前的历史聚合记录与日志。`GET /api/overview/analytics?range=24h|7d|30d` 返回趋势序列、平均在线率及 Top 节点/客户端排行。

#### 客户端流量统计

- **入口**：「客户端 → 已用流量 / 配额」或「更多操作 → 流量统计」。打开抽屉时才加载数据；切换范围或点击刷新获取新快照。悬停或键盘聚焦柱形可查看上下行，点击后定位并高亮对应明细。表格按最新时段在前显示。
- **统计口径**：与概览页对齐为 UTC 时间。24 小时显示 24 个小时段，7 天显示 28 个 6 小时时段，30 天显示 30 个自然日；均包含当前尚未结束的时段，不是精确到分钟的滚动窗口。缺少增量的时段补零，只统计实际采集到的客户端流量，不将节点总流量分摊给客户端。无记录不一定代表未使用，例如 Tsubasa 不提供用户级流量。
- **配额与历史**：顶部为客户端当前累计计数及剩余额度，下面是所选时段的历史合计。手动或周期重置不删除历史。图中虚线和表格「重置」标记指最近一次重置所在的时段，不拆分该时段内的流量。已导入的历史计数不反推小时增量。
- **接口**：`GET /api/clients/{id}/traffic?range=24h|7d|30d`（管理员会话、`admin` 或 `readonly` 令牌）。省略范围默认 `24h`；无效范围返回 400，客户端不存在返回 404。`asOf` 为快照时间，`stepMs` 为时段长度，`series[].timestamp` 为 UTC 时段起点（均为毫秒）。`series[].up/down` 和 `totalUp/totalDown` 以字节计；`usedBytes`、`quotaBytes`（0 为不限）、`lastTrafficResetAt`（0 为暂无记录）独立描述配额。主控启动时自动建立按实体和时间查询的索引 `idx_traffic_entity_time`。

### 数据备份、恢复与 3x-ui 迁移

恢复会保留快照中的节点、Host 规则和 API Token 启停状态、REALITY 自动切换开关以及操作日志的成功/失败标记。旧版快照可以缺少后来新增的表；读取已有表的数据出错时，会在替换当前数据前终止恢复。

- **在线快照导出与恢复**：`POST /api/backup/export` 使用 SQLite `VACUUM INTO` 生成一致性数据库快照，连同 `<dataDir>/acme/` 证书密钥目录打包为 `.tar.gz`；若传入加密口令则使用 PBKDF2-HMAC-SHA256 + AES-256-GCM 封装为 `.mcui.bak`。`POST /api/backup/restore` 校验归档安全性后在事务内原子恢复数据表并同步 `acme/` 目录，同时递增 `SessionEpoch`、重载内存会话 HMAC 密钥、断开既有 Agent 隧道重连并标记节点待对账。`POST /api/backup/export`、`POST /api/backup/restore` 与 `PUT /api/backup/settings` 均要求交互式登录会话（禁止 API Token 调用）。
- **远程定时备份**：支持在「系统设置 → 备份与迁移」配置按日/按周自动上传至 S3 兼容对象存储（原生 AWS SigV4）、WebDAV 或 Telegram Bot 文档，并支持手动立即触发（`POST /api/backup/run`）。
- **3x-ui 一键迁移**：`POST /api/migration/3x-ui` 接收 `x-ui.db` 与目标 `nodeId` / `coreType`，自动导入 VLESS、VMess、Trojan、Shadowsocks 入站与客户端（合并 `client_traffics` 历史用量并建立多对多绑定），端口冲突或不支持协议将跳过并在导入报告中列出。

### 告警通知与 Telegram Bot 运维

- **统一通知通道**：支持同时启用 Telegram Bot、Webhook（可选 `X-MCUI-Signature: sha256=...` HMAC 签名）与 SMTP Email（支持 STARTTLS 及 465 端口隐式 TLS），按事件类型开关节点离线/恢复、内核异常退出、客户端 80%/100% 流量、ACME 证书临期/续期失败与异常/新 IP 登录提醒。
- **节点离线冷静期（`nodeOfflineGraceSec`）**：支持在「系统设置 → 告警与 Bot」配置节点离线告警冷静期（默认 `60` 秒，有效范围 `0–3600` 秒，`0` 表示断连立即告警）。节点隧道断开后仅当在该冷静期内持续处于离线状态才会触发离线告警并记录告警状态；若冷静期内重新上线则自动取消告警且不发送恢复通知，避免短时网络抖动产生误报（面板 WebSocket 实时在线状态仍即时更新）。
- **Telegram Bot 交互命令**：在「系统设置 → 告警与 Bot」开启「交互命令」后，群组指令须同时满足通知 Chat ID 与运维授权用户 ID（`telegramAllowedUserIds`）白名单（未配置授权用户 ID 时仅允许已授权私聊），方可执行 `/status`、`/traffic [email]`、`/restart <节点> <内核>`、`/renew <email> <天数>`、`/sub <email>`，并写入 `audit_logs`。

### 安全加固、面板安全路径与独立订阅

- **2FA（TOTP）、Scoped API Token、OpenAPI 与 LDAP 同步**：
  - 支持 RFC 6238 TOTP 两步验证（`POST /api/auth/totp/{setup,enable,disable}`）、时间步防重放校验、8 组一次性恢复码、`mcui-master -reset-totp-user <username>` CLI 应急重置与 `audit_logs` 审计日志（启停 2FA 时自动递增 `SessionEpoch`）。
  - **分作用域 API Token**（`/api/tokens`）：支持创建 `admin`（完整运维权限，不含改密、2FA 与备份导出/恢复/设置）、`readonly`（只读脱敏资源与日志，自动剥离私钥、客户端密码/UUID/SubID 等凭据且不可读取 `/api/clients/{id}/links`）与 `monitor`（仅概览与节点遥测）三种作用域的 `mcui_...` Bearer Token（仅保存 SHA-256 哈希，支持有效期、启停与最近调用追踪）。
  - **OpenAPI 3.0 规范**（`GET /api/openapi.json`）：设置页内置可搜索的接口速查表与一键 cURL 复制。
  - **LDAP / LDAPS 目录同步**（`/api/settings/ldap*`）：内置纯 Go RFC 4511 LDAPv3 客户端（支持明文、LDAPS 与 StartTLS 及完整 RFC 4515 过滤表达式），支持测试连接预览、手动立即同步与按周期自动建号/启停并绑定默认入站。
  - **客户端 `FlowOverride`**：客户端绑定一个或多个 VLESS 入站时，可在编辑弹窗内按入站独立设置流控覆盖（继承默认 / 强制禁用 `none` / `xtls-rprx-vision` / `xtls-rprx-vision-udp443`）。选回「跟随默认流控」可清除该入站的覆盖，其他入站不受影响。
  - **配额精度**：编辑框按 1 GB = 1,073,741,824 字节换算，不把已有配额截为两位小数。只修改备注不会把小额配额改成不限量；输入 0 表示不限量。
  - **中英双语界面与订阅页**：面板顶栏与系统设置支持一键切换简体中文 / English，订阅 HTML 状态页与 `?format=info` 支持 `?lang=zh|en` 或 `Accept-Language` 自动切换。
- **子路径部署**：面板入口 HTML 由主控按安全路径改写，懒加载的 JavaScript 和 CSS 预加载地址相对于所属模块解析。反代请完整保留前缀（例如 `/demo/assets/`），无需单独开放根路径 `/assets/`。若旧版在 `/demo/routing` 或 `/demo/settings?tab=audit` 白屏，请升级至 v1.5.3 或更高版本，清除 CDN 缓存的旧入口和资源 404 后强制刷新。`/status` 是独立公开页，不依赖面板静态文件。
- **自定义面板安全路径（Base Path）**：可通过 `-base-path` / `MCUI_BASE_PATH` 或设置页配置（如 `/panel-9a3f`）；启用后仅该前缀下提供管理界面与管理 API，根路径 `/` 返回 404，同时保持 Agent 隧道、安装脚本、ACME challenge 与订阅路径可用。
- **自定义订阅子路径（Sub Path）与独立订阅监听**：订阅路由默认为 `/sub/{subId}`，可通过 `-sub-path` / `MCUI_SUB_PATH` 或「系统设置 → 安全与订阅」调整子路径（如 `/feed/v1`，禁止与 `/api`、`/dl`、`/assets` 及 `panelBasePath` 冲突；未配置启动参数锁定前修改即刻生效，旧子路径返回 404）。无论面板是否设置 `panelBasePath`，也无论是否启用独立订阅域名（`subBaseUrl`）或独立订阅监听端口（`-sub-addr` / `MCUI_SUB_ADDR`，可选 `-sub-tls-cert` / `-sub-tls-key`），订阅服务均统一使用已配置的订阅子路径；配合 SubID 一键重置（`POST /api/clients/{id}/reset-sub-id`）、每分钟访问限流与订阅访问日志（`GET /api/clients/{id}/sub-logs`）防止订阅链接泄露与面板入口暴露。

---

### Mieru (mita) 协议参数

- **核心特性与监听方式**：使用 `mita` 运行，支持 `TCP`、`UDP` 与端口范围（`portRange`，例如 `10000-10010`），监听所有网络接口。
- **实例级共享作用域**：同节点所有 Mieru 入站共用同一个服务端进程、全局参数与用户集合；绑定任一启用 Mieru 入站的客户端，可通过该节点的所有 Mieru 端口连接。客户端 `Email` 对应 Mieru 用户名，`Password` 对应 Mieru 密码。
- **Profile 预设（参考 [NoBrand-OneClick v3.2.6](https://github.com/ike-sh/NoBrand-OneClick/releases/tag/v3.2.6)）**：
  - `IPLC / 专线性能`（`iplc`）：TCP、MTU 1400、关闭服务端流量模式。
  - `普通公网`（`balanced`）：TCP、MTU 1400、启用保守 `trafficPattern`（`NONCE_TYPE_PRINTABLE` 长度 4–8，UDP 全包启用，最大尾填充 128）。
  - `强化伪装`（`stealth`）：TCP、MTU 1400、启用 `tcpFragment`（`maxSleepMs: 8`）与更大填充/随机 nonce（nonce 长度 6–12，最大中间填充 64，最大尾填充 255）。
  - `高级自定义`（`custom`）：当修改传输协议（如改为 UDP）、MTU（有效范围 `1280–1400`）、客户端多路复用、握手模式或流量模式 JSON 后，Profile 自动转为自定义。
  - 三种预设默认均采用 `TCP`、`MTU 1400`、`MULTIPLEXING_OFF`、`HANDSHAKE_NO_WAIT` 与关闭低熵。同节点新增 Mieru 入站时默认沿用该节点已有入站的预设；服务端 `trafficPattern`、`mtu`、`loggingLevel`、`dns` 等实例级配置在同节点各入站间需保持一致（存在冲突时会拒绝渲染配置）。
  - **版本要求**：启用服务端 `trafficPattern` 需要 `mita >= 3.28.0`。
- **分享链接与流量模式编码**：
  - Mieru 分享链接采用 `mierus://` 格式，包含用户名、密码、端口或端口范围、传输协议，以及客户端侧的 `multiplexing`、`handshake-mode` 与客户端 `traffic-pattern` 参数。
  - 客户端流量模式需在表单高级配置「客户端流量模式」中填写 `mieru export traffic-pattern` 输出的编码；服务端 `trafficPattern` 与客户端编码相互独立，不会自动转换。
  - `trafficPattern` 结构详情见 [Mieru 官方文档](https://github.com/enfein/mieru/blob/main/docs/traffic-pattern.md)。
- **流量统计限制与快照机制**：
  - `mita get metrics` 提供每用户累计上传和下载字节数。Mita 可从系统级 `/var/lib/mita/metrics.pb` 恢复累计值，因此进程重启不等于计数清零。Agent 在内核目录原子保存 `metrics-snapshot.json`，升级、重启或重新应用配置启动 Mita 时保留快照，并丢弃旧进程尚未返回的采样结果。
  - 启动后首次采样按快照逐用户计算增量。没有快照或快照中没有该用户时，只建立基线，不补记历史累计值。后续采样中新增的用户从零计量；某次采样缺少已知用户时保留其基线。
  - 上传和下载独立计算。某方向计数回退（例如 Mita 恢复的存档落后于 Agent 快照）时，该方向本次记零，后续从当前值继续计量。首次建立基线或回退时可能少计该采样间隔内的流量。修复不会自动冲销旧版本已写入的客户端、入站及小时统计；校正历史数据前应先备份数据库，并区分同一账号在其他节点的用量。
  - 只修改入站标签时，Agent 会更新流量归属并原子替换 `inbound-tags.json`，不重启 Mita。Mita 仅提供用户级计数，多个入站的合计流量仍归到第一个非空标签。
  - MCUI 按客户端 `Email` 汇总该用户在不同节点的流量；由于 Mieru 上游不按监听端口拆分用户计数，MCUI 不展示 Mieru 入站的独立分端口流量。

---

### Tsubasa 多用户隧道

1. **安装**：先更新 Master 和节点 Agent，再从节点内核插槽安装 [Tsubasa](https://github.com/AFK-in-RL/tsubasa/releases)（Linux amd64/arm64，支持 `v1.0.0-rc.3` 起的 RC、正式版及 `v300.04`、`v310.29` 等「代号.构建号」版本）。**310 系列使用协议 v2，与 rc.3、300.x、301.01 不互通，需同步升级客户端和服务端。** Agent 校验官方归档的 SHA-256，只提取 `tsubasa-tun` 并执行 `-version`。内核按需独立下载，不随 MCUI 分发；上游使用 [PolyForm Noncommercial](https://github.com/AFK-in-RL/tsubasa/blob/main/LICENSE)。
2. **准备节点**：需要 `/dev/net/tun`、网络管理权限和 `ip`。默认开启的网关模式会配置 IPv4 转发与 NAT，需要 `sysctl` 和 `iptables` 或 `nft`，正常停止时由内核回收。选用与节点、容器和客户端局域网不重叠的私有网段，并放行监听的 UDP 端口。
3. **创建入站**：选择 Tsubasa，填写监听地址及起始端口（如 `15300`）。每节点最多一个 Tsubasa 入站，包括已禁用的入站。管理的是 `tsubasa-tun -mode server`，不是向固定上游转发的 `tsubasa-server` 或中继。表单对应的 `settings` 示例：

   ```json
   {
     "tunAddr": "10.9.0.1/24",
     "portEnd": 15307,
     "gateway": true,
     "streams": true,
     "maxRate": "",
     "fec": true,
     "harq": true,
     "obfs": true
   }
   ```

   `portEnd` 默认为 `0`（单端口）；示例监听 `15300–15307`，最多连续 64 个 UDP 端口。`tunAddr` 是服务端主机地址，整个子网必须属于 RFC 1918。`streams` 允许 Yamabiko 使用 TCP 流；`maxRate` 是所有客户端下载流共享的线路速率（如 `100M`、`1.5G`），不是每用户限速，也不限制按包转发的流量。`harq` 仅在 `fec` 开启时生效。
   **版本切换**：新增或编辑时，表单跟随目标节点的 `installedVersion`，而不是计划安装的版本。切换节点后，表单不提交目标版本不支持的选项；版本未知时只显示基础项。手写 JSON、克隆、迁移及内核降级会校验目标版本，不兼容时需先清除对应选项。

   | 可用版本 | 附加字段 | 含义与默认值 |
   | --- | --- | --- |
   | rc.3 及后续版本 | `reorderHold` | 等待缺失数据包的时长，如 `25ms`；留空或 `0` 使用内核默认值 `40ms`。 |
   | 300、301、310 及后续版本 | `tunAddr6` | 可选的 IPv6 ULA 主机地址，如 `fd09::1/64`（前缀 `/64` 至 `/120`）。保留 `tunAddr` 的 IPv4 配置，不要将两个地址写在同一字段。启用网关时节点还需具备 IPv6 转发和 NAT 能力。 |
   | 300 起 | `clientToClient` | 默认 `false`，开启后允许同一入站的客户端互访。rc.3 没有此开关，勿依赖旧版网关隔离客户端。 |
   | 310 起 | `reorderDepth` | 乱序缓冲包数 `0–65536`，`0` 使用内核默认值 `256`。 |
   | 310 起 | `connWindow` | 仅 `streams` 开启时可用；每客户端共享接收窗口，整数加 `K`、`M` 或 `G`，范围 `256K–1024G`，留空使用 `32M`。这是容量而非速率。 |
   | 310 起 | `control` | 布尔值，默认关闭。开启仅在 Agent 数据目录 `cores/tsubasa/control.sock` 提供本地控制 API，不监听 TCP，不接受自定义路径。接口没有独立认证，请限制目录访问。 |

4. **绑定用户**：同一入站必须使用不同密码。Master 将独立 IPv4 保存在 `ClientInbound.tunnel_ip`，客户端 API 的 `tunnelIps` 按入站 ID 返回。地址池排除网络地址、广播地址和服务端地址，最多绑定 64 人；禁用、到期不释放地址，解绑或删除才释放。修改网段会重新分配不再有效的地址，容量不足则拒绝保存。克隆并复制客户端时保留地址。
5. **客户端连接**：在「客户端 → 分享」下载 `yamabiko.toml`，用 [Yamabiko](https://github.com/AFK-in-RL/yamabiko) 导入或运行 `yamabiko -config yamabiko.toml`。订阅页也可复制完整 TOML。`tsubasa://` 和 Base64 订阅只描述节点，不能指定每个节点的 `tun-addr`、FEC 等本地设置；切换网段或绑定后应重新下载。端口范围导出起始端口，可由 Host 规则覆盖。Clash 与 sing-box 导出跳过 Tsubasa。

启用 `tunAddr6` 后，按固定 IPv4 租约在地址池中的位置分配 IPv6，排除网段首地址和服务端地址；其他用户上下线不会改变该分配。Agent 将两个地址同时写入 `peers`，Yamabiko TOML 包含双栈 `tun-addr` 和 `[route]` 下的 `ipv6 = "tunnel"`。更改地址配置后需重新下载 TOML 并使用支持双栈且协议匹配的客户端。

没有活跃用户时内核停止，旧配置不可恢复。活跃用户或配置变化会重启这个实例并短暂断开连接；配置未变化则不重启。310 的可选本地控制接口可查询 `/v1/users` 和 `/v1/flows`；`POST /v1/reload` 只会重读当前进程持有的已验证客户端快照，不会从面板获取新配置。MCUI 不对 Tsubasa 流量计费；账号到期、禁用或其他内核计量已达全局配额仍会撤销访问。

---

## 订阅中心

「订阅中心」（`/subscriptions`）用于给同一客户端分发不同的节点集合和输出格式。**方案只改变订阅输出，不是独立账号。** 各方案共用客户端凭据、流量配额、到期时间和启停状态。停用方案不会撤回已下载的凭据。需要隔离权限或配额时，请创建不同客户端。

### 从客户端授权到分享

1. 在「客户端」绑定允许访问的入站。本地只有 `ClientInbound` 决定权限。可直接选择入站，或从「订阅中心 → 分组」一次性追加当前成员，去重并保留已有选择，保存客户端后才生效。以后修改分组不会自动增加或撤销授权。
2. 从客户端列表或订阅预览点击「管理订阅方案」（`/subscriptions?clientId=…`），或在「订阅中心 → 订阅方案」新建。只想复用授权时，勾选「跟随客户端全部授权入站」，无需另建分组。需要子集时，关闭跟随，选择单节点（按入站）或有序分组。还可附加已保存的远程订阅，或仅选远程来源。保存后不能换客户端。
3. 「来源与授权」内可直接新建并选中分组或远程订阅（最多 8 个远程来源）。**新建的来源单独保存**，放弃方案草稿不会删除它们。分组显示与当前客户端授权的交集；顶部计数是筛选和格式转换前的本地候选数，不等于最终可用节点数。新方案切换已选客户端会清空单节点、远程选择和默认开关。「分流与模板」配置输出格式和 Clash 分流；「筛选与改名」调整节点名称和顺序。关闭有改动的编辑抽屉时会提示确认。
4. 点击「预览草稿」检查效果，不会保存或启用方案。配置了 Clash 分流或覆写的方案优先预览 Clash，先展示「分流规则」，展开可查看策略组与规则集地址。「完整输出」显示实际配置，「复制完整输出」复制的是整个配置而非当前选项卡。「节点检查」支持按名称、协议和入站 ID 搜索或只看未输出项。预览仍检查客户端状态。**方案预览可能包含真实凭据**，不要公开截图、输出或完整响应。模板编辑器的样例预览则只用虚构数据。
5. 启用方案可点「保存并分享」，也可保存后从列表点「分享」。配置了 Clash 分流或覆写时默认选中 Clash / Mihomo，否则默认自动识别。可切换格式后复制地址或扫描二维码。方案地址为 `/sub/p/{shareId}`，原客户端地址为 `/sub/{subId}`。两者都支持自定义 `subPath`、独立订阅监听、`GET` / `HEAD` 和格式参数。方案状态页、`info` 与 `Profile-Web-Page-Url` 不泄露原地址。

**默认方案可选。** 未指定时，客户端原地址和预览仍显示全部有效授权入站。设为默认后，原地址和预览使用该方案，包括远程节点、改名、模板和覆写。一个客户端只能有一个默认方案，选择新默认会替换旧默认，不删除旧方案。停用默认方案时原地址不输出节点，不自动扩大范围。删除默认方案前需先取消默认或指定其他方案；**取消默认会恢复全部授权入站**。

`shareId` 由方案 ID 和使用该方案随机密钥对当前客户端 SubID 计算的 HMAC-SHA256 组成，不携带原 SubID。持有地址即可读取订阅，请像密码一样保管。停用或删除方案后该地址返回 404，重新启用同一方案会恢复原地址。重置客户端 SubID 会同时轮换所有方案地址，请重新分发。订阅访问日志的方案标识记录为 `profile`，不写入完整分享码。

### 输出顺序与筛选

- 按 `groupIds` 和组内顺序、方案的单独 `inboundIds`、跟随模式下其余已授权入站的顺序取本地候选，始终与客户端授权取交集。重复入站只用第一次出现的位置和地区，筛掉后也不补回。无交集不回退。最后按 `remoteIds` 和上游顺序追加远程节点。
- `options.include` / `exclude` 按不区分大小写的子串匹配本地节点名或入站备注、远程来源名或节点名。`protocols`、`regions` 是多选数组，空数组不限。地区来自分组的两位大写地区码（如 `JP`），指定地区后无地区的条目（含远程）不输出。`sort` 支持 `group`（默认来源顺序）、`name`、`protocol` 或 `region`，同值保留原顺序。
- 本地 Host 规则展开后，对显示名按顺序执行 `options.renameRules`，例如 `[{"pattern":"^Tokyo-","replacement":"JP-"},{"pattern":"-demo$","replacement":""}]`；第二条使用第一条的结果，替换支持 `$1` 等捕获引用。若替换后为空则保留上一步名称。旧 `renamePattern` / `renameReplacement` 仍有效且先执行。总计最多 32 条，模式与替换分别不超过 256 / 128 字节。最后应用 `prefix`、`suffix`、`addFlag` 和去重标识。改名不修改连接参数。

### 远程订阅

在「远程订阅」保存名称和公网 HTTPS 地址。创建、编辑、手动刷新时由主控拉取；订阅请求只读本地快照，不访问上游。禁止 URL 用户信息、片段、重定向及非公网连接，超时 12 秒，上限 2 MiB、2000 个节点。成功用本次识别的节点替换快照，**不支持的项会跳过**；失败或没有可用节点则保留上次数据。修改影响所有引用方案。

- 明文或 Base64 的 URI 列表（如 `vless://`、`vmess://`、`trojan://`、`ss://`）进入 raw / Base64；Clash YAML 只提取 `proxies` 中支持的节点字段，不导入上游规则、providers 或插件，仅进入 Clash / Mihomo。远程节点不跨格式转换，可在草稿预览核对输出。
- 只使用可信、允许再分发的来源。选中即向该客户端分享上游节点凭据，**不需要本地入站绑定**，不下发给 Agent。停用、到期或用尽本地配额会停止分发，但无法撤回已下载的上游凭据或计量上游流量。源地址和节点凭据存于数据库与快照，请保护或加密备份。

### Clash / Mihomo 分流

**快速开始**：在「订阅中心 → 订阅方案」按客户端、启用状态、是否默认或已配置分流筛选。已有方案直接点「配置分流」或当前预设名；新建方案先选好客户端和来源，再切到「分流与模板」。在「分流预设」选 **ACL4SSR 精简版**，点「预览草稿」查看 `proxy-groups`、`rule-providers` 和 `rules`，然后「保存并分享」，用 Clash / Mihomo 地址更新客户端，使用规则模式。原客户端地址只有在设为默认方案时才会跟随。分流与输出模板独立，只影响 Clash / Mihomo，不修改节点授权、服务端路由或其他格式。

| 预设（`options.clashRouting.preset`） | 规则顺序（先匹配先生效） |
| --- | --- |
| 不使用预设（空串或省略） | 保持原有 `MATCH,主策略组`；可单独添加远程规则集或 YAML |
| 绕过局域网和中国大陆 `bypass` | 本地及常见内网网段直连 → GEOSITE cn 直连 → GEOIP CN 直连 → 主策略组 |
| ACL4SSR 精简版 `acl-lite` | 内网直连 → ProxyLite 走主策略组 → ChinaDomain 和 GEOIP CN 直连 → 主策略组 |
| ACL4SSR 标准版 `acl-standard` | 内网直连 → UnBan 直连、BanAD 拦截 → OpenAi、YouTube、Netflix、Telegram、Microsoft、Apple 独立策略组 → ProxyGFWlist 走主策略组 → ChinaDomain 和 GEOIP CN 直连 → 主策略组 |

这两套 ACL4SSR 预设是 MCUI 对 [ACL4SSR 规则文件](https://github.com/ACL4SSR/ACL4SSR/tree/master/Clash/Providers) 的组合，不是导入整份 `.ini`。标准版可以分别关闭广告过滤和各服务组；独立服务组默认跟随主组，可在客户端切换。GEOIP / GEOSITE 需要客户端具备相应地理数据。建议使用新版 Mihomo，老版 Clash 不一定支持这些规则、MRS 或节点协议。

- **地区测速组**：只统计本次实际输出的节点。先取第一个命中分组的两位地区码，缺失时按最终名称识别 HK、TW、JP、SG、US、KR 的常见标记。按地区生成 `Region JP` 等测速组，在主组和服务组中可选。
- **自定义策略组**：最多 16 个，选择手动或测速，按两位大写地区码和最终名称 Go 正则（最多 256 字节）同时筛选，留空不限。空组仅含 `REJECT`，不自动扩大范围。组名以字母或数字开头，最多 64 个字母、数字、空格、点、下划线或连字符；避免内置名、服务名和重名。遇到节点或模板组重名，生成的附加组自动加序号，规则目标同步改写。
- **远程规则集**：不是「远程订阅」。按显示顺序在预设前匹配，每个规则集自动生成一条 `RULE-SET`。目标为 `Proxy`（跟随实际主组）、`Auto`、`DIRECT`、`REJECT`、自定义组或已启用的服务组。最多 16 个；标识为 1–64 个英文字母、数字、下划线、点或连字符，不以点、连字符或 `ACL-` 开头。`classical`、`domain`、`ipcidr` 支持 `yaml` 和 `text`；后两者还支持 `mrs`。请按上游实际文件选择，不能直接使用订阅链接或 subconverter 配置。
- **下载与隐私**：由客户端按 `interval` 更新，默认 86400 秒，可设置 3600–604800 秒，单个规则集为 0 或省略时继承。只支持不带账号、端口、查询或片段的 HTTPS 域名和简单路径（最多 512 字符）。**地址以明文下发，下载方会连接上游**，仅用可信的公开规则，不要填私密链接。主控不访问或校验上游内容；预览成功不代表客户端可下载或解析规则。客户端需能访问相应域名，包括 `raw.githubusercontent.com`。

管理接口示例（方案 `options` 的一部分；旧方案可省略 `clashRouting`）：

```json
{
  "clashRouting": {
    "preset": "acl-standard", "regionGroups": true, "interval": 86400,
    "disabled": ["BanAD", "Apple"],
    "groups": [{"name":"Japan","type":"url-test","region":"JP","filter":""}],
    "providers": [{"name":"MySet","url":"https://example.org/rules.yaml","behavior":"classical","format":"yaml","target":"Japan","interval":0}]
  }
}
```

### Clash / Mihomo 自定义覆写

在「高级覆写」填写单个 YAML 映射（`options.clashOverride`，最多 16 KiB）。通常无需填写。例：让指定网站优先直连，同时保留分流预设：

```yaml
ipv6: true
tcp-concurrent: true
dns:
  enable: true
  nameserver: [1.1.1.1, https://dns.example.org/dns-query]
  enhanced-mode: fake-ip
  fake-ip-filter: ['*.lan', '+.local', '+.ntp.org']
sniffer:
  enable: true
  parse-pure-ip: true
  sniff:
    TLS: {ports: [443, 8443]}
    HTTP: {ports: [80]}
    QUIC: {ports: [443]}
prepend-rules:
  - DOMAIN-SUFFIX,example.org,DIRECT
```

- 顺序为 **`prepend-rules` → 自定义远程规则集 → 预设 → MATCH**。如果使用 `rules`，则完全替换这四部分，只保留被引用的规则集定义，建议最后写 `MATCH,Proxy`。两个字段不能同时使用。设置 `mode: global` 或 `mode: direct` 不会按规则分流。
- 支持 DOMAIN、DOMAIN-SUFFIX、DOMAIN-KEYWORD、IP-CIDR、IP-CIDR6、SRC-PORT、DST-PORT、NETWORK、GEOIP、GEOSITE、RULE-SET；MATCH 仅可出现在替换列表末尾。`RULE-SET` 只允许引用上方已配置的标识或预设已启用的 `ACL-文件名`（不含扩展名），如 `RULE-SET,MySet,Japan`。策略名称请对照预览，`Proxy` 自动对应模板主组。
- 可选 `sniffer`：`enable`、`parse-pure-ip`、`force-dns-mapping` 和 `override-destination` 只接受布尔值。`sniff` 仅支持 `TLS`、`HTTP`、`QUIC`，每种协议仅允许 `ports` 非空整数列表（1–65535）。由支持此功能的 Mihomo 客户端执行，不保证所有连接都能识别域名。
- 可选 `dns.fake-ip-filter`：1–256 个 ASCII 域名（单标签最长 63 字符，域名最长 253 字符），允许 `*.` 或 `+.` 前缀；通配符请加引号。不接受 IP、规则集或正则表达式。仅在采用 fake-ip 的客户端上用于排除指定域名。
- 允许 `mode`、`log-level`、`ipv6`、`unified-delay`、`tcp-concurrent`、`mixed-port`、`port`、`socks-port`、`hosts`（域名映射到 IP）、`dns`（开关、增强模式、fake-ip-range、解析器列表等）。拒绝未知项、锚点、别名、重复键、脚本、控制器以及直接在 YAML 中写 providers、代理或策略组。`allow-lan` 固定为 false。

### 模板与管理接口

模板只作用于所选格式。未选模板（`templateId: 0`）或请求其他格式时使用内置设置。可在编辑器中恢复默认值：Clash 为 `Proxy` / `7890` / `300` 秒，sing-box 为 `proxy` / `2080` / `180` 秒，默认测速地址均为 `https://www.gstatic.com/generate_204`。测速由导入配置的客户端发起，不是主控请求。

下列接口前缀为 `/api/subscriptions`，只允许管理员会话或 `admin` 令牌。四类资源均支持集合 `GET` 列表、`POST` 新建和 `/{id}` 上的 `PUT` 全量更新、`DELETE` 删除。写操作记入审计日志。

| 路径 | 字段或用途 |
| --- | --- |
| `/groups` | `name`（唯一）、`region`（可空）、`inboundIds`（有序、非空、不重复） |
| `/profiles` | `name`（同一客户端内唯一）、`clientId`、`enabled`、`isDefault`、`followClient`、`groupIds`、`inboundIds`、`remoteIds`（最多 8 个）、`options`、`templateId`；三个 ID 数组分别有序、不重复，必须至少有一个来源或启用跟随。响应含 `shareId`，不返回签名密钥 |
| `/remotes` | `name`（唯一）、`url`（编辑留空保留原地址）；响应只含 `id`、`name`、`count`、`updatedAt`（Unix 毫秒） |
| `POST /remotes/{id}/refresh` | 手动刷新远程快照，返回元数据 |
| `/templates` | `name`（唯一）、`format`（`clash` 或 `singbox`）、`groupName`（不可用保留名）、`mixedPort`（1–65535）、`testUrl`（HTTPS 域名和可选简单路径，最多 512 字节）、`intervalSeconds`（30–1800） |
| `POST /preview?format=raw` | 请求体为方案草稿，返回 `obj.preview` 和 `obj.output`；支持 `raw`（默认）、`clash`、`singbox`、`surge`、`loon`、`qx` |
| `POST /templates/preview` | 请求体为模板设置，返回样例配置 `obj.content` |

仍被方案引用的分组、远程订阅和模板不能删除，已引用模板不能切换格式（409），停用的方案也算引用。删除客户端会删除其方案；删除入站或节点会从分组和单独选择中移除相关入站，最后一个成员被删除后保留空组或空方案，不回退到全部授权。快照包含分组、模板、远程源及缓存、方案和密钥；恢复缺少相关表的旧快照会清空对应数据，避免误配到恢复后的客户端。

## 订阅格式与 Clash 兼容

### 查看客户端的订阅预览

1. 在「客户端」列表点击二维码图标。弹窗默认生成自动识别客户端的订阅地址；选择通用链接（`raw` 明文 URI 列表）、Clash / Mihomo、sing-box 或 Surge、Loon、Quantumult X 节点列表后，二维码与复制地址同步切换。开启重名后缀会重新生成预览和单节点内容。
2. 弹窗默认打开「单节点分享」，仅列出可复制链接或配置的条目。仅有 Clash YAML 时直接显示配置。Tsubasa 首次连接请下载 `yamabiko.toml`。若没有可单独分享的内容，但有预览记录（例如仅支持 sing-box 聚合订阅），则自动显示「格式对比」。
3. 「格式对比」按通用链接 / Clash / sing-box 和 Surge / Loon / Quantumult X 两组展示输出数和最终名称，选择列表格式可切换至第二组。搜索节点名、协议、入站 ID，或只看未输出项。自动模式筛出第一组中任一格式有遗漏的条目；指定格式时仅筛该格式的遗漏。筛选不修改订阅地址、客户端授权或输出总数。预览是已保存配置的快照，修改配置后点击刷新。

**统计口径**：一个启用的 Host 规则含多个地址时逐地址计数；辅助出站不重复计数。停用的入站、停用或缺失的节点、地址缺失、无效 Host 规则也会列出原因。勾选表示格式生成器产出了内容，不代表网络连通或特定客户端版本可用。预览不模拟手工追加的 `skip` / `exclude`。

**管理接口**：`GET /api/clients/{id}/links?preview=1`（仅管理员，可加 `&node_suffix=1`）。`obj.preview.status` 为 `active`、`disabled`、`expired` 或 `exhausted`；非活跃客户端没有条目。`rows[]` 包含 `inboundId`、`name`、`nodeName`、`protocol` 和 `raw` / `clash` / `singbox` / `surge` / `loon` / `qx` 结果。结果为 `included`、`excluded`（Host 规则排除）、`unsupported`（当前配置无法生成）、`inbound_disabled`、`node_unavailable`、`missing_address` 或 `invalid_host_rule`。默认管理响应和公开订阅均不包含预览字段。该管理接口仍含分享凭据，不要公开或记录完整响应。

### 订阅请求与格式选择

- **聚合订阅端点**：`GET /sub/{subId}`（或自定义子路径 `<subPath>/{subId}`，同时支持 `HEAD`）
  - 默认返回 Base64 编码的多节点 URI 列表（含 `vless://`、`vmess://`、`trojan://`、`ss://`、`hysteria2://`、`tuic://`、`anytls://`、`naive+https://`、`mierus://`、`tsubasa://`）；附加参数支持：
    - `?format=raw`：未编码的明文逐行 URI 列表；
    - `?format=clash`（或 `mihomo`）：完整 Clash / Mihomo YAML 配置文件（自动跳过不兼容节点）；
    - `?format=singbox`（或 `sing-box`）：`sing-box >= 1.12.0` 客户端 JSON 模板（含 `selector`、`urltest`、节点出站与基础分流规则）；
    - `?format=surge`、`?format=loon`、`?format=qx`（Quantumult X）：仅显式选择时返回逐行纯文本节点列表，不含策略组和规则。支持常规 TCP + TLS Trojan、单用户 TCP Shadowsocks（AES-128/256-GCM、ChaCha20-IETF-Poly1305）和密码认证的明文 TCP SOCKS5。跳过多用户 Shadowsocks、SS 2022、插件、ShadowTLS、非标准传输、特殊 TLS 选项（如 ALPN 或指纹）以及无法安全表示的凭据。可在 Host 规则中按格式排除；
    - `?format=info`：返回账号状态、已用/剩余流量、到期时间与可用节点清单 JSON；
    - `?html=1` / `?view=html` / `?format=html`：返回自包含的浏览器订阅状态网页；
    - `?skip=tuic,anytls`（或 `?exclude=...`）：在 Clash、sing-box 和三种显式节点列表中按协议名过滤，不改变原始 URI 列表。
  - 未提供 `format` 参数时会根据请求头自动协商响应格式：
    - 优先识别 `User-Agent`：Clash、Mihomo、FlClash、Clash Verge、Stash、NekoBox 等返回 Clash YAML；sing-box、Hiddify、SFM/SFA/SFI/SFT、Karing 返回 sing-box JSON；v2rayN/NG、Shadowrocket、Quantumult、Surge、Loon、Happ 等返回 Base64 URI 订阅；
    - 当请求头包含 `Accept: text/html`（典型浏览器直接打开订阅链接）且非代理客户端 UA 时，返回自包含的订阅状态网页（展示剩余流量、已用/总配额、到期时间、重置策略、各类订阅复制与客户端一键导入按钮及可用节点列表，在 `-sub-addr` 独立端口与 `panelBasePath` 下均独立可用）；
    - 当 `Accept` 显式指定 `application/yaml` / `text/yaml` 时返回 Clash YAML，指定 `application/json` 时返回 sing-box JSON；其余请求默认返回 Base64 URI 订阅。显式 `?format=` 参数始终优先于请求头。
  - 各入站按「默认连接 IP」使用节点公网 IPv4 或 IPv6；IPv6 的 URI 名称（`#` 后的备注）会以 `[IPv6] <节点名>` 开头。
  - 响应头包含 `Subscription-Userinfo`（`upload=...; download=...; total=...; expire=...`）、`Profile-Title`、`X-Robots-Tag: noindex, nofollow`，客户端订阅响应同时携带 `Profile-Web-Page-Url`。
  - SubID 是路径段；面板会对其进行 URL 编码，因此自定义值中的 `?`、`#` 等字符仍会作为 ID 一部分发送。
- **单节点 Clash（Mihomo）配置切换与展示**：
  - 客户端详情弹窗中单节点直连分享链接列表以**入站名称前置**展示（后跟所属节点名称与内核标签；未填写备注时回退显示协议与端口），同时路由出站的「从面板现有节点导入链式出站」弹窗也保持入站名称前置。
  - 每个节点均可切换标准分享链接与 Clash（Mihomo）`proxies` 单节点 YAML 配置，支持以下组合：
    - `Hysteria 2`（`type: hysteria2`，支持 `ports` 端口跳跃、`up`/`down` 限速、`salamander` 混淆、`sni`、`alpn: [h3]`、`skip-cert-verify`）
    - `TUIC v5`（`type: tuic`，支持 `uuid`/`password`、`congestion-controller`、`udp-relay-mode`、`reduce-rtt`、`alpn: [h3]`、`skip-cert-verify`）
    - `AnyTLS`（`type: anytls`，支持 `password`、`sni`、`client-fingerprint`、`skip-cert-verify`）
    - `VLESS`（`tcp` / `ws` / `grpc` / `httpupgrade`；支持 `tls` 与 `reality`；默认 `udp: true`）
    - `VMess`（`tcp` / `ws` / `grpc` / `httpupgrade`；支持 `tls` 与无加密；默认 `udp: true`）
    - `Trojan`（`tcp` / `ws` / `grpc` / `httpupgrade`；支持 `tls` 与 `reality`；默认 `udp: true`）
    - `Shadowsocks`（含传统 AEAD、SS 2022 与 ShadowTLS v3 `plugin: shadow-tls`；默认启用 `udp: true`）
    - `SOCKS5`（`type: socks5`，含 `username`、`password`，`udp` 与服务端能力一致）
    - `Mieru`（`type: mieru`，支持 `TCP` / `UDP` 与 `port-range`；默认启用 `udp: true`，并透传 `multiplexing`、`handshake-mode`、`traffic-pattern`）
  - VLESS + REALITY 的单节点 YAML 与 `?format=clash` 聚合订阅都会在 `reality-opts` 中设置 `support-x25519mlkem768: true`，以兼容要求 X25519MLKEM768 密钥交换的新版 Xray。客户端 Mihomo 内核需支持该选项，并使用带有相应密钥交换能力的指纹（例如 `chrome`）。
  - Xray `v26.7.11` 至 `v26.9.8` 在未设置 `minClientVer` 时会默认拒绝 Mihomo 的 `1.8.2` 客户端版本标记。上述 ML-KEM 选项不能绕过此版本限制；遇到该组合时需升级服务端或调整服务端的 `minClientVer`。
  - **以下情况不支持 Clash 配置导出**（前端按钮将禁用并提示）：
    - `NaiveProxy`（`naive`）；
    - 使用 `xhttp` 传输层；
    - 启用非 `none` 的 VLESS Encryption；
    - `VMess` 使用 `REALITY`；
    - 缺失服务端密钥的 SS 2022 入站。

---

## 主控一键安装

使用 README 中的安装命令运行交互向导，或在 `install` 后指定 GitHub Release 版本。脚本下载最新稳定版 Master 和两种架构的 Agent，使用 Release 的 `SHA256SUMS` 校验。安装需要 root 和 systemd，支持 Linux amd64 / arm64，缺少依赖时通过系统包管理器安装。

向导可设置面板端口和管理员凭据，账号与密码支持字母、数字和 `_ . @ -`，留空时随机生成。首次凭据显示在安装输出中。脚本创建 `mcui-master.service`，程序位于 `/opt/mcui`，配置位于 `/etc/mcui`，数据库位于 `/var/lib/mcui`。HTTPS 使用域名或公网 IP 自动签发时，独立的 acme.sh 数据存于 `/var/lib/mcui-acme`，由 `mcui-acme-renew.timer` 定期检查续期。续期成功后重启主控加载证书。Cloudflare Token 由 acme.sh 保存，备份时应保护该目录。

HTTP-01 使用公网 80 端口验证，要求本机 80 端口空闲。DNS-01 可使用 Cloudflare，导入已有证书时脚本复制证书文件，后续更新需同步替换 `/etc/mcui/tls` 中的文件并重启主控。选择手动反向代理时主控仅监听回环地址，代理需支持 WebSocket。

选择 **自动 Caddy 反向代理** 时，主控内部监听 `127.0.0.1:<面板端口>`（不可设为 `80` 或 `443`），由 Caddy 对外提供标准 HTTPS（`443`）并自动申请与续期证书（无需额外定时器）。脚本会先检查 80/443 端口是否被非 Caddy 进程占用；若本机已安装 Caddy 则直接复用，否则通过系统包管理器（`apt`/`dnf`/`yum`/`pacman`）自动安装。站点配置以独立片段写入 `/etc/caddy/conf.d/mcui.caddy`（若 `/etc/caddy/Caddyfile` 尚未导入 `conf.d/*.caddy` 则自动追加导入指令并备份原文件），写入前会检查域名冲突并通过 `caddy validate` 校验，校验或重载失败时自动回滚，并在 `/etc/mcui/caddy-domain` 记录绑定域名。

运行 `mcui uninstall` 时，若自动 Caddy 站点与安装记录的域名、端口及脚本生成内容一致，脚本会移除该片段、校验配置并重载正在运行的 Caddy，保留其他站点与共享导入指令。校验或重载失败会恢复片段并中止卸载。手动修改过的片段需自行处理；老版本卸载后遗留的 `mcui.caddy` 也请在重装前手动核对。

选择本机 Agent 时，脚本通过安装时的面板地址注册并安装（Caddy 模式下会短暂等待 HTTPS 证书就绪后通过 `https://<域名>` 注册），要求该地址从服务器本机也可访问。检测到已有 Agent 会保留配置。通过 `mcui` 菜单可查看服务和证书（含 Caddy 反代状态）、重启、升级及更改端口。升级前将数据库备份到 `/var/lib/mcui/mcui.db.backup`。Caddy 模式下通过 `mcui port` 修改面板内部端口会自动同步更新 `/etc/caddy/conf.d/mcui.caddy` 并重载 Caddy；手动反向代理模式下更改端口后需要同步修改现有反向代理及 Agent 的连接地址。初次安装完成后还可从面板安装代理内核。

## Agent 部署与命令行参数

### Docker Agent

[快速安装](../README.md#docker-agent)使用独立的 [`compose.agent.yaml`](../compose.agent.yaml)，不是主控的 `compose.yaml`。不重命名时，以下每条 Compose 命令均需加 `-f compose.agent.yaml`。示例按 Linux 常规 rootful Docker 编写，不要与主控共用项目目录。

- **镜像与版本**：`ghcr.io/hurried9326/mcui-agent` 与主控按相同发布标签构建。`latest` 只跟随稳定版，生产环境建议在部署目录 `.env` 固定 `MCUI_AGENT_IMAGE_TAG`。首次发布后，维护者需确认 GHCR 中新的 `mcui-agent` 包为 Public，私有包需先 `docker login ghcr.io`。
- **尚无已发布镜像时**，在节点的仓库根目录运行 `docker build --target agent -t ghcr.io/hurried9326/mcui-agent:local .`。回到部署目录，在 `.env` 设置 `MCUI_AGENT_IMAGE_TAG=local`，用 `docker compose up -d --pull never` 启动。源码升级时重新构建并执行相同启动命令，不执行 `pull`。
- **配置与持久化**：首次仅填写 `masterUrl` 和 `enrollToken`（单次有效，24 小时内使用）。面板生成的地址取自浏览器当前站点；如经反向代理，请使用节点可访问的 HTTPS 地址。面板的关闭证书校验开关会写入 `insecureTls: true`，不建议用于生产。不要将凭据放入命令行、镜像或版本库。容器必须能写入整个 `./agent-config` 目录（宿主机 root 所有，目录 `0700`，文件 `0600`），不能只挂载单个文件或只读挂载：注册成功后 Agent 通过临时文件原子替换 `/etc/mcui-agent/agent.json`，移除 `enrollToken` 并保存 `nodeToken`。`agent-data` 卷挂载到 `/var/lib/mcui-agent`，存储内核、证书、流量快照与 LKG 配置。备份或迁移时保留两者，不要让多个实例共用同一节点凭据。
- **升级与停止**：示例将根文件系统设为只读，Agent 无法替换自身，面板会跳过远程自更新。更新或回滚时切换到已发布标签，执行 `docker compose pull && docker compose up -d`。用 `docker compose logs --tail=100 agent` 查看注册及隧道状态；用 `docker compose down` 停止并保留配置和数据。`down -v` 会删除数据卷，但不会删除宿主机配置目录。
- **网络与权限**：`network_mode: host` 与宿主机共享网络和回环地址，不使用 `ports`。内核监听的地址和端口直接对宿主机生效；HTTP-01 验证也需要空闲的 `80/tcp`。主机名、磁盘等遥测可能反映容器视图。默认只保留 `NET_BIND_SERVICE`，不挂载 Docker socket。Hysteria 2 自动端口跳跃需要 `NET_ADMIN` 和可用的 nftables；Tsubasa 另需映射 `/dev/net/tun`，网关模式可能受只读 sysctl 限制。**host 网络下授予 `NET_ADMIN` 可修改宿主机网络和防火墙**，有这些需求时建议使用原生安装，不要直接开启 `privileged`。
- **多实例**：每个实例使用独立部署目录、Compose 项目名（`docker compose -p 名称`）、凭据和不重叠的端口。面板的服务名后缀只作用于安装脚本。不同容器内默认数据路径相同，即使挂载不同卷，自动端口跳跃的防火墙表名仍相同；不要让多个实例共用宿主机网络管理同名规则。

### install-agent.sh 脚本行为

Master 提供动态脚本端点 `GET /install-agent.sh` 与二进制下载端点 `GET /dl/mcui-agent-linux-{amd64|arm64}`：

```sh
# 安装（install 子命令可省略以兼容旧格式）
curl -fsSL https://面板域名/install-agent.sh | sh -s -- install --token 注册令牌

# 安装同机第二个 Agent 实例（自定义服务名须使用 mcui-agent- 前缀）
curl -fsSL https://面板域名/install-agent.sh | sh -s -- install --token 注册令牌 --service mcui-agent-node2

# 更新 Agent 二进制并重启服务（保留配置、凭证与内核数据；自定义实例需带上 --service）
curl -fsSL https://面板域名/install-agent.sh | sh -s -- update [--service mcui-agent-node2]

# 卸载 Agent（不删除 Master 面板中的节点记录；自定义实例需带上 --service）
curl -fsSL https://面板域名/install-agent.sh | sh -s -- uninstall [--service mcui-agent-node2]
```

公网部署应由 Master 直接提供可信 TLS，或由同机 HTTPS 反向代理转发到仅绑定本机或可信内网的后端。安装脚本根据 HTTPS 请求生成 `https://` 下载地址，Agent 随后使用 HTTPS/WSS 连接；不要将明文 HTTP 后端端口直接发布到公网。

> [!TIP]
> **Docker 反代与 Cloudflare Tunnel 排查**　如果 Agent 报 `enroll rejected: endpoint not found`，用 `curl -fsSL https://面板域名/install-agent.sh | grep DEFAULT_MASTER_URL` 确认地址为 `https://`。若主控未信任直连代理，将忽略 `X-Forwarded-Proto: https`，生成的 HTTP 地址经过 301 重定向时，注册请求可能由 `POST` 变成 `GET`。在安全设置中确认网关，或将代理 IP 加入 `MCUI_TRUSTED_PROXIES` 并重建主控容器。已安装的 Agent 需同步更新 `/etc/mcui-agent/agent.json` 的 `masterUrl` 并重启 `mcui-agent`。

- **最小化环境（如 Alpine Linux）**：无 `curl` 时可改用 BusyBox `wget`；脚本会自动检测缺失的 `/etc/ssl/certs/ca-certificates.crt` 并尝试通过 `apk add --no-cache ca-certificates` 安装根证书：
  ```sh
  wget -qO- https://面板域名/install-agent.sh | sh -s -- install --token 注册令牌
  ```
- **一次性注册令牌**：有效期为 24 小时。在面板重新打开节点的「操作命令」弹窗会轮换新令牌，并使此前未使用的旧令牌失效。
- **安装路径与防覆盖保护**：默认服务名为 `mcui-agent`，可通过 `--service <名称>`（或环境变量 `MCUI_AGENT_SERVICE`）指定自定义实例名；为避免与其他系统服务冲突，自定义名称必须以固定前缀 `mcui-agent-` 开头，后缀为 1–36 位小写字母、数字、`-` 或 `_`（且以字母或数字开头）。节点服务名可在「添加节点 → 高级选项」中预设，或直接在「Agent 操作命令」弹窗内配置并持久化保存（`agentService`）：未部署节点可直接切换默认/自定义并保存（不丢失当前已生成的安装令牌）；已部署节点默认只读展示，需点击「更改」解锁内联编辑。保存后「操作命令」弹窗会自动在 `install` / `update` / `uninstall` 中附加对应的 `--service` 参数：

  | 项目 | 默认（`mcui-agent`） | 自定义（`mcui-agent-<后缀>`） |
  | --- | --- | --- |
  | 二进制路径 | `/usr/local/bin/mcui-agent` | `/usr/local/bin/mcui-agent-<后缀>` |
  | 配置文件（权限 `600`） | `/etc/mcui-agent/agent.json` | `/etc/mcui-agent-<后缀>/agent.json` |
  | 数据与内核目录 | `/var/lib/mcui-agent` | `/var/lib/mcui-agent-<后缀>` |
  | `systemd` 单元 | `/etc/systemd/system/mcui-agent.service` | `/etc/systemd/system/mcui-agent-<后缀>.service` |
  | `OpenRC`（Alpine）服务 | `/etc/init.d/mcui-agent` | `/etc/init.d/mcui-agent-<后缀>` |
  | `OpenRC` 日志 | `/var/log/mcui-agent.log` | `/var/log/mcui-agent-<后缀>.log` |

  - 目标配置文件已存在时，`install` 会拒绝覆盖，需改用 `update`、先 `uninstall`，或更换不同的 `--service mcui-agent-<后缀>`。
  - 每个实例独立保存二进制文件，面板「一键更新 Agent」或 `uninstall` 仅影响对应实例，不会覆盖或误删同机其他 Agent 实例。
  - **并发安全与修改提示**：在「Agent 操作命令」弹窗（或从节点详情抽屉的「Agent 服务名 → 更改」进入）修改服务名仅调用 `PATCH /api/nodes/{id}/agent-service` 更新 `agent_service` 字段并携带 `expectedAgentService` 进行原子比对（冲突时返回 `409 Conflict` 与最新节点状态，防止多用户并发覆盖），同时不重命名节点服务器上已经安装的服务；「编辑节点」仅管理节点名称、连接地址和备注，按变更字段局部提交 `PUT /api/nodes/{id}`，不会覆盖服务名或未编辑字段。
- **一机多 Agent 宿主机资源注意事项**：
  - **Hysteria 2 端口跳跃规则隔离**：默认数据目录（`/var/lib/mcui-agent`）继续使用 nftables 表 `inet mcui_hysteria_hop` 与 iptables/ip6tables 链 `MCUI_HYSTERIA_HOP`；其他数据目录会自动按路径哈希派生独立表/链名（如 `mcui_hysteria_hop_<hash>` / `MCUI_HYSTERIA_HOP_<HASH>`），多实例启停或同步不会互相清空规则。
  - **端口与网络栈**：同机多 Agent 需自行规划互不重叠的代理入站端口与 Hysteria 2 `hopPorts` 范围；ACME HTTP-01 校验仅临时监听 `:80`，多个实例无法同时占用 `:80`（端口被占用时会安全降级返回 `Listening: false`）；运行多个 `tsubasa-tun` 实例时需避开重叠端口与 TUN 网段，并注意停止时 `SIGTERM` 会回滚宿主机 `ip_forward` 与网关 NAT 规则。
- **无服务管理器环境**：在容器等既无 `systemd` 也无 `OpenRC` 的环境中，脚本仍会下载二进制并生成 `/etc/<服务名>/agent.json`，需自行托管启动与重启：
  ```sh
  /usr/local/bin/mcui-agent -config /etc/mcui-agent/agent.json
  ```

### 关闭证书校验作用域

节点「操作命令」弹窗顶部的 **「关闭证书校验（insecure）」** 默认关闭。开启后，弹窗中的三条 `curl` 命令都会附加 `-k`（拉取 `install-agent.sh` 脚本时跳过 TLS 校验），且 `install` 与 `update` 命令会额外附加 `--insecure`（若手动改用 `wget` 拉取脚本，则需自行加上 `--no-check-certificate`）。具体作用范围如下：

1. 拉取 `install-agent.sh` 脚本时跳过 TLS 证书校验；
2. 执行 `install` / `update` 下载 `mcui-agent` 二进制时跳过校验；
3. 执行 `install` 时在 `/etc/mcui-agent/agent.json` 中写入 `"insecureTls": true`，使 Agent 后续连接 Master 时跳过 TLS 校验。

> [!NOTE]
> `update` 会保留节点已有的 `agent.json` 连接配置，不会修改此前保存的 `insecureTls` 状态。仅在确需使用自签名等无法验证的证书时开启此选项。

### 二进制命令行参数

#### `mcui-master` 参数

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `-addr` | `127.0.0.1:2053` | HTTP / HTTPS 监听地址；公网部署请配置 TLS 或仅供 HTTPS 反向代理访问 |
| `-db` | `./data/mcui.db` | SQLite 数据库文件路径；其所在目录同时作为 Master 可写数据目录（存放 ACME 证书及 Agent 更新缓存 `agent-cache/`） |
| `-bin-dir` | `./bin` | 只读预置二进制目录，存放 `mcui-agent-linux-amd64` / `mcui-agent-linux-arm64`，不回退使用无架构后缀文件 |
| `-version` | `false` | 打印 Master 构建版本并退出 |
| `-tls-cert` | 空 | 可选 TLS 证书 PEM 文件路径 |
| `-tls-key` | 空 | 可选 TLS 私钥 PEM 文件路径 |
| `-trusted-proxies` | `127.0.0.1/32,::1/128`（可用 `MCUI_TRUSTED_PROXIES` 覆盖） | 允许读取 `X-Forwarded-For`、`X-Real-IP` 与 `X-Forwarded-Proto` 的反代 IP/CIDR，显式启动参数优先于环境变量。仅在明确开启时追加 Docker 自动识别的地址。 |

仅主控镜像设置 `DOCKER_CONTAINER=true`。主控启动时读取 Linux 默认 IPv4 路由，确认出口为 `veth`，并从该接口获取包含网关的实际网段。仅在此环境下，`/settings?tab=security` 和 `/api/settings/security` 提供 `dockerProxyMode`。可选 `none`（否，新装和旧版升级均默认不追加）、`gateway`（加入网关）或 `subnet`（加入网段）。只保存模式，保存后立即生效。容器重启后重新识别地址，识别失败时不追加任何地址。

信任整个网段会允许其中任意主机提供转发头，影响审计、限流与 HTTPS 判断。对于共享网络、其他接口或 IPv6 反代，建议用 `MCUI_TRUSTED_PROXIES` 指定代理 IP。如果端口映射将非代理流量也转成网关来源，请关闭自动追加并限制主控端口的访问来源。

收到 `SIGINT` 或 `SIGTERM` 后，Master 同时关闭面板和独立订阅监听，最多共等待 5 秒让正在处理的 HTTP 请求完成。已升级的 WebSocket 连接不在 HTTP 等待范围内。

`-tls-cert` 与 `-tls-key` 必须同时提供或同时省略。只提供一个参数时，Master 会在打开数据库和监听端口前退出，不会静默退回 HTTP。两者都省略时监听协议仍由 `-addr` 和前置反向代理决定。

#### `mcui-agent` 关键参数与远程一键更新

- `-version`：打印 Agent 构建版本并退出（同时用于一键自更新前的冒烟预检）。
- **单节点版本确认**：面板在 `POST /api/nodes/{id}/agent/update?targetVersion=vX.Y.Z` 中携带确认的版本。若刷新发布源后版本已变化，Master 返回 400，不创建任务或下载文件；请刷新后重新确认。旧版 API 调用不传 `targetVersion` 时仍更新到最新版本。
- **远程一键更新流程**：
  1. Master 定期查询 GitHub Release（`hurried9326/mcui`），并在「系统设置」提供 **「Agent 更新是否检测开发版」** 开关（开启后包含 `-alpha` 预发布版，关闭时仅检测稳定版；缓存 15 分钟，支持立即刷新）。
  2. 管理员在面板点击 **「更新 Agent」** 后，Master 下载目标架构的 `mcui-agent-linux-{amd64|arm64}` 二进制并校验 SHA-256（来自 GitHub Release asset `digest` 或 `SHA256SUMS`），优先缓存至数据目录（`-db` 所在目录，容器内为 `/data`）下的 `agent-cache/`（若主缓存目录不可写则自动回退至系统临时目录 `mcui-agent-cache`，不会向只读的 `-bin-dir` 写入缓存），随后通过已建立的 Yamux 反向隧道向 Agent 下发更新指令并流式分发二进制，不要求节点服务器直接访问 GitHub。
  3. Agent 接收二进制写入同目录临时文件，二次校验文件大小与 SHA-256，赋予执行权限并运行 `<tmp> -version` 冒烟预检通过后，通过 `os.Rename` 原子替换自身并优雅退出，由 `systemd`（`Restart=always`）或 `OpenRC`（`supervise-daemon`）自动拉起新版本并恢复 LKG 代理内核。
  4. 重启请求同时通知隧道和外层重连循环退出，不能仅断线重连。自管进程也需配置正常退出后自动拉起。Master 以实际收到目标版本上报为准，等待超过 6 分钟会提示超时，仍保留目标版本以接受迟到的上报。旧版首次升级如已替换文件但进程未退出，请手动重启对应服务一次。
  5. 不支持远程自更新的旧版 Agent 会在面板中引导使用「操作命令」的 `install-agent.sh update` 手动升级一次。

#### 批量更新 Agent

- 在 `/nodes/batch-update` 中确认后，管理员调用 `POST /api/nodes/agent/batch-update`，请求示例：`{"nodeIds":[1,2],"targetVersion":"v1.5.0"}`。节点 ID 不可重复。Master 按当前发布通道统一查询一次 Release；若版本已变化，拒绝整批并要求重新确认，不接受客户端指定的下载地址。
- `202` 响应的 `obj` 包含批次 `id`、`targetVersion`、已受理的节点 ID 数组 `accepted` 和按节点 ID 记录原因的 `skipped`。离线、不可自更新、无更新、平台不匹配、已在更新或不存在的节点会跳过。下发失败不会中断其他节点。
- 每批最多并发下发 5 个请求，同架构共享一次文件准备和校验。此限制针对下发请求，并不保证每次最多重启 5 个节点；需要错峰时请手动分批选择。任务由 Master 在后台执行，关闭浏览器不会取消。队列和进度保存在内存中，不跨 Master 重启恢复。
- 进度页使用节点列表和实时推送。`agentUpdateId` 区分各次尝试；`agentUpdateState=updating` 且 `agentUpdateQueued=true` 表示排队或准备文件，尚未开始 6 分钟版本上报计时。收到目标版本前不计成功。重试时仅重新提交符合条件的失败节点。

### 配置变更与节点同步状态

创建、编辑、删除或重置客户，以及创建、编辑或删除入站后，Master 会先保存数据库变更，再尝试把新配置推送到关联节点。写入 API 响应包含 `syncStatus`（`synced` 或 `pending`）和可选的 `syncErrors`；面板会明确显示保存成功但尚未生效的情况。离线节点会保留 `ConfigDirty`，重新上线后自动对账；如果在线推送失败，响应会附上节点和错误信息。

同步成功还要求 Agent 在响应中明确返回 `applied: true`。旧版 Agent 若只返回成功信封、未提供应用结果，Master 会保留待同步状态并显示错误，不会把传输成功当成配置已生效。

自定义 Xray 出站、路由或高级配置要求 Agent `v1.1.0-alpha` 或更新版本；旧版本或无法识别版本时，Master 会跳过这次不兼容下发并保持待同步，默认配置仍兼容旧 Agent。该版本门槛来自 Xray 配置字段首次加入的 `v1.1.0-alpha`。

节点未完成同步时，远端可能仍在运行旧配置。删除或禁用客户后，离线节点上的旧凭据可能继续有效，直到该节点成功收到新配置。发布与运维流程应在面板中确认相关节点不再显示“待同步”。

首次初始化数据库时支持环境变量 `MCUI_ADMIN_USER` 与 `MCUI_ADMIN_PASS`（仅当 `users` 表为空时读取；留空则分别生成 8 位用户名和 12 位密码并输出到启动日志；密码最多 72 字节，改密为 6～72 字节）。

#### `mcui-agent` 参数

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `-config` | `/etc/mcui-agent/agent.json` | Agent JSON 配置文件路径 |
| `-master` | 空 | Master 基础 URL（覆盖配置文件） |
| `-enroll-token` | 空 | 一次性注册令牌 |
| `-token` | 空 | 持久化节点令牌 |
| `-data-dir` | `/var/lib/mcui-agent` | Agent 数据与内核存储目录 |
| `-insecure` | `false` | 连接 Master 时跳过 TLS 证书校验 |

---

## 内核运行与遥测机制

### 配置校验与 LKG 安全撤回

- **Xray 预检与安全撤回**：下发新配置时，Agent 会先写入临时文件 `config.candidate.json` 并调用 `xray run -test -config` 校验；校验通过后再切换 `config.json` 并启动。启动成功后才保存新的 `config.lkg.json` 并清除阻止标记。ApplyState 任一阶段失败时，Driver 会比较当前配置和 LKG 与期望入站；如果其中包含已撤回的入站或凭据，会停止旧进程并写入持久化 `revoked` 标记，重启恢复会拒绝该 LKG，直到 Master 下发成功配置。未撤回凭据时保留原进程。空期望配置会停止 Xray 并清除配置与 LKG。新建或编辑入站时，Xray `settings` 必须是 JSON 对象；刚安装内核且尚未下发启用入站前，Xray 保持停止状态。渲染器同时拒绝保留入站标签 `mcui-api` 与重复入站标签，并校验手工证书路径位于受控目录内。
- **sing-box 预检与安全撤回**：下发新配置时，Agent 写入临时文件 `config.candidate.json` 并调用 `sing-box check -c` 静态校验；校验通过后再切换 `config.json` 并启动，启动成功后保存 `config.lkg.json` 并清除阻止标记。若渲染、预检或启动失败且旧配置/LKG 中存在已被撤回的入站、端口、密码或用户凭据，Agent 立即停止进程并写入持久化 `revoked` 标记以防止泄露旧凭据。空期望配置或无活跃用户的任意 Shadowsocks（含 SS2022、ShadowTLS 与传统 AEAD）入站会自动跳过并清理活动配置。手工证书路径与本地 `rule_set` 路径受目录白名单校验（可通过 `MCUI_ALLOWED_CERT_DIRS` / `MCUI_ALLOWED_RULESET_DIRS` 覆盖），远程 `rule_set` 强制 HTTPS 且禁止内网/回环目标，Hysteria2 `masquerade` 禁止 `file://` 与 `file` 目录暴露。
- **Mita 安全撤回机制**：当节点没有启用 Mieru 入站或所有入站均无活跃用户时，Agent 会停止 `mita`，先写入持久化撤回标记，再清除 `config.json` 与 `config.lkg.json`。删除失败会返回错误；重启时只要标记仍在，就跳过 LKG 恢复，直到新配置成功写入。候选配置失败时，`safeRollback` 会同时核对用户密码和监听端口绑定，确保回滚不会重新开放已撤回的凭据或端口。
- **无配置待启动提示（通用内核状态）**：对于已安装但尚未生成有效配置（`state === "stopped"`、`errorMsg` 为空且 `configHash` 为空或 `"empty"`）的任意内核（含 `Xray-core`、`Mieru (mita)` 及后续扩展内核如 `sing-box`），面板前端统一将其展示为 **「待配置」**，并在内核插槽卡片提示缺少启用入站（或 Mieru 缺少活跃客户端）、提供「去添加入站」快捷入口，同时禁用手动「启动 / 重启」按钮，避免在无配置时触发无效启动。
- **重启失败**：Xray、sing-box 和 Mita 在停止旧进程后无法重新启动时，会上报错误状态及原因。修复配置后可以再次启动，不会把已退出的进程当成仍在运行。
- **启动即恢复**：`mcui-agent` 启动后会优先基于本地 LKG 配置立即拉起已有内核，确保节点重启时代理流量无需等待 Master 上线即可恢复。Xray 同时恢复本地 API 端口与配置哈希，端口被占用时重新分配并更新配置。

### 管理 API 与客户到期

- 管理写请求使用 Go 标准库跨源防护；携带请求体的 API 写请求要求 `application/json`，请求体上限为 2 MiB。浏览器 `/api/ws` 连接只允许相同 Host 的 Origin，受总连接数上限（128）、每客户端有界发送队列与心跳保活保护。管理面板 HTML 响应附带按请求随机生成的 CSP Nonce，HTTPS 响应附带 HSTS，独立订阅服务同样附带 `X-Frame-Options: DENY`，并对 `panelBasePath` 执行严格字符白名单校验与 HTML 转义。
- **内嵌 Favicon 与静态图标**：`frontend/public/` 提供简洁几何 `M` 标识的 `favicon.svg`、`favicon.ico`（16×16 / 32×32）与 `apple-touch-icon.png`（180×180），随前端构建产物输出至 `internal/master/dist/` 并通过 `embed.FS` 内嵌进 `mcui-master`；静态图标响应设置 `Cache-Control: public, max-age=86400` 与内容哈希 `ETag`（支持 `If-None-Match` 返回 `304`），启用 `panelBasePath` 时由 `spaHandler` 自动重写图标 `href`，避免浏览器请求 `/favicon.ico` 落入 SPA HTML 回退。浏览器订阅状态页（`internal/master/sub/page.go`）使用同一图标的内联 `data:image/svg+xml` Favicon；主面板 `<meta name="theme-color">` 随明暗模式与视觉风格自动同步。
- **静态资源压缩与首屏加载优化**：`spaHandler` 对嵌入的静态文本资源（`assets/*.js`、`assets/*.css`、`assets/*.svg`、`favicon.svg`，≥512 字节且无 `Range` 请求头时）在首次访问时以 `gzip.BestCompression` 压缩并缓存于进程内存（携带 `Vary: Accept-Encoding` 与内容哈希 `ETag`），按 `Accept-Encoding`（含 `q=0` 拒绝语义）返回；`index.html` 维持按请求注入 CSP Nonce 且不做 gzip 压缩。前端通过 `manualChunks` 仅拆分无循环依赖的基础库（`react-vendor`、`query-vendor`、`dayjs-vendor`、`qrcode-vendor`），保留 Ant Design 重组件（如 `Table`）与图标的按需拆分；`LoginView`、Xray/sing-box 路由编辑器及设置页二级面板均改为按需懒加载，入口启动时与 `/api/auth/me` 并行预取当前路由 chunk（侧边栏悬停/聚焦时预取对应页面），React Query 设置 `staleTime: 2500ms`，并在 WebSocket 已连接时将 `['nodes']` 后台轮询周期放宽至 30 秒。
- **侧栏导航**：桌面侧栏固定在视口左侧，滚动概览等长页面时保持可见。「系统设置」独立固定在侧栏或移动端导航抽屉底部，屏幕高度不足时可单独滚动上方菜单。
- **前端导航与交互约定**：系统设置和订阅中心（`/subscriptions`）的当前页签通过 `?tab=` 同步至 URL，节点与客户端列表筛选条件（`q` / `status`）同步至 URL 便于刷新保留与分享；宽表（概览节点矩阵、入站、客户端、证书）操作列右侧固定；客户端列表仅外露高频操作（复制订阅、二维码/链接、编辑），低频与破坏性操作（访问日志、重置 SubID、重置流量、删除）收进「更多」下拉菜单并使用确认弹窗；移动端顶栏保留精简 WebSocket 在线状态点，图标按钮补充 `aria-label`，CSS 尊重 `prefers-reduced-motion`。
- 对外集成（LDAP、SMTP、Webhook、S3、WebDAV、Telegram）默认启用 SSRF 防护，在拨号阶段拦截回环、Link-Local（含云元数据地址）与未授权私网地址并禁用 HTTP 自动重定向（内网集成场景可通过 `MCUI_ALLOW_PRIVATE_INTEGRATIONS=1` 或 `MCUI_INTEGRATION_ALLOW_CIDRS` 显式放行）；修改连接目标或降低 TLS 安全等级时禁止复用已保存的掩码密钥；Telegram Bot Token 强制格式校验并对所有错误与日志中的 `/bot<TOKEN>/` 执行脱敏。
- 登录按可信客户端来源 IP 与 `(IP + 用户名)` 分别限制每分钟最多 10 次失败尝试（登录成功立即清零对应计数，反代场景下需确保主控信任直连代理并由代理传入真实客户端 IP）。不存在的用户名同样执行 bcrypt 比对。
- REST 内核安装只接受官方版本选择（严格校验语义版本号格式，拒绝路径穿越字符），并拒绝外部覆盖 `archiveUrl` 或 `sha256`；`sing-box` 自定义仓库默认仅限 `hurried9326/singbox_v2ray_api` 与 `SagerNet/sing-box`，第三方仓库须在 `MCUI_ALLOWED_CUSTOM_REPOS` 白名单中显式启用并绑定 `customSha256`。所有内核安装均强制 HTTPS 与 SHA-256 校验，Xray `extractZip` 仅解压白名单普通文件并校验条目数与累计解压大小上限，Agent RPC 端点均受 `MaxBytesReader` 与端口跳跃区间合并上限保护，Agent 探测接口默认阻止内网/元数据目标并限制并发。
- **内核版本目录**：Master 请求所选安装源的 GitHub Releases 第一页，只展示符合条件的稳定版本；sing-box 还要求版本 `>= v1.12.0`。列表响应上限为 32 MiB，成功结果在内存中缓存 15 分钟；普通查询在缓存过期且上游获取失败时使用上次成功的列表，手动刷新直接报告失败。重启 Master 后缓存清空。

- **订阅重名入站**：客户端订阅详情可选择给重名入站添加节点名后缀。对应订阅地址带 `node_suffix=1`，各订阅格式均支持；名称仍冲突时追加入站 ID，确保配置中的名称唯一。
- 登出时服务端同步递增 `SessionEpoch` 吊销当前会话；订阅端点（`<subPath>/{subId}`）与 `/install-agent.sh` 响应均禁止缓存。
- 客户到期每 10 秒扫描一次，停用到期客户并标记关联节点待同步，无需依赖客户流量上报。管理员停止内核后，普通遥测不会将其自动启动；后续配置变更或节点重连仍按期望配置对账。
- 安装脚本响应禁止缓存，Host 必须为合法主机名/IP 与可选端口。`--master` 仅接受 HTTP(S) 源地址（不含路径、查询或凭据），注册令牌须为 40 位十六进制，避免写入非法 JSON。

### 节点遥测与 CPU 指数平滑

- **CPU 平滑采样**：Agent 每 4 秒向 Master 上报系统指标；对于 CPU 采集，仅处理间隔至少 **3 秒** 的有效采样，并按 **12 秒时间常数**做指数平滑（`1 - exp(-dt / 12)`）。首次采集用于建立基线，第二次有效采样后才开始显示使用率。概览页与节点页展示同一上报值，Agent 重启后会重新建立基线。
- **公网 IP 探测**：Agent 通过 `https://api4.ipify.org` 与 `https://api6.ipify.org` 探测节点公网 IPv4 / IPv6 并缓存 **10 分钟**。

---

## 开发构建与真实内核测试

### 版本注入与镜像构建

- Master 使用 `-version` 输出构建版本，Agent 会向 Master 上报自身构建版本：GitHub Release 与 GHCR 镜像自动注入对应的发布标签，未注入版本的本地构建显示 `dev`。
- Go 工具链镜像固定为 Go `1.26.12`，与 `go.mod` 的最低版本保持一致。更新补丁版本时应一并更新 `go.mod` 和 `Dockerfile`。
- Master 运行时镜像通过 [`docker-entrypoint.sh`](../docker-entrypoint.sh) 启动：以 `root` 启动时检查 `/data` 属主并在需要时自动 `chown -R 10001:10001 /data`，再通过 `su-exec 10001:10001` 降权运行 `mcui-master`；若显式以非 `root` 用户启动则跳过权限修正直接执行。
- 本地构建 Docker 镜像时，可通过 `--build-arg` 指定 Master / Agent 版本或 Go 工具链版本：

```bash
docker build --build-arg GO_VERSION=1.26.12 --build-arg AGENT_VERSION=vX.Y.Z -t mcui:local .
```

日常 CI 覆盖 `master` 推送和 PR；发布工作流复用同一检查，先构建真实前端资源，再运行 `go vet`、`go test -race`、`govulncheck` 和工作流校验，CI 缺失前端资源时 SPA 测试会直接失败。双架构二进制完成后构建并推送镜像，镜像发布成功后才创建 GitHub Release；校验不再由两个独立工作流重复执行。第三方 Action 固定提交 SHA，pnpm 固定为 `10.34.9`。默认 `runtime` 目标构建 Master 镜像，包含 amd64/arm64 两份 Agent 供脚本安装；`agent` 目标仅构建本平台的 Agent，不依赖前端或 Master，`make build VERSION=vX.Y.Z` 同样生成双架构 Agent。容器发布覆盖 `linux/amd64` 和 `linux/arm64`，并在 Buildx 前配置 QEMU 以执行目标架构 runtime 阶段中的 `apk` 安装步骤。发布标签支持 `vX.Y.Z`、`-alpha`、`-beta` 和 `-rc[.N]`；所有预发布标签都会标为预发布且不会更新 `latest`。

> [!IMPORTANT]
> 更新或重建 Master 镜像不会自动升级已经部署在各节点机器上的 Agent；原生安装可执行 `install-agent.sh update`，容器请按 [Docker Agent](#docker-agent) 说明更换镜像。

### 真实内核集成测试

全量单元测试 `make test`（`go test -race ./...`）默认会跳过依赖真实代理二进制的测试。如需在本地运行真实内核回归测试，请按需设置以下环境变量：

1. **真实 Xray 驱动测试**（需保证 `xray` 同目录下存在 `geoip.dat`）：

   ```bash
   MCUI_TEST_XRAY_BINARY=/path/to/xray go test ./internal/agent/core/xray -run TestApplyStateWithRealXray -v
   ```

2. **真实 sing-box 驱动测试**（需提供 `sing-box >= 1.12.0` 二进制）：

   ```bash
   MCUI_TEST_SINGBOX_BINARY=/path/to/sing-box go test ./internal/agent/core/singbox -run TestApplyStateWithRealSingbox -v
   ```

3. **真实 Mita 驱动测试**（可在 Linux 执行，测试会短暂监听一个空闲端口）：

   ```bash
   MCUI_TEST_MITA_BINARY=/path/to/mita go test ./internal/agent/core/mita -run TestApplyStateWithRealMita -v

   # 同时提供客户端 mieru 二进制时，将额外通过 curl 请求外网验证真实代理转发与用户流量统计
   MCUI_TEST_MITA_BINARY=/path/to/mita MCUI_TEST_MIERU_BINARY=/path/to/mieru go test ./internal/agent/core/mita -run TestApplyStateWithRealMita -v
   ```

4. **真实 Tsubasa 驱动测试**（Linux root，TUN 可用）：准备对应架构的官方归档，导出 `MCUI_TEST_TSUBASA_VERSION` 为完整标签（默认 `v1.0.0-rc.3`，也可用 `v300.04`、`v310.29`），`MCUI_TEST_TSUBASA_ARCHIVE` 为绝对路径、`MCUI_TEST_TSUBASA_SHA256` 为发布页的 64 位十六进制校验值。使用独立网络命名空间，不开启网关，验证安装、双端口监听、LKG 恢复及用户撤回。300 起测试双栈和互访配置；310 起另测乱序深度、连接窗口和本地控制接口重载：

   ```bash
   go test -c -o /tmp/mcui-tsubasa.test ./internal/agent/core/tsubasa
   unshare -n sh -c 'ip link set lo up && /tmp/mcui-tsubasa.test -test.run TestRealTsubasa -test.v'
   ```
