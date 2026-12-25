<div align="center">
  <img src="frontend/public/favicon.svg" width="84" height="84" alt="MCUI Logo" />
  <h1>MCUI</h1>
  <p><strong>轻量化分布式多节点网络与内核编排管理面板</strong><br />Master + Zero-Port Agent 架构 · 纯 Go 静态双二进制 · 按需安装内核插槽</p>
  <p>
    <a href="https://github.com/hurried9326/mcui/releases"><img src="https://img.shields.io/github/v/release/hurried9326/mcui?style=flat-square&color=2563eb" alt="Release" /></a>
    <a href="https://github.com/hurried9326/mcui/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/hurried9326/mcui/ci.yml?branch=master&style=flat-square&label=CI" alt="CI" /></a>
    <img src="https://img.shields.io/github/go-mod/go-version/hurried9326/mcui?style=flat-square&color=0284c7" alt="Go Version" />
    <img src="https://img.shields.io/badge/platform-linux%20amd64%20%7C%20arm64-0ea5e9?style=flat-square" alt="Platform" />
    <a href="LICENSE"><img src="https://img.shields.io/github/license/hurried9326/mcui?style=flat-square&color=475569" alt="License" /></a>
  </p>
  <p>
    <strong>简体中文</strong> · <a href="README_EN.md">English</a>
  </p>
  <p>
    <a href="#核心特性">核心特性</a> ·
    <a href="#一键安装主控">一键安装</a> ·
    <a href="#docker-compose-部署">Docker Master</a> ·
    <a href="#docker-agent">Docker Agent</a> ·
    <a href="#快速上手">快速上手</a> ·
    <a href="#源码构建与测试">源码构建</a> ·
    <a href="#相关文档">相关文档</a> ·
    <a href="#免责声明">免责声明</a>
  </p>
</div>

---

## 架构概览

MCUI 将控制面与执行面彻底解耦：节点只需主动向主控建立一条出站加密隧道，**无需开放任何额外的管理监听端口**；第三方网络内核不随 Agent 预装，而是由管理员按节点插槽（Core Slots）自行选择安装，并自动校验 SHA-256 与冒烟测试。

```mermaid
flowchart LR
    U["浏览器 / 订阅客户端 / Telegram"] -->|"HTTPS / WebSocket"| M

    subgraph Master["控制面"]
        M["mcui-master"]
        DB["SQLite + ACME 证书"]
        M --- DB
    end

    subgraph Node["被控节点 (零监听端口)"]
        A["mcui-agent"]
        C1["Xray-core"]
        C2["sing-box"]
        C3["Mieru (mita)"]
        C4["Tsubasa (tsubasa-tun)"]
        A --> C1
        A --> C2
        A --> C3
        A --> C4
    end

    A -->|"出站 WS + Yamux 反向隧道"| M
```

> 同一台主机支持通过 `--service mcui-agent-<后缀>` 运行多个相互隔离的 Agent 实例。

## 核心特性

| 能力模块 | 核心亮点 |
| --- | --- |
| **双静态单二进制** | 纯 Go 编译（`CGO_ENABLED=0`），仅 `mcui-master`（内嵌前端 SPA + 管理 API + 聚合订阅）与 `mcui-agent`（无状态执行面），不依赖宿主机 glibc。 |
| **Agent 零监听端口** | Agent 通过出站 WebSocket 主动连接 Master 并建立 `Yamux` 双向多路复用隧道，适用于 NAT 与严格防火墙等受限网络环境。 |
| **按需安装 Core** | 节点裸装 Agent 不内置任何第三方网络内核；由管理员按需选择插槽下发、校验 SHA-256 并冒烟测试。 |
| **全局客户端与聚合订阅** | 客户端定义一次即可跨节点、跨内核绑定，统一管理配额、到期与周期重置。点击「已用流量 / 配额」查看[客户端流量统计](docs/technical-reference.md#客户端流量统计)，支持 24 小时、7 天、30 天趋势与明细。 |
| **[订阅中心](docs/technical-reference.md#订阅中心)** | 跟随客户端授权，或组合单节点、分组和远程订阅。预览六种输出，独立分享或直接沿用客户端原链接。 |
| **可观测性与安全加固** | 时序流量趋势、备份与 `3x-ui` 迁移、多通道告警、Telegram Bot 命令、2FA、Scoped API Token、LDAP 与双栈 IP 证书。 |
| **现代双语前端** | React 19 + Ant Design 6 + TypeScript，中/英一键切换、多套主题配色、WebSocket 实时推送与首屏加载优化。 |

### 支持的内核与协议

| 内核插槽 | 协议 / 传输层 | 说明与注意事项 |
| --- | --- | --- |
| **Xray-core** | `VLESS`（`REALITY`、可选 `VLESS Encryption`、`Fallbacks`）、`Trojan`（含 `Fallbacks`）、`VMess`、`Shadowsocks`（含 `SS 2022`）、`SOCKS5`；传输层 `TCP` / `WS` / `gRPC` / `XHTTP` / `HTTPUpgrade` | 可视化支持 `Sniffing`、`Sockopt` 与 **REALITY Watch** 目标巡检及自动切备。 |
| **sing-box** (`>= 1.12.0`) | `Hysteria 2`（含 Salamander 参数与端口范围说明）、`TUIC v5`、`AnyTLS`、`VLESS`（`REALITY` / Vision）、`Shadowsocks 2022`（可选 `ShadowTLS v3`）、`Trojan`、`VMess`、`NaiveProxy`、`SOCKS5` | 默认使用 `hurried9326/singbox_v2ray_api` 发布包，也可选官方源；官方版通过连接快照粗略统计入站流量，无法按用户执行流量配额。支持节点自动生成自签证书用于快速测试。 |
| **Mieru (`mita`)** | `TCP` / `UDP` 与端口范围 | 内置多种传输性能与参数预设（含自定义模式）；存在实例级共享与流量统计限制，详见技术文档。 |
| **Tsubasa (`tsubasa-tun`)** | UDP 多用户隧道（端口范围、FEC、Streams、可选双栈） | 入站表单按已安装版本切换：rc.3 提供基础配置，300/301 增加 IPv6 和客户端互访，310 再增加乱序深度、连接窗口及本地控制接口。310 与旧版不互通，须同步升级客户端。节点需支持 TUN，每节点一个服务端、最多 64 个客户端；首次连接下载 `yamabiko.toml`。不统计用户流量，更新用户会重启该内核。 |

> [!WARNING]
> **[SOCKS5 认证入站](docs/technical-reference.md#socks5-认证入站)**（Xray / sing-box）协议本身不加密，请仅在可信网络或加密隧道中使用。

### 更多功能细节

- **路由与出站分流（Xray / sing-box）**
  - 深度对标 `3x-ui` 编排模型，按节点独立管理 Xray `outbounds`：`freedom`、`blackhole`、`VLESS`、`VMess`、`Trojan`、`Shadowsocks`、`Hysteria2`、`WireGuard`、`SOCKS`、`HTTP`、`DNS`、`Loopback` 及 `dialerProxy` 链式出站。
  - 支持单链接转 JSON / 表单、批量 Base64 订阅与面板节点导入，以及 **节点侧 TCP / HTTP 出站连通性与延迟测速**。
  - 完整支持 `RoutingBasic` 基础分流与规则启停、`Balancers` + `Observatory` / `BurstObservatory`，以及 `DNS` / `FakeDNS`。
- **全局客户端与聚合订阅**
  - 支持按入站独立设置 VLESS **`FlowOverride`** 流控覆盖，以及按日 / 周 / 月自动周期重置流量。
  - 支持 **按入站配置多条 Host 覆写规则**（支持多入口地址、独立端口、SNI、Header、Path、ALPN 及按格式过滤），入站自定义排序直通订阅输出顺序。
  - 聚合订阅默认路径为 `/sub/{subId}`，支持自定义订阅子路径（`-sub-path` / `MCUI_SUB_PATH` 或面板设置）、独立订阅域名/端口（`-sub-addr` / `MCUI_SUB_ADDR`）、浏览器直开中英双语状态页、按请求头自动判断返回格式、SubID 一键重置、访问限流与访问日志，并支持单节点标准链接与 Clash（Mihomo）YAML 配置切换。
  - **订阅中心**支持按地区、协议和名称筛选、排序、多条正则顺序改名、地区标记、Clash / Mihomo 与 sing-box 模板，以及 Clash YAML 覆写（含可选 `sniffer` 和 `dns.fake-ip-filter`，见[配置示例](docs/technical-reference.md#clash--mihomo-自定义覆写)）。分组不自动授权；在客户端编辑页可按分组批量选中入站。
  - 选择 `?format=surge`、`?format=loon` 或 `?format=qx` 可导出兼容节点列表（不含规则或策略组）。仅显式选择时生效，不改变原有自动识别。
- **运维可观测性、备份迁移与生态安全加固**
  - **[公开状态页](docs/technical-reference.md#公开状态页)**：默认关闭。在设置中指定公开节点、别名、可见指标、排序（支持上移/下移）、布局和主题；开启后通过 `/status` 访问，展示健康状态总览、在线分段条、阈值着色指标进度条与 UTC 快照时间，无外部资源依赖。
  - **[概览运维待办](docs/technical-reference.md#概览运维待办)**：按类型筛选节点离线、内核异常、客户端额度与到期、证书异常与到期，点击直达相关节点、客户端或证书。
  - **[服务器资产与月流量](docs/technical-reference.md#服务器资产与月流量)**：节点详情可管理地区、标签、服务商、费用和付款周期，配置续费提醒及主机月流量额度。支持概览待办和可选外部推送，不自动停机。
  - **[节点性能历史](docs/technical-reference.md#节点性能历史)**：在节点详情查看 CPU、内存、磁盘和网卡速率曲线，可配置全局保留天数。
  - **历史趋势与在线率**：内置轻量级 SQLite 时序聚合表，概览页展示 `24h / 7d / 30d` 流量趋势图（带 Y 轴刻度、空数据态、悬停高亮与浮动明细）、平均在线率以及 Top 节点 / Top 客户端排行（行内占比条与节点直达跳转）。
  - **证书与快速解析**：在「证书管理」保存多组 Cloudflare API Token，申请 DNS-01 时按名称选择。可勾选下发节点的公网 IPv4 / IPv6，先为单个域名创建 DNS-only A / AAAA 记录，再签发并下发。默认不改地址记录，详见[证书管理与 ACME](docs/technical-reference.md#证书管理与-acme)。
  - **备份恢复与 `3x-ui` 迁移**：一键导出/恢复 `SQLite VACUUM INTO` + `ACME` 证书快照包（支持可选 AES-256-GCM 加密），支持定时自动备份至 S3（R2 / MinIO / AWS）、WebDAV 或 Telegram，以及上传 `x-ui.db` 一键导入入站与客户端。
  - **统一告警与 Telegram Bot**：支持 Telegram Bot、Webhook（HMAC-SHA256 签名）、Email（SMTP）推送节点离线恢复（可配冷静期避免闪断误报）、内核异常退出、客户端 80% / 100% 流量、REALITY 自动切换、证书临期/续期失败与异常登录告警；可选开启 Bot 交互命令（`/status`、`/traffic`、`/restart`、`/renew`、`/sub`）。
  - **账号、接口与双栈 IP 证书**：支持 2FA（TOTP RFC 6238）、**分作用域 API Token**（`admin` / `readonly` / `monitor`）、内置 **OpenAPI 3.0 文档**（`/api/openapi.json`）、纯 Go **LDAP / LDAPS** 目录用户定时同步、操作审计日志、自定义面板安全路径（`-base-path` / `MCUI_BASE_PATH` 或设置页配置），以及 **IPv4 + IPv6 双栈公网 IP 短期证书** 自动签发与续期。
- **现代轻量前端（中 / 英双语）**
  - 基于 React 19 + Ant Design 6 + React Router + TanStack Query + TypeScript，内嵌矢量 Favicon / ICO / Apple Touch Icon 与统一品牌标识（订阅状态页同步内联图标）。
  - 性能与交互优化：静态资源 gzip 内存缓存与图标 `ETag` `304`、Vendor 分包长期缓存、路由与重面板按需懒加载、并行首屏预取与悬停预加载、WebSocket 在线时自动降低节点轮询频率。
  - 体验细节：支持浅色 / 深色 / 跟随系统、经典扁平 / 精致微立体风格与 6 种配色方案（首屏预置变量防闪色，图表/进度条/语义色及 `theme-color` 同步跟随主题）；品牌化启动态与骨架屏、WebSocket 实时推送、标准路径路由（含 `?tab=` 与筛选 URL 持久化）；全局表格防错行、单行省略与右侧固定操作列，低频/破坏性操作收进「更多」菜单；支持表单/JSON 双模式入站编排、一键启停/排序/跨节点克隆与迁移、REALITY Watch 巡检扫描、节点详情快捷编辑以及路由未保存提醒与离开确认（含侧栏跳转与 `beforeunload`）。
- **平滑遥测与故障恢复**
  - Agent 平滑上报 CPU、内存、磁盘、网络与流量增量，并维护本地 LKG（Last Known Good）配置，确保节点重启后快速恢复。

## 支持的系统与架构

| 组件 | 平台 / Init 系统 | 说明 |
| --- | --- | --- |
| **CPU 架构** | `linux/amd64` (`x86_64`)、`linux/arm64` (`aarch64`) | Master 与 Agent 均静态编译（`CGO_ENABLED=0`），不依赖宿主机 glibc。 |
| **Master 主控** | Docker / 主流 64 位 Linux | 官方多架构镜像基于 `alpine:3.22`；也可直接运行对应架构二进制。 |
| **Agent (`systemd`)** | Debian 11/12/13、Ubuntu 20.04/22.04/24.04、RHEL 系（CentOS / AlmaLinux / Rocky Linux / Fedora）、Arch Linux、openSUSE 等 | 自动托管 `mcui-agent.service`。 |
| **Agent (`OpenRC`)** | Alpine Linux | 自动托管 `/etc/init.d/mcui-agent`（兼容 BusyBox `wget`，缺失根证书时自动尝试安装 `ca-certificates`，使用 `supervise-daemon` 守护）。 |
| **[Agent（Docker）](#docker-agent)** | Linux + Docker Compose v2 | 独立镜像，使用宿主机网络。 |
| **Agent（其他环境）** | 无 `systemd` / `OpenRC` | 安装脚本仍可下载二进制并生成 `/etc/mcui-agent/agent.json`，需自行托管启动。 |

- **一机多 Agent**：可在「添加节点 → 高级选项」或「Agent 操作命令」弹窗中配置「Agent 服务名后缀」（自动添加固定前缀 `mcui-agent-` 并持久化），通过 `--service mcui-agent-<后缀>` 在同一主机隔离二进制、配置、数据目录、系统服务与 Hysteria 2 端口范围转发规则。
- **脚本安装节点依赖**：需 `root` 权限及 `curl` 或 `wget`；通过 HTTPS 连接主控、探测公网 IP 或远程下发内核时需具备可用根证书（`ca-certificates`）。

## 一键安装主控

以 `root` 在使用 `systemd` 的 Linux `amd64` 或 `arm64` 服务器运行：

```bash
curl -fsSL https://raw.githubusercontent.com/hurried9326/mcui/master/scripts/install-master.sh -o /tmp/mcui-install.sh
bash /tmp/mcui-install.sh install
```

交互向导支持自定义端口、自动签发域名或公网 IP 证书、使用已有证书、手动反向代理及 **自动 Caddy 反向代理**，并可选择同时安装本机 Agent：

| 证书 / 反代方式 | 说明 |
| --- | --- |
| **自动 Caddy 反向代理** | 若本机已有 Caddy，则复用现有实例并通过 `/etc/caddy/conf.d/mcui.caddy` 独立片段接入（写入前校验域名冲突与配置合法性，不覆盖既有站点）；未安装则通过包管理器自动安装并托管 `caddy.service`，自动申请并续期 Let's Encrypt 证书。需确保公网 `80` 和 `443` 端口未被其他程序占用。 |
| **acme.sh 自动签发** | 使用独立的 `acme.sh` 和 `systemd` 定时器续期。`HTTP-01` 要求公网 `80` 端口可达且本机空闲；Cloudflare `DNS-01` 需要拥有 Zone Read 与 DNS Edit 权限的 API Token。公网 IP 证书有效期约六天，请保持自动续期可用。 |

> 面板端口需在防火墙及云服务商安全组中放行。安装完成后运行 `mcui` 即可管理服务、升级、修改端口及检查证书。目录结构、维护方式与限制见 [技术参考文档 · 主控一键安装](docs/technical-reference.md#主控一键安装)。

## Docker Compose 部署

仓库根目录提供 **[`compose.yaml`](compose.yaml)**，使用预构建多架构镜像 `ghcr.io/hurried9326/mcui:${MCUI_IMAGE_TAG:-v1.3.0}` 并挂载持久化数据卷 `mcui-data:/data`。

> 默认镜像标签为 `v1.3.0`，可在 `.env` 中设置 `MCUI_IMAGE_TAG=latest` 或指定的发布版本（例如 `v1.5.0`）。

1. 确保宿主机已安装 Docker Engine 与 Docker Compose v2。在部署目录创建 [`compose.yaml`](compose.yaml)（或直接使用仓库根目录同名文件）。Compose 默认仅在回环地址 `127.0.0.1:2053` 发布后端 HTTP 端口，供本机 HTTPS 反向代理连接：

   ```yaml
   services:
     master:
       image: ghcr.io/hurried9326/mcui:${MCUI_IMAGE_TAG:-v1.3.0}
       pull_policy: if_not_present
       restart: unless-stopped
       ports:
         - "127.0.0.1:${MCUI_PORT:-2053}:2053"
       environment:
         MCUI_ADMIN_USER: ${MCUI_ADMIN_USER:-}
         MCUI_ADMIN_PASS: ${MCUI_ADMIN_PASS:-}
         MCUI_TRUSTED_PROXIES: ${MCUI_TRUSTED_PROXIES:-127.0.0.1/32,::1/128}
       volumes:
         - mcui-data:/data

   volumes:
     mcui-data:
   ```
2. 按需在同级目录创建 `.env`：

   ```dotenv
   MCUI_PORT=2053
   # 可选：切换镜像标签（默认 v1.3.0）
   # MCUI_IMAGE_TAG=latest
   # 可选：仅在数据库首次初始化时生效，不设置则随机生成
   # MCUI_ADMIN_USER=自定义用户名
   # MCUI_ADMIN_PASS=自定义密码
   # 通过宿主机反代（Caddy/Nginx/cloudflared）或同网段反代容器转发时，需加入受信任代理网段
   # MCUI_TRUSTED_PROXIES=127.0.0.1/32,::1/128,172.16.0.0/12
   ```

3. 拉取镜像并启动主控面板（在 `compose.yaml` 所在目录可省略 `-f compose.yaml`）：

   ```bash
   docker compose -f compose.yaml up -d
   docker compose -f compose.yaml logs -f master
   ```

4. 配置可信 HTTPS 反向代理将域名转发至 `127.0.0.1:2053`，再通过 `https://面板域名` 访问：

   ```caddyfile
   panel.example.com {
       reverse_proxy 127.0.0.1:2053
   }
   ```

   ```nginx
   location / {
       proxy_pass http://127.0.0.1:2053;
       proxy_http_version 1.1;
       proxy_set_header Host $host;
       proxy_set_header Upgrade $http_upgrade;
       proxy_set_header Connection $connection_upgrade;
       proxy_set_header X-Real-IP $remote_addr;
       proxy_set_header X-Forwarded-For $remote_addr;
       proxy_set_header X-Forwarded-Proto $scheme;
   }
   ```

> [!IMPORTANT]
> - 首次初始化若未设置管理员环境变量，将随机生成 **8 位用户名**与 **12 位密码**并仅在启动日志中输出一次（`docker compose logs master`），请及时登录修改；升级镜像不会覆盖已有账号。
> - 经宿主机反代（Caddy / Nginx / `cloudflared`）或反代容器访问时，请务必将网关 IP 或 Docker 桥接网段（如 `172.16.0.0/12`）加入 `MCUI_TRUSTED_PROXIES`。

<details>
<summary><strong>展开查看 Docker 部署注意事项与排障说明</strong></summary>

- **数据与网络**：数据库保存在 Docker 命名卷 `mcui-data` 中，重建或升级容器不会丢失数据；停止服务可执行 `docker compose -f compose.yaml down`。请确保节点服务器能通过 HTTPS 域名访问面板。
- **反向代理 / Cloudflare Tunnel 信任网段**：`compose.yaml` 默认仅信任 `MCUI_TRUSTED_PROXIES=127.0.0.1/32,::1/128`。转发流量进入容器后，主控看到的来源 IP 为 Docker 桥接网关或反代容器 IP（如 `172.17.0.1`、`172.18.0.x`）。若未将其加入受信任代理，主控会忽略 `X-Forwarded-Proto: https`，导致 `/install-agent.sh` 写入 `http://` 地址；经过 Cloudflare 等强制 HTTPS 跳转的网关时，301 重定向会把 `POST /api/agent/enroll` 转为 `GET`，引发 Agent 报错 `WARN enrollment pending err="enroll rejected: endpoint not found"`。更新 `.env` 并重启容器后，可用 `curl -fsSL https://面板域名/install-agent.sh | grep DEFAULT_MASTER_URL` 确认输出为 `https://`；已安装的 Agent 需将 `/etc/mcui-agent/agent.json` 中的 `masterUrl` 改为 `https://` 并重启 `mcui-agent`（或安装时显式传入 `--master https://面板域名`）。
- **数据目录权限**：入口脚本 [`docker-entrypoint.sh`](docker-entrypoint.sh) 会在需要时自动将 `/data` 属主修正为 `10001:10001`，再通过 `su-exec` 降权以非特权用户运行 `mcui-master`，兼容默认命名卷和宿主机目录挂载（如 `./data:/data`）。若使用不支持容器内 `chown` 的存储（如开启 `root_squash` 的 NFS）仍报无写入权限，可在 `compose.yaml` 中临时设置 `user: "0:0"` 与 `entrypoint: ["./mcui-master"]`，或预先在宿主机将目录属主设为 `10001:10001` 并以 `user: "10001:10001"` 启动。
- **自建 / Fork 发布提示**：从 Fork 仓库首次将镜像发布到 GHCR 后，需在 GitHub Packages 设置中将 `mcui` 镜像设为 **Public**，服务器方可免登录拉取。

</details>

## Docker Agent

高级用户可在 **Linux amd64 / arm64** 节点用 Docker Engine + Compose v2 单独运行 Agent，不必安装 Master 或系统服务。使用独立目录，以 `root` 操作：

```bash
mkdir -p /opt/mcui-agent && cd /opt/mcui-agent
umask 077
curl -fsSLo compose.yaml https://raw.githubusercontent.com/hurried9326/mcui/master/compose.agent.yaml
mkdir -m 700 agent-config
vi agent-config/agent.json
```

在面板「节点与内核 → 添加节点 → Agent 操作命令 → **Docker Compose 部署（高级）**」复制初始 JSON，粘贴保存。旧面板也可手动填写 `{"masterUrl":"https://panel.example.com","enrollToken":"替换为一次性安装令牌"}`。确认地址是节点可访问的主控地址，令牌取自安装命令的 `--token`，不要执行该脚本。

[Compose 文件](compose.agent.yaml) 默认使用 `ghcr.io/hurried9326/mcui-agent:latest`。**首个包含 Agent 镜像的稳定版发布前**，请在 `.env` 设置 `MCUI_AGENT_IMAGE_TAG` 为已发布的 Agent 预发布标签，或[从源码构建](docs/technical-reference.md#docker-agent)。旧版本不会补发镜像。

```bash
chmod 600 agent-config/agent.json
docker compose up -d
docker compose logs -f agent
```

- **网络**：使用宿主机网络，内核入站直接占用宿主机端口；按需放行防火墙，不用映射管理端口。默认不授权修改宿主机防火墙或访问 TUN，端口跳跃与 Tsubasa 限制见[技术参考](docs/technical-reference.md#docker-agent)。
- **升级**：注册后 `agent-config/agent.json` 会换成长期凭据，**切勿重新粘贴或分享**。保留该目录与 `agent-data` 卷，按需调整标签，运行 `docker compose pull && docker compose up -d`。不用面板一键更新或宿主机脚本。`docker compose down` 停止并移除容器，不加 `-v`。

## 快速上手

### 1. 直接运行二进制（非 Docker 方式）

使用预编译或源码编译产物启动 Master（默认仅监听 `127.0.0.1:2053`，通过本机 HTTPS 反代访问；如需 Master 直接提供 TLS，可显式传入 `-addr :2053 -tls-cert <证书路径> -tls-key <私钥路径>`；首次初始化账号密码同样输出在启动日志中）：

```bash
./bin/mcui-master -db ./data/mcui.db -bin-dir ./bin
```

### 2. 面板使用流程

登录面板后，按以下四步即可完成节点接入与订阅分发：

1. **添加节点并安装 Agent**（以下为原生安装，容器请改用 [Docker Agent](#docker-agent)）
   - 前往 **「节点与内核」**（`/nodes`）点击「添加节点」，复制弹窗命令以 `root` 身份在节点服务器执行，即可完成裸装并建立零端口反向连接。
   - **一键更新 Agent**：Master 定期检查 GitHub Release（可在 **「系统设置」** 切换是否包含 `-alpha` 开发版，并支持手动检查）。节点卡片、总览矩阵与详情抽屉出现「可更新」时点击 **「更新 Agent」** 即可通过加密隧道自动下载、校验 SHA-256 并重启升级。
   - **批量更新 Agent**：点击「批量更新」，默认勾选所有在线、支持自更新且有可用版本的节点；支持按名称搜索调整勾选（搜索不会清除已选节点），下发后可查看进度、失败原因并重试符合条件的失败节点；离开页面不会取消已受理的任务。
   - **旧版首次升级排障**：若面板一直显示更新中，请在节点执行 `journalctl -u mcui-agent -n 60`。若日志出现 `binary applied` 但仍上报旧版本，请执行 `systemctl restart mcui-agent`（自定义实例请替换服务名）。即使已超时，收到目标版本上报后也会自动清除失败提示。
   - 手动更新 / 卸载可从节点卡片「操作命令」复制命令，或通过 `/install-agent.sh` 执行 `update` / `uninstall`；主控使用自签名 TLS 证书时可开启「关闭证书校验（insecure）」。详情见 [技术参考文档 · Agent 部署与命令行参数](docs/technical-reference.md#agent-部署与命令行参数)。
   - **手机端节点详情**：点击节点卡片，顶部展示名称与在线状态，编辑、入站列表、强制同步与删除操作单独排在下方，点击顶部关闭按钮返回列表。
2. **安装网络内核**
   - 点击在线节点打开详情抽屉（`/nodes/:id`），在对应 **「内核插槽 (Core Slots)」** 选择版本安装（Tsubasa 支持 `v1.0.0-rc.3` 起的候选版与正式版，其他内核列出稳定版）。
   - 刚安装且尚未配置有效入站时，内核会处于 **「待配置」**（未启动）状态；添加并启用入站（Mieru 和 Tsubasa 还需绑定活跃客户端）后自动启动。
3. **编排入站与路由**
   - 前往 **「入站管理」**（`/inbounds`）选择目标节点与已安装内核后创建入站，支持 **可视化表单 / JSON 配置** 双模式、列表一键启停与快速重置筛选。
   - 每个入站可选择分享链接与订阅使用的默认连接 IP（IPv4 默认，或 IPv6），也可在列表启用开关旁快捷切换。
   - 密钥生成规则、SS 2022 单/多用户差异、Mieru 实例级共享限制、Clash 导出兼容范围等细节，请参阅 [技术参考文档 · 入站协议与参数](docs/technical-reference.md#入站协议与参数)；[SOCKS5](docs/technical-reference.md#socks5-认证入站) 与 [Tsubasa](docs/technical-reference.md#tsubasa-多用户隧道) 配置说明见对应小节。
   - 如需配置路由分流规则、外部出站或跨节点链式出站，前往 **「路由与出站」**（`/routing`）选择 Xray 或 sing-box，或从节点详情的对应内核插槽进入，详见 [技术参考文档 · 多内核路由与出站入口](docs/technical-reference.md#多内核路由与出站入口)。
4. **创建客户端与分发订阅**
   - 前往 **「客户端」**（`/clients`）创建账号并跨节点、跨内核绑定入站（支持一键全选 / 清空）。
   - 流量重置与续期不会解除手动停用。升级时主控自动迁移数据库；旧版已停用账号标为「原因未知」，请核对后按需打开「允许启用」。配额、到期和 LDAP 限制仍生效。
   - 一键复制聚合订阅链接（默认 `/sub/{subId}`，可在系统设置调整子路径，支持 `?format=raw` / `?format=clash` / `?format=singbox` / `?format=info`，浏览器直开可查看剩余流量、到期时间与可用节点状态页）或二维码；点击客户端的二维码图标打开[订阅预览](docs/technical-reference.md#查看客户端的订阅预览)，默认显示「单节点分享」，可复制链接、Clash YAML 或 Yamabiko TOML。切换到「格式对比」可搜索节点、查看各格式输出数和未输出原因。切换订阅格式后，二维码与复制地址同步更新。
   - **可选：按用途分发**。从客户端进入「管理订阅方案」，可跟随全部授权，也可只挑选单个入站或分组。选「设为客户端默认方案」后原链接直接使用该方案；不选则独立分享 `/sub/p/{shareId}` 或二维码。停用默认方案会使原链接不输出节点，取消默认恢复全部授权。重置 SubID 会使所有旧链接失效。
   - **可选：[Clash / Mihomo 分流](docs/technical-reference.md#clash--mihomo-分流)**。在订阅方案列表点「配置分流」，或编辑时进入「分流与模板」→ 选择「绕过局域网和中国大陆」或 ACL4SSR 精简版 / 标准版 → 预览草稿 → 保存并分享。可加地区测速组、自定义策略组和远程规则集。规则集由客户端更新，地址随配置下发，只填可信公开地址。
   - **可选：合并远程订阅**。在「订阅中心 → 远程订阅」保存公网 HTTPS 地址，回到方案选择来源。手动刷新；URI/Base64 用于通用链接，Clash `proxies` 用于 Clash/Mihomo。不跨格式转换。只添加可信且有权分发的订阅，远程节点使用上游凭据，流量不计入本地配额。
   - 桌面侧栏不随页面滚动。**「系统设置」**（`/settings`）单独固定在侧栏或手机导航菜单底部，可调整面板外观和管理员凭据。

## 源码构建与测试

```bash
# 编译内嵌前端的 Master，以及 linux/amd64、linux/arm64 两份 Agent
make build

# 指定版本号构建源码部署产物（生成 bin/mcui-master 与 bin/mcui-agent-linux-{amd64,arm64}）
make build VERSION=vX.Y.Z

# 运行全量竞态测试（含注册 -> 内核安装 -> 入站下发 -> 流量汇总 -> 订阅生成端到端测试）
make test
```

- **单独构建与测试 Agent**：`go build ./cmd/agent` 和 `go test ./internal/agent/...`。
- **镜像版本标识**：Master 与 Agent 的 `-version` 均由 GitHub Release 与 GHCR 镜像自动注入发布标签，未注入版本的本地构建上报 `dev`；手动构建 Docker 镜像可通过 `--build-arg AGENT_VERSION=vX.Y.Z` 指定。更新 Master 镜像不会自动升级节点 Agent，原生安装可在面板一键更新或通过操作命令手动更新，容器请更新 Agent 镜像。
- **真实内核回归测试与底层机制**：使用本地 `xray` / `sing-box` / `mita` / `mieru` 二进制或 Tsubasa 官方发布包运行集成测试，以及配置预检、安全撤回与遥测采样说明，请参阅 [技术参考文档 · 开发构建与真实内核测试](docs/technical-reference.md#开发构建与真实内核测试)。

## 相关文档

| 文档 | 内容说明 |
| --- | --- |
| **[技术参考文档](docs/technical-reference.md)** | 入站协议参数详解、订阅与 Clash 兼容性、Agent 安装脚本与命令行参数、内核运行与遥测机制、真实内核回归测试。 |
| **[贡献指南](CONTRIBUTING.md)** | 开发环境搭建、代码结构、前后端联调、新内核扩展指引与提交流程。 |
| **[开发路线图](docs/development-roadmap.md)** | 架构设计原则与分阶段开发规划。 |
| **[v1.0.0 审查与修复记录](docs/v1.0.0-audit-report-2026-11-29.md)** | v1.0.0 问题清单、修复范围与验证结果。 |
| **[发布前安全审查记录（2026-11-29）](docs/security-review-2026-11-29.md)** | 已发现问题、适用条件、修复建议与验证状态。 |

## 致谢

本项目在设计与实现过程中参考了以下开源项目，特此致谢：

- **[MHSanaei/3x-ui](https://github.com/MHSanaei/3x-ui)**：参考了面板交互体验、集中式客户端管理思路与前端技术栈选型。
- **[ike-sh/NoBrand-OneClick](https://github.com/ike-sh/NoBrand-OneClick)**：参考了 Mieru（`mita`）入站 Profile 预设参数与流量模式设计思路。

## 免责声明

> [!IMPORTANT]
> 下载、克隆、部署、运行或使用本项目（含源码、预编译二进制、容器镜像、脚本及相关文档）即视为您已完整阅读、理解并同意接受以下全部声明。若您不同意其中任何条款，请立即停止使用并删除相关文件。

1. **仅限学习与合规用途**：本项目为开源的自托管服务器与网络编排管理工具（默认 Agent 不内置任何第三方网络内核），仅供个人学习、研究、技术交流以及在获得明确授权前提下的内网运维与网络工程测试使用，仅限合法、合规用途。
2. **法律合规与自行负责**：使用者须自行了解并严格遵守其所在国家/地区、服务器部署地、流量经过地及目标服务所在地的所有适用法律法规与监管要求。因使用、部署、传播或配置本项目而产生的一切法律责任与后果，均由使用者自行承担。
3. **严格禁止违法与未经授权行为**：严禁将本项目用于网络攻击、漏洞利用、扫描渗透、数据窃取、非法访问、窃听劫持、绕过访问控制或安全/合规限制、发送垃圾信息、恶意转发、破坏网络秩序、侵犯他人知识产权或隐私权，以及其他任何违法、违规或未经明确授权的行为。
4. **不提供服务与无背书声明**：本项目仅提供管理面板与编排工具代码本身，不提供、不出售、不分发、不运营任何服务器、接入节点、转发线路、远程配置服务或业务内容。作者与贡献者不对任何第三方基于本项目搭建的站点、节点、订阅、修改版代码、第三方构建的二进制/镜像或其提供的服务承担任何关联、审核、控制或背书责任。
5. **按「现状」提供与无担保声明**：在适用法律允许的最大范围内，本项目按「现状（AS IS）」与「可用状态（AS AVAILABLE）」提供，不附带任何明示、默示或法定的担保，包括但不限于适销性、特定用途适用性、不侵权、安全性、稳定性、准确性、完整性、无漏洞、无错误或持续维护/更新的担保。
6. **责任豁免**：在适用法律允许的最大范围内，无论基于合同、侵权（包括过失）、严格责任或其他任何法律理论，作者及所有贡献者均不对因下载、安装、使用、误用、无法使用或依赖本项目而导致的任何直接、间接、附带、特殊、惩罚性或衍生损失承担责任——包括但不限于数据丢失或损坏、系统故障、服务中断、业务损失、利润损失、商誉受损、账号或资产封禁、费用产生、安全事件或法律纠纷，即便事先已被告知可能发生此类损失。
7. **第三方组件与外部依赖**：本项目可能涉及、对接、下载或调用第三方开源内核与外部服务（如 `Xray-core`、`sing-box`、`Mieru`、`Tsubasa`、ACME 证书机构、DNS/云服务商、Telegram、LDAP/SMTP/S3/WebDAV 等）。上述组件与服务均由各自独立主体提供与维护，遵循其各自的许可证与服务条款；本项目不对任何第三方组件或服务的合法性、安全性、可靠性或变更承担责任。
8. **配置与安全风险自担**：网络管理工具涉及系统权限、端口暴露、凭据存储、加密参数及传输安全等高风险环节（如启用未加密的 `SOCKS5` 协议、关闭 TLS 证书校验、开放管理端口、弱密码、不当网络/转发配置或未及时修复漏洞）。相关部署与安全加固责任完全由使用者自行承担。
9. **无专业建议与权利保留**：本仓库中的文档、示例配置及说明仅作技术参考，不构成任何法律、合规或商业建议。作者保留随时修改、暂停或停止维护本项目及修订本免责声明的权利，修订后发布即生效，继续使用视为接受修订内容。
10. **可分割性与开源协议关系**：若本声明中的任何条款被有管辖权的法院或机构认定为无效或不可执行，该条款应在最小必要范围内调整或移除，且不影响其余条款的效力。本免责声明作为对 [GNU General Public License v3.0 (GPL-3.0)](LICENSE) 无担保与责任限制条款（第 15–17 条及第 7 条允许的补充免责范围）的补充说明，不改变该开源协议本身赋予的代码使用、修改与再分发许可边界。

## 开源协议

本项目基于 **[GNU General Public License v3.0 (GPL-3.0)](LICENSE)** 协议开源。
