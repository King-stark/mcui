# MCUI 开发路线图与阶段规划

本文档记录 `mcui` 的模块依赖和开发顺序。Phase 1～10 已完成，下一步继续 Phase 11（外部资源与订阅生态）。历史发布验收见 [正式版审查报告](v1.0.0-audit-report-2026-11-29.md)。

## 下一阶段路线图（2026-12-22）

保留 Master + 零管理端口 Agent 架构。优先改善已有页面，不为每项功能增加一级菜单。借鉴 FLYX 的资源组织和订阅预览思路，不依赖其仓库或运行时。下列未勾选项为计划，按用户反馈调整；P0 优先于 P1、P2。

### Phase 9：订阅中心与客户端体验（已完成，2026-12-22）

- [x] **9.1 · P0 · 已保存配置的输出预览**（2026-12-22）：[客户端订阅预览](technical-reference.md#订阅格式与-clash-兼容)展示通用链接、Clash / Mihomo、sing-box 的实际输出数量、名称与忽略原因。支持搜索、按格式只看未输出项、二维码和复制地址联动、单节点复制与 Yamabiko 下载。预览与生成共用逻辑。
- [x] **9.2 · P0 · 客户端流量详情**（2026-12-22）：[流量统计抽屉](technical-reference.md#客户端流量统计)复用小时聚合，展示 24 小时、7 天、30 天上下行趋势，点击柱形定位明细。当前配额与历史分开展示，标记最近重置时段。
- [x] **9.3 · P0 · 可复用节点组**：[订阅中心](technical-reference.md#订阅中心)可跨节点选择入站、排序和指定地区。只输出与 `ClientInbound` 的交集，空组不回退到全部入站。
- [x] **9.4 · P0 · 多订阅方案**：同一客户端可创建多套方案，保存前可预览，保存后可单独分享、停用或删除；原订阅保留，凭据与配额仍归客户端。支持快照恢复与删除联动。
- [x] **9.5 · P1 · 声明式处理**：按地区、协议、节点名或入站备注筛选，支持稳定排序、正则改名、前后缀与地区标记，不执行脚本。
- [x] **9.6 · P1 · 更多客户端格式**：显式选择 Surge、Loon 或 Quantumult X 节点列表，支持 Host 排除与逐项预览，不改变自动识别行为。
- [x] **9.7 · P2 · 模板编辑**：Clash / Mihomo 与 sing-box 可配置选择组名、混合端口、测速地址和间隔，支持校验、样例预览和恢复默认值。

### Phase 10：监控与服务器资产（已完成，2026-12-24）

- [x] **10.1 · P0**：[概览运维待办](technical-reference.md#概览运维待办)汇总节点离线、内核异常、客户端额度和到期、证书异常和到期，可直达处理页。
- [x] **10.2 · P0**：[公开状态页](technical-reference.md#公开状态页)默认关闭，仅返回管理员选定的服务器和明确允许公开的字段，不复用管理接口响应。
- [x] **10.3 · P1**：[节点性能历史](technical-reference.md#节点性能历史)与可配置保留策略。
- [x] **10.4 · P1**：[服务器资产](technical-reference.md#服务器资产与月流量)支持地区与标签、服务商、币种、费用、付款周期及搜索。
- [x] **10.5 · P1**：续费提醒、UTC 自然月网卡用量与方向可选的月额度，接入概览与告警。
- [x] **10.6 · P2**：状态页卡片与列表布局、浅色 / 深色 / 跟随系统主题及节点排序。

**统一审查**：补充旧库迁移、接口作用域、资产与性能快照恢复、流量跨月及通知去重测试。修复子路径下懒加载资源寻址、空节点列表、重连后旧指标展示和额度方向变更后的告警去重。

### Phase 11：外部资源与订阅生态（进行中）

- [x] **P1**：[订阅中心](technical-reference.md#订阅中心)支持单入站、跟随客户端授权、默认方案、多条改名规则和 Clash YAML 覆写。远程订阅支持手动刷新、引用检查、受限公网拉取与快照备份，失败或空响应保留上次有效数据。
- [ ] **P1**：独立外部节点管理、定时刷新、变更预览和部分成功时保留未匹配项。
- [ ] **P2**：配置模板导入导出，默认不导出敏感信息。

### Phase 12：进阶管理（待评估）

- [ ] 评估 Passkey、GitHub OAuth、更多内核的维护成本与兼容性。
- [ ] 展示资源拓扑、变更影响和回滚入口；单独评估线路管理，不默认扩大 Agent 权限。

**每轮验收**：同步更新技术参考和相关中英文说明；检查授权范围、现有链接兼容性，以及窄屏、双语、空结果、加载失败与重试交互。按改动范围运行后端测试、前端类型检查或必要的构建。

## 总体设计原则

1. **双二进制极简拓扑**：全系统仅保留 `mcui-master`（控制面 + 内嵌前端 + 订阅服务）与 `mcui-agent`（无状态执行面）两个静态编译二进制。
2. **Agent 零监听端口**：Agent 通过出站 WebSocket 主动连接 Master，并在连接内升级 `hashicorp/yamux` 双向多路复用隧道；Agent 宿主机不额外暴露任何管理端口。
3. **默认零 Core、按需下发**：Agent 裸装启动时不包含任何代理内核；由 Master 下发指定版本的 Xray、sing-box、Mieru 或 Tsubasa 安装指令后才拉取、校验并托管进程。
4. **集中式客户端模型**：对齐 `3x-ui` 多节点体验，`Client` 只在 Master 全局定义一次，通过 `ClientInbound` 多对多绑定任意节点的入站，统一汇总流量与生成聚合订阅。

---

## 阶段划分与依赖顺序

```mermaid
flowchart TD
    P1["Phase 1: 基础设施与反向隧道 (已完成)"] --> P2["Phase 2: 节点管理、注册鉴权与遥测同步"]
    P2 --> P3["Phase 3: Core 版本目录与远程安装生命周期"]
    P3 --> P4["Phase 4: 入站管理、全局客户端跨节点绑定与对账"]
    P4 --> P5["Phase 5: Master HTTP API 入口、鉴权与订阅服务"]
    P5 --> P6["Phase 6: 现代轻量前端面板 (React 19 + Ant Design 6)"]
```

### Phase 1：基础设施与反向隧道（已完成）
- **复杂度**：⭐⭐
- **依赖**：无（最底层基础）
- **核心交付**：
  - `pkg/proto`：Master ↔ Agent 强类型通信协议与状态枚举。
  - `pkg/wsconn` + `internal/master/tunnel` + `internal/agent/tunnel`：WebSocket 转 `net.Conn` 适配器与 Yamux 双向 RPC 隧道。
  - `internal/master/db` + `internal/master/model`：纯 Go SQLite（`CGO_ENABLED=0`）GORM 数据模型。
  - `internal/agent/core/xray`、`internal/agent/core/singbox` 与 `internal/agent/core/mita`：子进程守护、配置下发、LKG 回滚与流量统计采集。sing-box 支持 `v2ray_api`（含按用户与入站精确统计）及官方发行版内置 `clash_api` 连接追踪回退；Mita 按实例聚合用户及端口，累计用户指标由 Agent 转换为增量。
  - `internal/agent/core/tsubasa`：托管 `tsubasa-tun` 多用户服务端，绑定固定隧道地址、校验端口范围、撤回失效凭据，暂不采集用户流量。

### Phase 2：节点管理、注册鉴权与遥测同步（已完成）
- **复杂度**：⭐⭐
- **依赖**：Phase 1（数据库模型 + Yamux 隧道）
- **核心交付**：
  - `NodeService`（`internal/master/service/node_service.go`）：
    - 节点 CRUD、生成一次性有效期注册令牌（`EnrollToken`）及一键安装脚本命令。
    - `Enroll`：校验并消费一次性令牌，签发持久化 `NodeToken`（数据库仅存 SHA-256 哈希）。
    - `AuthenticateNodeToken`：为 `/api/agent/tunnel` 握手提供高性能令牌校验。
    - `HandleAgentReport`：接收 Agent 每 4 秒上报的系统指标、Core 状态与用户/入站流量增量，更新节点快照并通过 WebSocket Hub 广播给前端。

### Phase 3：Core 版本目录与远程安装生命周期
- **复杂度**：⭐⭐⭐
- **依赖**：Phase 2（需要在线节点与状态回报链路）
- **核心交付**：
  - `AgentUpdateService`：单节点和批量更新共用节点检查、任务占用、文件校验和下发流程。面板 `/nodes/batch-update` 默认勾选可更新节点，按目标版本上报确认结果，支持失败重试。节点详情抽屉在窄屏下单独排列操作按钮。
  - `CoreService`（`internal/master/service/core_service.go`）：
    - 拉取并缓存 `XTLS/Xray-core`、`SagerNet/sing-box`（过滤 `>= v1.12.0`）与 `enfein/mieru` 官方 GitHub Releases 稳定版本列表及各平台（`linux-amd64` / `linux-arm64`）压缩包下载地址与 SHA-256 摘要。
    - 向指定在线节点下发安装、升级、启停、卸载对应内核的指令，以及读取节点 Core 运行日志。
    - sing-box 支持指定 GitHub owner/repository、发布包文件名及 SHA-256。Master 获取并校验压缩包，再经 Yamux 隧道传到 Agent，节点不需要访问 GitHub。

### Phase 4：入站管理、全局客户端跨节点绑定与状态对账
- **复杂度**：⭐⭐⭐⭐（核心业务层）
- **依赖**：Phase 3（节点已安装所需 Core）
- **核心交付**：
  - `ReconcileService`：汇总某节点某 Core 下所有启用的 `Inbound` 及其绑定的活跃 `Client`（未禁用、未超额、未过期），分别合并 Xray 的 `NodeXrayConfig` 与 sing-box 的端点、出站、路由、DNS 和 SRS 规则集配置，组装 `DesiredCoreSpec` 推送给 Agent；若节点离线则标记 `ConfigDirty = true`，在节点重连时自动全量对账。
  - `InboundService`：入站 CRUD（Tsubasa / Mieru / SOCKS5 / VLESS / VMess / Trojan / Shadowsocks）、按协议配置 Reality / TLS / WS / gRPC / XHTTP、Reality 密钥对生成、端口冲突校验。
  - `XrayConfigService`：按节点独立管理 Xray `outbounds` 与 `routing` 配置、校验 `mcui-api` 保留标签与引用完整性、支持恢复默认并触发对账。
  - `SingboxConfigService`：按节点独立管理 sing-box `endpoints`、`outbounds`、`route`、`dns` 与 `rule_set`，Agent 通过当前内核预检后再应用。
  - `ClientService`：全局客户端 CRUD、多节点入站绑定（`client_inbounds`）、流量清零、超额/到期自动停用并触发关联节点同步。

### Phase 5：Master HTTP API 入口、会话鉴权与订阅中心
- **复杂度**：⭐⭐⭐
- **依赖**：Phase 2 ~ Phase 4 全部 Service
- **核心交付**：
  - `AuthService` & Middleware：管理员登录、Cookie/Bearer 会话鉴权、密码修改。
  - REST API Server（`internal/master/server/` + `cmd/master/main.go`）：挂载管理 API、Agent 注册与隧道端点、前端实时 WebSocket、一键安装脚本生成端点（`/install-agent.sh`）以及内嵌静态前端资源。
  - `SubService`（`internal/master/sub/`）：按客户端 `SubID` 动态渲染多节点聚合订阅链接（通用 Base64 URI 列表，包含 `mierus://` 和 `tsubasa://`）及适用的单节点 Clash/Mihomo YAML 或 Yamabiko TOML 配置。

### Phase 6：现代轻量前端面板（React 19 + Ant Design 6）
- **复杂度**：⭐⭐⭐⭐
- **依赖**：Phase 5（REST API 与 WebSocket 事件流）
- **核心交付**：
  - 对标 `3x-ui` 最新技术栈（React 19 + Ant Design 6 + React Router + Vite + TanStack Query + TypeScript），支持主题外观自定义（浅色 / 深色 / 跟随系统、经典扁平 / 精致微立体风格与多套配色方案，配置保存在浏览器本地）、中文语言包与自适应桌面/移动端导航布局。
  - **路径化 SPA 路由**：拆分独立视图路由（`/overview`、`/nodes`、`/nodes/:id`、`/inbounds`、`/routing`、`/clients`、`/subscriptions`、`/settings`、`/login`），配合后端 `spaHandler` 保障浏览器前进/后退、刷新直达与资源缓存策略。
  - **核心视图与多节点 / 多内核体验**：
    - **概览仪表盘**（`/overview`）：动态汇总节点与多内核部署状态。
    - **节点与内核插槽管理**（`/nodes`、`/nodes/:id`）：搜索与在线状态过滤、详情抽屉 URL 同步，基于节点上报插槽列表动态渲染 `CoreSlotCard`（支持多内核独立版本目录查询/刷新、安装、启停、重启、日志查看、Xray 路由跳转与卸载）。
    - **入站管理**（`/inbounds`）：支持按节点与内核类型筛选（同步 `?node=`、`?core=` 参数）；新建/编辑入站采用「节点 → 已装内核 → 协议与传输」级联编排，基于 `cores.ts` 内核能力注册表动态切换字段，并提供「可视化表单 / JSON 配置」双模式以平滑适配后续接入的新内核。
    - **多内核路由与出站**（`/routing`）：统一采用「先选节点 → 再选内核」级联编排。Xray 支持 `outbounds`（分享链接秒转表单/JSON、批量 Base64 订阅导入、面板节点导入、Hysteria2/WireGuard/Multi-hop `dialerProxy`）、`RoutingBasic` 基础分流与规则启停、`Balancers`（含自动 `_bl_` 回环与 `Observatory`/`BurstObservatory` 联动）、`DNS`/`FakeDNS` 与多分区高级 JSON 编排；sing-box（`?core=sing-box`）已同步对齐 4 标签页编排，支持分享链接解析/批量及跨节点导入、`detour` 链式代理、`endpoints`、路由预设与 SRS 规则集可视化、`urltest`/`selector` 出站组测速、DNS 预设、分区高级 JSON 及一键恢复默认（`DELETE /api/nodes/{id}/singbox-config`）。
    - **证书管理**（`/certificates`）：Let’s Encrypt HTTP-01 / Cloudflare DNS-01 申请、自动续期、节点选择与 Yamux 下发；支持[多组 Cloudflare 凭据与节点 IP 快速解析](technical-reference.md#证书管理与-acme)；Xray / sing-box TLS 入站引用托管证书 ID。
    - **全局客户与多节点入站绑定**（`/clients`）：支持跨节点、跨内核入站分组搜索与标签展示，单节点直连链接弹窗同步标识所属节点与内核，并支持按节点切换「分享链接 / Clash 配置」展示与复制。
    - **系统设置**（`/settings`）：采用多标签页组织，涵盖面板外观与主题切换（明暗模式、经典扁平 / 精致微立体、配色方案）、Agent 更新检测配置、管理员凭据修改与 2FA（TOTP）两步验证、面板安全路径与独立订阅域名/限流日志配置、统一告警通知（Telegram / Webhook / SMTP）与 Telegram Bot 交互运维、本地加密快照导出恢复/远程定时备份（S3 / WebDAV / Telegram）/3x-ui 一键迁移，以及管理操作审计与订阅访问日志。

### Phase 7：运维增强、可观测性与安全加固（已完成）
- **流量周期自动重置与历史趋势统计**：
  - `Client` 新增 `trafficReset`（`never|daily|weekly|monthly`）、`trafficResetDay` 与 `lastTrafficResetAt`，由后台调度器按 UTC 周期自动清零流量并恢复未过期账号。
  - 新增 `traffic_stats` 与 `node_uptime_stats` 轻量级小时聚合表，通过 `GET /api/overview/analytics?range=24h|7d|30d` 为概览页提供趋势图、平均在线率及 Top 节点/客户端排行。
- **数据备份、恢复与 3x-ui 迁移**：
  - `BackupService` 基于 SQLite `VACUUM INTO` 与 `acme/` 目录生成完整快照包，支持 PBKDF2-SHA256 + AES-256-GCM 加密导出与在线事务级恢复，并支持按日/周定时上传至 S3（SigV4）、WebDAV 或 Telegram。
  - 新增 `POST /api/migration/3x-ui`：解析 `x-ui.db` 导入 VLESS/VMess/Trojan/Shadowsocks 入站、客户端、历史流量与绑定关系。
- **告警通知与 Telegram Bot 运维**：
  - `NotifyService` 支持 Telegram / Webhook / SMTP 多通道推送节点离线恢复（含可配置的节点离线冷静期防抖，默认 60 秒）、内核异常退出、客户端 80%/100% 流量、ACME 证书续期失败/临期与异常登录告警。
  - `TelegramBotService` 通过长轮询提供管理员白名单鉴权的 `/status`、`/traffic`、`/restart`、`/renew`、`/sub` 运维指令。
- **安全与账号体验加固**：
  - 纯 Go RFC 6238 TOTP 两步验证、`AuditLog` 操作审计日志、自定义面板安全路径（`-base-path` / `MCUI_BASE_PATH` 及动态注入 SPA 基路径）、独立订阅监听端口（`-sub-addr` / `MCUI_SUB_ADDR`）、客户端 SubID 一键重置与订阅访问限流/日志。

### Phase 8：对标 3x-ui 进阶能力与生态集成（已完成）
- **订阅 Host 覆写与入站运维升级**：
  - 新增 `InboundHostRule` 模型与全套 CRUD/排序接口及前端抽屉，支持按入站配置多条 CDN/中转覆写规则（多地址展开、独立端口、安全层、SNI、Header、Path、ALPN、uTLS 指纹、AllowInsecure 与按订阅格式排除），并与入站自定义排序（`SortOrder`）联动输出订阅。
  - 支持入站跨节点一键克隆（可选复制客户端绑定与 Host 规则）与原子跨节点迁移（同步对账源/目标双节点）。
  - 开放 Xray 入站 `httpupgrade` 表单、`Sniffing`、`Sockopt` 与 VLESS/Trojan `Fallbacks` 可视化编排；开放客户端 `ClientInbound.FlowOverride`（含 `none` 强制清空）编辑。
- **节点侧实时探测与 REALITY Watch**：
  - Agent 新增 `/v1/probe/reality` 与 `/v1/probe/outbound` 探活端点，支持从节点本地网络测速 Xray / sing-box 出站（TCP / TLS / HTTP）以及 REALITY 目标每 10 分钟自动巡检、连续失败 3 次自动切换备用目标与候选扫描。
- **生态集成与双语体验**：
  - 新增 `APIToken` 分作用域鉴权（`admin` / `readonly` / `monitor`）与 OpenAPI 3.0 规范（`/api/openapi.json` 及设置页接口速查）。
  - 新增零外部依赖纯 Go RFC 4511 LDAP/LDAPS 目录同步服务及测试/手动/定时同步界面。
  - 支持前后端中英双语切换（含订阅 HTML 页 `?lang=zh|en`）与双栈 IPv4/IPv6 公网 IP 短期 ACME 证书签发与自动续期。
