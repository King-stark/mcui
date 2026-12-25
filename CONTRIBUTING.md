# 贡献指南

感谢你考虑为 MCUI 贡献代码！无论是修复 Bug、完善文档、优化前端交互，还是接入新的代理内核与协议，都欢迎通过 Issue 或 Pull Request 参与共建。

> [!IMPORTANT]
> 本项目采用 **[GNU General Public License v3.0 (GPL-3.0)](LICENSE)** 开源协议。向本仓库提交的代码或文档贡献，即表示你同意你的贡献按该协议条款进行许可与分发。

## 目录

- [开发环境要求](#开发环境要求)
- [代码仓库结构](#代码仓库结构)
- [本地开发与联调](#本地开发与联调)
  - [首次准备与快捷构建](#首次准备与快捷构建)
  - [前后端热更新联调](#前后端热更新联调)
- [测试与检查](#测试与检查)
- [扩展新的代理内核或协议](#扩展新的代理内核或协议)
- [编码规范与提交流程](#编码规范与提交流程)

---

## 开发环境要求

- **Go**：`1.26.12` 或更新的安全补丁版本（见 `go.mod`；构建与发布均要求纯 Go 静态编译 `CGO_ENABLED=0`）
- **Node.js & pnpm**：Node.js `22` 与 `pnpm` `10`（与 GitHub Actions 发布工作流及 `Dockerfile` 保持一致）
- **常用工具**：`make`、`git`；如需测试容器构建还需 Docker
- **可选内核二进制**：真实内核回归测试需要对应的 `xray`（同目录含 `geoip.dat`）、`sing-box`（`>= 1.12.0`）、Linux 下的 `mita` / `mieru` 二进制或 Tsubasa 官方 Linux 归档与 SHA-256

---

## 代码仓库结构

```text
mcui/
├── cmd/
│   ├── master/                 # mcui-master 入口（HTTP/WS 服务、内嵌 SPA、订阅、脚本分发）
│   └── agent/                  # mcui-agent 入口（反向隧道、LKG 恢复、Core 调度）
├── pkg/                        # Master 与 Agent 共享包
│   ├── proto/                  # 强类型通信模型与协议/内核枚举
│   ├── wsconn/                 # WebSocket -> net.Conn 适配器（承载 Yamux）
│   ├── crypto/                 # REALITY X25519、SS 2022 密钥校验与派生、哈希工具
│   ├── mieru/                  # Mieru Settings 解析与内置 Profile 校验
│   └── tsubasa/                # Tsubasa 入站设置、地址池与密码校验
├── internal/
│   ├── master/
│   │   ├── db/                 # 纯 Go SQLite (glebarez/sqlite + GORM) 与初始化种子
│   │   ├── model/              # 数据库实体模型
│   │   ├── service/            # 节点、内核目录、入站、客户端、鉴权与状态对账服务
│   │   ├── server/             # REST API 路由、会话鉴权、/install-agent.sh 生成、SPA fallback
│   │   ├── sub/                # 聚合订阅与单节点 Clash (Mihomo) YAML 渲染
│   │   ├── tunnel/             # Master 侧 Yamux 隧道会话管理
│   │   ├── hub/                # 前端 WebSocket 实时事件广播
│   │   └── dist/               # 前端静态资源嵌入目录（embed.go + .gitignore 生成物）
│   └── agent/
│       ├── config/             # Agent 本地配置文件读写（agent.json）
│       ├── core/               # Driver 接口、Manager 与各代理内核子驱动（xray / singbox / mita / tsubasa）
│       ├── sysinfo/            # 系统遥测、CPU 指数平滑采样与公网 IP 探测
│       └── tunnel/             # Agent 侧反向 WebSocket/Yamux 客户端
├── frontend/                   # React 19 + Ant Design 6 + Vite + TypeScript 前端
│   ├── public/                 # 内嵌静态图标资产（favicon.svg / favicon.ico / apple-touch-icon.png）
│   └── src/cores.ts            # 多内核能力注册表（驱动入站表单与 UI 展示）
├── docs/                       # 技术参考文档与开发路线图
├── compose.yaml                # Master Docker Compose 部署配置
├── compose.agent.yaml          # 独立节点配置，镜像使用 Dockerfile 的 --target agent
├── Dockerfile                  # 多阶段多架构容器构建
└── Makefile                    # 构建、占位资源与测试任务
```

---

## 本地开发与联调

### 首次准备与快捷构建

`internal/master/dist/embed.go` 使用 `//go:embed all:*` 嵌入前端构建产物。`.gitignore` 会忽略 `internal/master/dist/*`（仅保留 `.gitkeep` 和 `embed.go`），因此刚克隆仓库时若直接运行 `go test` 或 `go build ./cmd/master`，必须先准备静态文件或占位桩：

```bash
# 方式一：仅生成轻量级 HTML 占位桩（适合纯后端开发与跑 Go 单测）
make dist-stub

# 方式二：完整构建前端并静态编译 bin/mcui-master 与 bin/mcui-agent
make build
```

### 前后端热更新联调

1. **启动 Master 后端**（确保先执行过 `make dist-stub` 或 `make build-frontend`）：

   ```bash
   # 如需同时测试 Agent 下载或注册，可先编译好对应架构产物（或执行 make build-go）
   CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o bin/mcui-agent-linux-amd64 ./cmd/agent
   MCUI_ADMIN_USER=admin MCUI_ADMIN_PASS=admin123 go run ./cmd/master -addr :2053 -db ./data/mcui.db -bin-dir ./bin
   ```

2. **启动 Vite 开发服务器**：

   ```bash
   cd frontend
   pnpm install --frozen-lockfile
   pnpm run dev
   ```

   `frontend/vite.config.ts` 已配置将 `/api`（含 WebSocket）、`/sub`、`/dl`、`/install-agent.sh` 自动代理至 `http://127.0.0.1:2053`，浏览器直接访问 `http://localhost:5173` 即可联调。

---

## 测试与检查

提交代码前，请根据改动范围运行以下检查：

1. **Go 全量竞态测试**：

   ```bash
   make test
   ```

   `make test` 会先构建前端资源到 `internal/master/dist/`，再执行 `go test -race ./...`（覆盖 Agent 注册、内核状态对账、入站管理、流量汇总与订阅生成等端到端测试）。

2. **前端类型检查与构建**（涉及 `frontend/` 改动时必跑）：

   ```bash
   cd frontend
   pnpm run typecheck
   pnpm run build
   ```

3. **仅构建与测试 Agent**：

   ```bash
   go build ./cmd/agent
   go test ./internal/agent/...
   ```

4. **真实内核回归测试（可选）**：当修改了 `xray`、`sing-box`、`mita` 或 `tsubasa-tun` 配置渲染、启停控制或流量统计逻辑时，建议参照 [技术参考文档 · 开发构建与真实内核测试](docs/technical-reference.md#开发构建与真实内核测试) 在本地配合真实二进制验证。

5. **发布门禁**：发布标签触发的工作流会先运行 `go vet`、全项目竞态测试、Go 漏洞检查与前端类型检查，通过后才构建二进制或发布双架构镜像。维护 Go 依赖后也应运行 `govulncheck ./...`；不要仅凭依赖版本号或 npm 审计代替 Go 源码扫描。

发布标签支持稳定版本 `vX.Y.Z`，以及 `-alpha`、`-beta`、`-rc` 或带数字的预发布后缀（例如 `v1.0.0-rc.1`）。预发布标签不会更新 `latest`。

---

## 扩展新的代理内核或协议

MCUI 采用多内核插槽架构，接入新内核时通常需要协同修改以下位置：

1. **共享类型定义**：在 `pkg/proto/types.go` 添加新的 `CoreType` 与 `ProtocolType` 常量。
2. **Agent 驱动实现**：在 `internal/agent/core/<core>/` 下实现 `core.Driver` 接口（见 `internal/agent/core/driver.go`，包含 `Install`、`Uninstall`、`Start`、`Stop`、`Restart`、`ApplyState`、`CollectTraffic`、`RecentLogs`、`RestoreLKG`），并在 `cmd/agent/main.go` 将实例注册到 `core.NewManager(...)`。
   - 新驱动需确保配置校验失败时不影响已有可用服务（LKG 回滚），并注意不要在回滚时恢复已被撤回的用户凭据。
3. **Master 业务与订阅适配**：
   - `internal/master/service/core_service.go`：接入内核官方稳定版本列表抓取、校验摘要与下载链接解析；
   - `internal/master/service/inbound_service.go`：补充入站参数与内核/协议兼容性校验；
   - `internal/master/sub/`：如需支持聚合订阅或单节点 Clash 配置导出，补充对应的链接格式与 `clash.go` 渲染逻辑。
4. **前端能力注册**：在 `frontend/src/cores.ts` 中新增对应的 `CoreDescriptor`，并在 `frontend/src/InboundsPage.tsx`（及按需在其他页面）补全结构化表单或沿用通用 JSON 模式。

---

## 编码规范与提交流程

- **纯 Go 静态编译约束**：请勿引入依赖 CGO 的第三方库，确保 Master 与 Agent 在 `CGO_ENABLED=0` 下可顺利交叉编译至 `linux/amd64` 与 `linux/arm64`。
- **代码风格与严谨性**：
  - Go 代码提交前使用 `gofmt` 格式化；遵循项目现有分层（`server` 负责 HTTP 解析与鉴权，`service` 负责业务与持久化，`core` 负责执行与守护）。
  - TypeScript 代码开启了 `strict`、`noUnusedLocals`、`noUnusedParameters` 等检查（见 `frontend/tsconfig.json`），请勿留有未使用的变量或绕过类型检查。
  - 若扩展配置或脚本参数，请尽量在受影响模块补充单元测试，不要削弱已有测试断言。
- **提交与 PR 规范**：
  - 建议按功能拆分为清晰、独立的小提交；Commit 信息推荐使用 Conventional Commits 风格（例如 `feat(sub): ...`、`fix(agent): ...`、`docs: ...`、`test: ...`）。
  - 涉及新增入站字段、部署方式或对外行为变化时，请同步更新 [README.md](README.md) 或 [docs/technical-reference.md](docs/technical-reference.md)。
  - Pull Request 中请简要说明修改背景、实现思路以及本地执行的验证命令和结果。
