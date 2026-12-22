# MCUI

轻量化分布式多节点、多内核代理管理面板（Master + Zero-Port Agent 架构）。

## 核心特性

- **双静态单二进制**：纯 Go 编译（`CGO_ENABLED=0`），仅 `mcui-master`（内嵌前端 SPA + 管理 API + 聚合订阅）与 `mcui-agent`（无状态执行面）。
- **Agent 零监听端口**：Agent 通过出站 WebSocket 主动连接 Master 并建立 `Yamux` 双向多路复用隧道，节点服务器无需开放额外管理端口，天然穿透 NAT 与防火墙。
- **按需安装 Core（多内核插槽）**：新节点裸装 Agent 时默认不带任何代理内核；由主控界面按节点内核插槽（Core Slots）一键下发内核（自动校验 SHA-256 并冒烟测试，当前内置 `Xray-core`、`sing-box`、`Mieru (mita)` 与 `Tsubasa (tsubasa-tun)` 驱动），随后再编排入站。sing-box 默认使用 `hurried9326/singbox_v2ray_api` 的发布包，也可选择官方源。官方版通过连接快照粗略统计入站流量，无法按用户执行流量配额。
- **Xray 路由与出站分流**：深度对标 `3x-ui` 编排模型，支持按节点独立管理 Xray `outbounds`（`freedom` 含 `fragment`/`noises`、`blackhole`、`VLESS`、`VMess`、`Trojan`、`Shadowsocks`、`Hysteria2`、`WireGuard`/`WARP`、`SOCKS`、`HTTP`、`DNS`、`Loopback` 及 `dialerProxy` 多跳链式代理，支持弹窗内单链接转 JSON/表单、批量 Base64 订阅与面板节点导入，以及 **节点侧 TCP / HTTP 出站连通性与延迟测速**）、`RoutingBasic` 基础分流与规则启停、`Balancers` + `Observatory`/`BurstObservatory`、以及 `DNS` / `FakeDNS`。
- **全局客户端与聚合订阅**：客户端在 Master 定义一次即可自由绑定多台节点、多个内核的入站（支持按入站独立设置 VLESS **`FlowOverride`** 流控覆盖），统一统计流量配额、到期时间与 **按日/周/月自动周期重置流量**；支持 **按入站配置多条 Host 覆写规则**（面向 CDN 优选 / 多中转机 / 独立端口 / SNI / Header / Path / ALPN / 排除指定格式），并支持入站自定义排序直通订阅输出顺序、生成聚合订阅链接（默认 `/sub/{subId}`，支持自定义订阅子路径 `-sub-path` / `MCUI_SUB_PATH` 或面板配置、独立订阅域名/端口 `-sub-addr`、浏览器直开中英双语状态页、按请求头自动判断返回格式、SubID 一键重置、访问限流与访问日志）以及单节点标准链接 / Clash（Mihomo）YAML 配置切换。
- **运维可观测性、备份迁移与生态安全加固**：
  - **历史趋势与在线率**：内置轻量级 SQLite 时序聚合表，在概览页展示 `24h / 7d / 30d` 流量趋势图（带 Y 轴刻度、空数据态、悬停高亮与浮动明细提示）、平均在线率以及 Top 节点 / Top 客户端排行（含行内占比条与节点直达跳转）。
  - **数据备份、恢复与 3x-ui 迁移**：面板一键导出/恢复 `SQLite VACUUM INTO` + `ACME` 证书快照包（支持可选 AES-256-GCM 加密），支持定时自动备份至 S3（R2/MinIO/AWS）、WebDAV 或 Telegram，并支持上传 `3x-ui` 的 `x-ui.db` 一键导入入站与客户端。
  - **统一告警通知与 Telegram Bot 运维**：支持 Telegram Bot / Webhook（HMAC-SHA256 签名）/ Email（SMTP）通道推送节点离线恢复（支持配置节点离线冷静期，避免短时闪断误报）、内核异常退出、客户端 80%/100% 流量、REALITY 自动切换、证书临期/续期失败与异常登录告警；可选开启 Telegram Bot 交互命令（`/status`、`/traffic`、`/restart`、`/renew`、`/sub`）。
  - **账号、Scoped API、LDAP 与双栈 IP 证书**：支持 2FA（TOTP RFC 6238）两步验证、**分作用域 API Token**（`admin` / `readonly` / `monitor`）与内置 **OpenAPI 3.0 接口文档**（`/api/openapi.json`）、纯 Go **LDAP / LDAPS 目录用户定时同步**、管理员操作审计日志、自定义面板安全路径（`-base-path` / `MCUI_BASE_PATH` 或设置页配置）、自定义订阅子路径（`-sub-path` / `MCUI_SUB_PATH` 或设置页配置）、独立订阅监听端口（`-sub-addr` / `MCUI_SUB_ADDR`），以及支持 **IPv4 + IPv6 双栈公网 IP 短期证书** 自动签发与续期。
- **现代轻量前端（中 / 英双语）**：React 19 + Ant Design 6 + React Router + TanStack Query + TypeScript，内嵌矢量 Favicon / ICO / Apple Touch Icon 与统一品牌标识（订阅状态页同步内联图标），并针对打开速度进行优化（静态资源 gzip 内存缓存与图标 `ETag` `304`、Vendor 分包长期缓存、路由与重面板按需懒加载、并行首屏预取与悬停预加载、WebSocket 在线时降低节点轮询频率）。支持 **简体中文 / English 一键切换**、主题外观自定义（浅色 / 深色 / 跟随系统、经典扁平 / 精致微立体风格与 6 种配色方案，首屏预置配色变量消除刷新闪色，全局图表/进度条/语义色跟随主题并同步浏览器 `theme-color`）、品牌化启动态与加载骨架屏、WebSocket 实时状态推送（移动端保留精简状态点）与标准路径路由（含设置页 `?tab=`、节点/客户端筛选 URL 持久化）；全局表格、卡片与抽屉采用防错行、单行省略与右侧固定操作列规范，客户端低频/破坏性操作收进「更多」菜单，支持可视化表单与 JSON 双模式入站编排、入站列表一键启停/排序/跨节点克隆与迁移、REALITY Watch 目标自动巡检与候选扫描、节点详情抽屉快捷编辑以及路由未保存状态提示与离开确认（含侧栏跳转与 `beforeunload`）。
- **平滑遥测与故障恢复**：Agent 平滑上报 CPU、内存、磁盘、网络与流量增量，并维护 LKG（Last Known Good）本地配置以保障节点重启后快速恢复。

## 支持的系统与架构

- **CPU 架构**：`linux/amd64`（`x86_64`）、`linux/arm64`（`aarch64`）。Master 与 Agent 均采用 `CGO_ENABLED=0` 静态编译，不依赖宿主机 glibc。
- **Master 主控面板**：
  - Docker 容器（官方多架构镜像基于 `alpine:3.22`，支持 `linux/amd64`、`linux/arm64`）
  - 任意主流 64 位 Linux 发行版（`amd64` / `arm64` 二进制直接运行）
- **Agent 被控节点**：
  - **`systemd` 发行版**（自动托管 `mcui-agent.service`）：Debian（11 / 12 / 13 等）、Ubuntu（20.04 / 22.04 / 24.04 等）、RHEL 系（CentOS / AlmaLinux / Rocky Linux / Fedora）、Arch Linux、openSUSE 等。
  - **`OpenRC` 发行版**（自动托管 `/etc/init.d/mcui-agent`）：Alpine Linux（兼容 BusyBox `wget`，缺失根证书时自动尝试安装 `ca-certificates`，并使用 `supervise-daemon` 守护）。
  - **一机多 Agent**：可在「添加节点」的「高级选项」中填写，或直接在「Agent 操作命令」弹窗中配置「Agent 服务名后缀」（自动添加固定前缀 `mcui-agent-` 并持久化保存），通过 `--service mcui-agent-<后缀>` 在同一台主机上按服务名隔离二进制、配置、数据目录、系统服务与 Hysteria 2 端口跳跃规则。
  - **无 `systemd` / `OpenRC` 环境**（如容器或其它 init 系统）：安装脚本仍可下载二进制并生成 `/etc/mcui-agent/agent.json`，需自行托管启动。
  - **节点依赖**：需 `root` 权限及 `curl` 或 `wget`；通过 HTTPS 连接主控、探测公网 IP 或远程下发内核时需具备可用根证书（`ca-certificates`）。

## 一键安装主控

以 root 在使用 systemd 的 Linux amd64 或 arm64 服务器运行：

```bash
curl -fsSL https://raw.githubusercontent.com/hurried9326/mcui/master/scripts/install-master.sh -o /tmp/mcui-install.sh
bash /tmp/mcui-install.sh install
```

向导支持自定义端口、自动签发域名或公网 IP 证书、使用已有证书、手动反向代理以及 **自动 Caddy 反向代理**，并可选择安装本机 Agent：

- **自动 Caddy 反向代理**：检测本机是否已有 Caddy，已有则复用现有实例并通过 `/etc/caddy/conf.d/mcui.caddy` 独立片段接入（写入前检测域名冲突与配置合法性，不覆盖既有站点配置），未安装则通过系统包管理器自动安装并托管 `caddy.service`，同时自动申请并持续续期 Let's Encrypt HTTPS 证书；要求公网 80 和 443 端口未被其他程序占用。
- **acme.sh 自动签发**：使用独立的 `acme.sh` 和 `systemd` 定时器续期。HTTP-01 要求公网 80 端口可达且本机 80 端口空闲，Cloudflare DNS-01 需要有 Zone Read 和 DNS Edit 权限的 API Token。IP 证书有效期约六天，请保持自动续期可用。面板端口需要在防火墙及云服务商安全组中放行。

安装完成后运行 `mcui` 管理服务、升级、修改端口及检查证书。安装目录、维护方式和限制见 [技术参考文档](docs/technical-reference.md#主控一键安装)。

## Docker Compose 部署

仓库根目录提供 Docker Compose 配置文件 **[`compose.yaml`](compose.yaml)**，默认拉取预构建多架构镜像 `ghcr.io/hurried9326/mcui:latest` 并挂载持久化数据卷 `mcui-data:/data`。

1. 确保宿主机已安装 Docker Engine 与 Docker Compose v2。将 [`compose.yaml`](compose.yaml) 置于部署目录（克隆仓库或仅单独下载该文件均可）。Compose 默认只在宿主机回环地址 `127.0.0.1:2053` 发布后端 HTTP 端口，供本机 HTTPS 反向代理连接。
2. 在 [`compose.yaml`](compose.yaml) 同级目录按需创建 `.env` 设置端口与初始管理员凭据：

   ```dotenv
   MCUI_PORT=2053
   # 可选：仅在数据库首次初始化时生效，不设置则随机生成
   # MCUI_ADMIN_USER=自定义用户名
   # MCUI_ADMIN_PASS=自定义密码
   # 通过宿主机反代（Caddy/Nginx/cloudflared）或同网段反代容器转发时，需将 Docker 网关或反代容器 IP/CIDR 加入受信任代理
   # MCUI_TRUSTED_PROXIES=127.0.0.1/32,::1/128,172.16.0.0/12
   ```

3. 使用 `compose.yaml` 拉取镜像并启动主控面板（若当前目录就是 `compose.yaml` 所在目录，`-f compose.yaml` 可省略）：

   ```bash
   docker compose -f compose.yaml up -d
   docker compose -f compose.yaml logs -f master
   ```

4. 配置可信 HTTPS 反向代理，将域名流量转发到 `127.0.0.1:2053`，再通过 `https://面板域名` 访问。例如 Caddy 或 Nginx 可使用：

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

> [!NOTE]
> - **初始凭据**：数据库首次初始化时，未设置的管理员用户名和密码将分别随机生成 8 位和 12 位字符，并仅在启动日志中输出一次（可通过 `docker compose -f compose.yaml logs master` 查看）。请妥善保管日志并在登录后及时修改凭据；环境变量仅在首次初始化时读取，已有账号在升级镜像后保持不变。
> - **数据与网络**：数据库保存在 Docker 命名卷 `mcui-data` 中，重建或升级容器不会丢失数据；停止服务可执行 `docker compose -f compose.yaml down`。请确保节点服务器能通过 HTTPS 域名访问面板。
> - **反向代理 / Cloudflare Tunnel 信任网段**：`compose.yaml` 默认仅信任 `MCUI_TRUSTED_PROXIES=127.0.0.1/32,::1/128`。宿主机反代（Caddy、Nginx、`cloudflared`）或反代容器转发流量进入 Docker 容器时，主控看到的来源 IP 为 Docker 桥接网关或反代容器 IP（如 `172.17.0.1`、`172.18.0.x`）。若未将其加入 `MCUI_TRUSTED_PROXIES`，主控会忽略 `X-Forwarded-Proto: https`，导致 `/install-agent.sh` 向节点写入 `http://` 地址；经 Cloudflare 等强制 HTTPS 跳转的网关时，301 重定向会把 `POST /api/agent/enroll` 转为 `GET`，引发 Agent 报错 `WARN enrollment pending err="enroll rejected: endpoint not found"`。请在 `.env` 中将实际反代/网关 IP（或 Docker 桥接网段如 `172.16.0.0/12`）加入 `MCUI_TRUSTED_PROXIES` 后重启主控容器，并用 `curl -fsSL https://面板域名/install-agent.sh | grep DEFAULT_MASTER_URL` 确认输出为 `https://`；已安装的 Agent 需将 `/etc/mcui-agent/agent.json` 中的 `masterUrl` 改为 `https://` 并重启 `mcui-agent`（或安装时显式传入 `--master https://面板域名`）。
> - **数据目录权限**：容器启动入口脚本（[`docker-entrypoint.sh`](docker-entrypoint.sh)）会在需要时自动将 `/data` 属主修正为 `10001:10001`，随后通过 `su-exec` 降权为非特权用户（UID/GID `10001`）运行 `mcui-master`，同时兼容默认命名卷和宿主机目录挂载（如 `./data:/data`）。若使用不支持容器内 `chown` 的存储（如开启 `root_squash` 的 NFS）仍报数据库无写入权限，可在 `compose.yaml` 中临时设置 `user: "0:0"` 与 `entrypoint: ["./mcui-master"]` 直接以 `root` 运行，或在宿主机预先将挂载目录属主设为 `10001:10001` 并以 `user: "10001:10001"` 启动。
> - **自建/Fork 发布提示**：若从 Fork 仓库首次将镜像发布到 GHCR，需在 GitHub Packages 设置中将 `mcui` 镜像设为 **Public**，服务器方可免登录拉取。

## 快速上手

### 1. 直接运行二进制（非 Docker 方式）

若使用预编译二进制或通过源码编译产物启动 Master（默认只监听 `127.0.0.1:2053`，通过本机 HTTPS 反向代理访问；若由 Master 直接提供 TLS，可显式传入 `-addr :2053 -tls-cert <证书路径> -tls-key <私钥路径>`；首次初始化账号密码同样输出在启动日志中）：

```bash
./bin/mcui-master -db ./data/mcui.db -bin-dir ./bin
```

### 2. 面板使用流程

登录面板后，按以下四步即可完成节点接入与订阅分发：

1. **添加节点并安装 Agent**：前往 **「节点与内核」**（`/nodes`）点击「添加节点」，复制弹窗中的命令以 `root` 身份在节点服务器执行，即可完成裸装并建立零端口反向连接。
   - **面板一键更新 Agent**：Master 会定期查询 GitHub Release 检测新版本（可在 **「系统设置」** 中开关「Agent 更新是否检测开发版」以选择仅检测稳定版或包含 `-alpha` 开发版，并支持手动立即检查）。当节点存在可用更新且支持远程自更新时，节点卡片、总览矩阵与节点详情抽屉会显示「可更新」提示与 **「更新 Agent」** 按钮，点击即可通过加密隧道自动下载、校验 SHA-256 并重启升级。
   - **批量更新 Agent**：点击「节点与内核」页的「批量更新」，默认勾选所有在线、支持自更新且有可用版本的节点。可按名称搜索、调整勾选后确认目标版本和节点数量。搜索不会清除其他已选节点。下发后可查看进度和失败原因，重试仍符合条件的失败节点。离开页面不会取消已受理的任务；返回节点列表可查看各节点状态。
   - **首次从旧版升级**：若面板一直显示更新中，请在节点执行 `journalctl -u mcui-agent -n 60`。如日志显示 `binary applied` 但仍上报旧版本，请执行一次 `systemctl restart mcui-agent`（自定义实例请替换服务名）。即使已超时，收到目标版本上报后面板也会自动清除失败提示。
   - 若需手动更新或卸载节点上的 Agent（或从不支持远程自更新的旧版首次升级），可直接在节点卡片的「操作命令」中复制对应命令，或通过 `/install-agent.sh` 执行 `update` / `uninstall`。
   - 当主控使用自签名 TLS 证书时，可在操作命令弹窗顶部开启「关闭证书校验（insecure）」。详情参见 [技术参考文档 · Agent 部署与命令行参数](docs/technical-reference.md#agent-部署与命令行参数)。
   - **手机端节点详情**：点击节点卡片，顶部显示节点名称和在线状态，编辑、入站列表、强制同步和删除操作在下方单独排列；点击顶部关闭按钮返回列表。
2. **安装代理内核**：点击在线节点打开详情抽屉（`/nodes/:id`），在对应的 **「内核插槽 (Core Slots)」** 中选择官方版本并安装。Tsubasa 支持 `v1.0.0-rc.3` 起的候选版和正式版；其他内核列出稳定版。刚安装完成且尚未配置有效入站前，内核会处于 **「待配置」**（未启动）状态，添加并启用入站（Mieru 和 Tsubasa 还需绑定活跃客户端）后将自动启动。
3. **编排入站**：前往 **「入站管理」**（`/inbounds`）选择目标节点与已安装内核后创建入站，支持 **可视化表单 / JSON 配置** 双模式，并支持在列表内直接一键启停入站与快速重置筛选条件：
   - 每个入站可选择分享链接与订阅使用的默认连接 IP（IPv4 默认，或 IPv6），也可在入站列表启用开关旁快捷切换。
   - **Xray-core**：支持 `VLESS`（含 `REALITY`、可选 `VLESS Encryption`、`Fallbacks`）、`Trojan`（含 `Fallbacks`）、`VMess`、`Shadowsocks`（含 `SS 2022`），传输层支持 `TCP` / `WebSocket` / `gRPC` / `XHTTP` / `HTTPUpgrade`，可视化支持 `Sniffing`、`Sockopt` 与 **REALITY Watch** 目标巡检/自动切备。
   - **sing-box**（`>= 1.12.0`）：支持 `Hysteria 2`（含 Salamander 混淆与端口跳跃说明）、`TUIC v5`、`AnyTLS`、`VLESS`（含 `REALITY` / Vision）、`Shadowsocks 2022`（可选 `ShadowTLS v3`）、`Trojan`、`VMess` 与 `NaiveProxy`，支持节点自动生成自签证书用于快速测试。
   - **[SOCKS5（Xray / sing-box）](docs/technical-reference.md#socks5-认证入站)**：选择 `SOCKS5` 后到「客户端」绑定账号，使用客户端标识（Email）和连接密码登录。无活跃客户端时不监听。支持 `socks5://` 分享链接、Clash / Mihomo 和 sing-box 订阅。**SOCKS5 本身不加密，请仅在可信网络或加密隧道中使用。**
   - **Mieru (`mita`)**：支持 `TCP` / `UDP` 与端口范围，内置 `IPLC / 专线性能`、`普通公网`、`强化伪装` 与 `高级自定义` 预设。
   - **[Tsubasa (`tsubasa-tun`)](docs/technical-reference.md#tsubasa-多用户隧道)**：节点需支持 TUN。每节点一个 UDP 服务端，支持端口范围、FEC、Streams 和最多 64 个独立密码及固定 IPv4 的客户端。首次连接请在客户端分享弹窗下载 `yamabiko.toml`。不统计 Tsubasa 用户流量，更新用户需重启该内核。
   - 关于密钥生成规则、SS 2022 单/多用户差异、Mieru 实例级共享与流量统计限制、Clash 导出兼容范围等细节，请查阅 **[技术参考文档 · 入站协议与参数](docs/technical-reference.md#入站协议与参数)**。
   - 如需为节点配置分流规则、WARP 出站或跨节点链式代理，可前往 **「路由与出站」**（`/routing`）选择 Xray 或 sing-box，或从节点详情的对应内核插槽进入，详情参见 **[技术参考文档 · 多内核路由与出站入口](docs/technical-reference.md#多内核路由与出站入口)**。
4. **创建客户端与分发订阅**：在 **「客户端」**（`/clients`）创建账号并跨节点、跨内核绑定入站（支持一键全选 / 清空绑定），一键复制聚合订阅链接（默认 `/sub/{subId}`，可在系统设置调整子路径，支持 `?format=raw` / `?format=clash` / `?format=singbox` / `?format=info`，浏览器直接打开可查看剩余流量、到期时间与可用节点状态页）或二维码；单节点分享弹窗以入站名称前置展示，并支持一键切换标准分享链接与 Clash（Mihomo）`proxies` YAML 配置。面板外观主题（明暗模式、经典扁平/精致微立体风格与配色方案）及管理员凭据可在 **「系统设置」**（`/settings`）中调整。

## 源码构建与测试

```bash
# 编译内嵌前端的 Master，以及 linux/amd64、linux/arm64 两份 Agent
make build

# 运行全量竞态测试（含 Agent 注册 -> 内核安装 -> 入站下发 -> 流量汇总 -> 订阅生成端到端测试）
make test
```

- **单独构建与测试 Agent**：`go build ./cmd/agent` 和 `go test ./internal/agent/...`。
- **镜像版本标识**：Master（`-version`）和 Agent（`-version`）均由 GitHub Release 与 GHCR 镜像自动注入发布标签，未注入版本的本地构建上报为 `dev`；手动构建 Docker 镜像时可通过 `--build-arg AGENT_VERSION=vX.Y.Z` 指定版本。更新 Master 镜像不会自动升级已部署节点的 Agent，可在面板点击 **「更新 Agent」** 一键升级或通过节点操作命令手动更新。
- **源码部署产物**：`make build VERSION=vX.Y.Z` 生成 `bin/mcui-master` 与 `bin/mcui-agent-linux-{amd64,arm64}`；Master 分发仅使用匹配架构的文件。
- **真实内核回归测试与底层机制**：使用本地 `xray` / `sing-box` / `mita` / `mieru` 二进制或 Tsubasa 官方发布包运行集成测试，以及配置预检、安全撤回和遥测采样说明，请参阅 **[技术参考文档 · 开发构建与真实内核测试](docs/technical-reference.md#开发构建与真实内核测试)**。

## 相关文档

- **[v1.0.0 审查与修复记录](docs/v1.0.0-audit-report-2026-11-29.md)**：本轮问题清单、修复范围与验证结果。

- **[技术参考文档](docs/technical-reference.md)**：入站协议参数详解、订阅与 Clash 兼容性、Agent 安装脚本与命令行参数、内核运行与遥测机制、真实内核回归测试。
- **[贡献指南](CONTRIBUTING.md)**：开发环境搭建、代码结构、前后端联调、新内核扩展指引与提交流程。
- **[开发路线图](docs/development-roadmap.md)**：架构设计原则与分阶段开发规划。
- **[发布前安全审查记录（2026-11-29）](docs/security-review-2026-11-29.md)**：已发现问题、适用条件、修复建议与验证状态。

## 致谢

本项目在设计与实现过程中参考了以下开源项目，特此致谢：

- **[MHSanaei/3x-ui](https://github.com/MHSanaei/3x-ui)**：参考了面板交互体验、集中式客户端管理思路与前端技术栈选型。
- **[ike-sh/NoBrand-OneClick](https://github.com/ike-sh/NoBrand-OneClick)**：参考了 Mieru（`mita`）入站 Profile 预设参数与流量模式设计思路。

## 开源协议

本项目基于 **[GNU General Public License v3.0 (GPL-3.0)](LICENSE)** 协议开源。
