<div align="center">
  <img src="frontend/public/favicon.svg" width="84" height="84" alt="MCUI Logo" />
  <h1>MCUI</h1>
  <p><strong>Lightweight Distributed Multi-Node Network & Core Orchestration Panel</strong><br />Master + Zero-Port Agent Architecture · Pure Go Static Binaries · On-Demand Core Slots</p>
  <p>
    <a href="https://github.com/hurried9326/mcui/releases"><img src="https://img.shields.io/github/v/release/hurried9326/mcui?style=flat-square&color=2563eb" alt="Release" /></a>
    <a href="https://github.com/hurried9326/mcui/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/hurried9326/mcui/ci.yml?branch=master&style=flat-square&label=CI" alt="CI" /></a>
    <img src="https://img.shields.io/github/go-mod/go-version/hurried9326/mcui?style=flat-square&color=0284c7" alt="Go Version" />
    <img src="https://img.shields.io/badge/platform-linux%20amd64%20%7C%20arm64-0ea5e9?style=flat-square" alt="Platform" />
    <a href="LICENSE"><img src="https://img.shields.io/github/license/hurried9326/mcui?style=flat-square&color=475569" alt="License" /></a>
  </p>
  <p>
    <a href="README.md">简体中文</a> · <strong>English</strong>
  </p>
  <p>
    <a href="#core-features">Features</a> ·
    <a href="#one-click-master-install">One-Click Install</a> ·
    <a href="#docker-compose-deployment">Docker Master</a> ·
    <a href="#docker-agent">Docker Agent</a> ·
    <a href="#quick-start">Quick Start</a> ·
    <a href="#build-and-test-from-source">Build</a> ·
    <a href="#documentation">Docs</a> ·
    <a href="#disclaimer">Disclaimer</a>
  </p>
</div>

---

## Architecture Overview

MCUI cleanly separates the control plane from the data plane. Managed nodes initiate a single outbound encrypted tunnel to the Master—**no extra management port is opened on any node**. Third-party network core runtimes are never bundled with the Agent; instead, administrators install them on demand per node via Core Slots with automatic SHA-256 verification and smoke testing.

```mermaid
flowchart LR
    U["Browser / Sub Clients / Telegram"] -->|"HTTPS / WebSocket"| M

    subgraph Master["Control Plane"]
        M["mcui-master"]
        DB["SQLite + ACME Certs"]
        M --- DB
    end

    subgraph Node["Managed Node (Zero Listening Ports)"]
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

    A -->|"Outbound WS + Yamux Reverse Tunnel"| M
```

> Multiple isolated Agent instances can run on the same host via `--service mcui-agent-<suffix>`.

## Core Features

| Area | Highlights |
| --- | --- |
| **Dual Static Binaries** | Pure Go (`CGO_ENABLED=0`) builds: only `mcui-master` (embedded SPA + Admin API + aggregated subscriptions) and `mcui-agent` (stateless executor), with zero glibc dependency. |
| **Zero-Port Agent** | Agents establish an outbound WebSocket + `Yamux` bidirectional multiplexed tunnel to Master, working naturally behind NAT and firewalls. |
| **On-Demand Core Slots** | Fresh Agents ship without any third-party core runtime. Administrators can install, verify (SHA-256), and smoke-test cores on demand. |
| **Global Clients & Subscriptions** | Define a client once across nodes and cores with unified quotas, expiry dates, and scheduled resets. Click **Traffic / Quota** to view 24-hour, 7-day or 30-day trends and interval breakdowns. Resetting counters preserves traffic history. |
| **[Subscriptions](docs/technical-reference.md#订阅中心)** | Follow client bindings or combine individual inbounds, groups and remote feeds. Preview six formats and share a separate URL or reuse the original one. |
| **Observability & Hardening** | Time-series traffic trends, backups & `3x-ui` migration, multi-channel alerts, Telegram Bot commands, 2FA, scoped API tokens, LDAP sync, and dual-stack IP certificates. |
| **Modern Bilingual UI** | React 19 + Ant Design 6 + TypeScript with instant EN/ZH switching, theme customization, WebSocket live updates, and fast initial load. |

### Supported Cores & Protocols

| Core Slot | Protocols / Transports | Notes & Limitations |
| --- | --- | --- |
| **Xray-core** | `VLESS` (`REALITY`, optional `VLESS Encryption`, `Fallbacks`), `Trojan` (with `Fallbacks`), `VMess`, `Shadowsocks` (incl. `SS 2022`), `SOCKS5`; transports `TCP` / `WS` / `gRPC` / `XHTTP` / `HTTPUpgrade` | Visual editor for `Sniffing`, `Sockopt`, and **REALITY Watch** health probing with automatic target failover. |
| **sing-box** (`>= 1.12.0`) | `Hysteria 2` (with Salamander settings & port-range guide), `TUIC v5`, `AnyTLS`, `VLESS` (`REALITY` / Vision), `Shadowsocks 2022` (optional `ShadowTLS v3`), `Trojan`, `VMess`, `NaiveProxy`, `SOCKS5` | Defaults to `hurried9326/singbox_v2ray_api` releases (official upstream is also selectable; upstream estimates inbound traffic via connection snapshots and cannot enforce per-user quotas). Supports auto-generated self-signed certs for quick testing. |
| **Mieru (`mita`)** | `TCP` / `UDP` with port ranges | Built-in performance and parameter presets (including custom mode). Instance-level sharing and traffic accounting limitations apply; see docs. |
| **Tsubasa (`tsubasa-tun`)** | Multi-user UDP tunnel (port ranges, FEC, Streams, optional dual stack) | The form follows the installed version: rc.3 has basic settings, 300/301 add IPv6 and peer traffic, and 310 adds reorder depth, connection window and a local control API. Upgrade clients with the server for 310; older peers cannot connect. Requires TUN. One server per node, up to 64 clients; download `yamabiko.toml` for first use. No per-user accounting; changing users restarts the core. |

> [!WARNING]
> **[SOCKS5 Authenticated Inbound](docs/technical-reference.md#socks5-认证入站)** (Xray / sing-box) is unencrypted by design. Use it only over trusted networks or inside an encrypted tunnel.

### More Capabilities

- **Routing & Outbounds (Xray / sing-box)**
  - Inspired by the `3x-ui` orchestration model, manage Xray `outbounds` per node: `freedom`, `blackhole`, `VLESS`, `VMess`, `Trojan`, `Shadowsocks`, `Hysteria2`, `WireGuard`, `SOCKS`, `HTTP`, `DNS`, `Loopback`, and `dialerProxy` outbound chaining.
  - Convert single share links to JSON/form, batch-import Base64 subscriptions or panel nodes, and run **node-side TCP / HTTP outbound connectivity and latency checks**.
  - Supports `RoutingBasic` rule toggles, `Balancers` + `Observatory` / `BurstObservatory`, and `DNS` / `FakeDNS`.
- **Global Clients & Aggregated Subscriptions**
  - Per-inbound VLESS **`FlowOverride`** and automatic daily / weekly / monthly traffic quota resets.
  - **Multiple Host Override Rules per inbound** (multiple ingress endpoints, per-host ports, SNI, Header, Path, ALPN, and format filtering), with custom inbound ordering reflected directly in subscription output.
  - Default subscription endpoint `/sub/{subId}`, customizable sub-path (`-sub-path` / `MCUI_SUB_PATH` or panel settings), dedicated subscription domain/port (`-sub-addr` / `MCUI_SUB_ADDR`), bilingual browser status page, automatic format detection by request headers, one-click SubID reset, rate limiting, access logs, and single-node share link / Clash (Mihomo) YAML switching.
  - **Subscriptions** supports region, protocol and name filters, sorting, ordered regex renames, regional flags, Clash / Mihomo and sing-box templates, and Clash YAML overrides including optional `sniffer` (TLS/HTTP/QUIC ports) and `dns.fake-ip-filter` (up to 256 domains, including `*.` and `+.` patterns). Use groups to bulk-select inbounds when editing a client. Groups do not automatically grant access.
  - Explicitly select `?format=surge`, `?format=loon` or `?format=qx` for compatible node lists without rules or policy groups. Auto-detection is unchanged.
- **Observability, Backups & Security Hardening**
  - **Public status page**: Off by default. Publish selected server aliases, ordering (move up/down), optional metrics, layout and theme at `/status?lang=en`, featuring a health summary banner, segmented node strip, threshold-colored metric bars and UTC snapshot timestamp with zero external dependencies.
  - **Overview action items**: Filter offline nodes, core errors, quota warnings, expiring clients and certificate issues. Jump directly to the affected node, client or certificate.
  - **Server inventory**: Manage regions, tags, providers, billing, renewal dates and monthly host traffic budgets. View action items or enable renewal and quota notifications. Budgets do not suspend service.
  - **Performance history**: View CPU, memory, disk and network rate charts in node details and configure global retention (1–365 days).
  - **Trends & Uptime**: Lightweight SQLite time-series rollup powering `24h / 7d / 30d` traffic charts (Y-axis ticks, empty states, hover tooltips), average uptime, and Top Nodes / Top Clients rankings with inline share bars and quick navigation.
  - **Certificates & quick DNS**: Save named Cloudflare API tokens on Master and select one for DNS-01. Optionally create DNS-only A / AAAA records for a single hostname using a deployment node’s public IPs before issuing and deploying. Existing records are not overwritten. Staging also writes live DNS.
  - **Backups & `3x-ui` Migration**: One-click export/restore of `SQLite VACUUM INTO` + `ACME` certificate bundles (optional AES-256-GCM encryption), scheduled backups to S3 (R2 / MinIO / AWS), WebDAV, or Telegram, plus one-click `x-ui.db` import for inbounds and clients.
  - **Alerting & Telegram Bot**: Telegram Bot, Webhook (HMAC-SHA256 signed), and Email (SMTP) alerts for node offline/recovery (configurable cooldown to prevent flapping), core crashes, 80% / 100% client quota, REALITY failover, certificate expiry/renewal failures, and suspicious logins; optional interactive Bot commands (`/status`, `/traffic`, `/restart`, `/renew`, `/sub`).
  - **Auth, API & Dual-Stack IP Certs**: 2FA (TOTP RFC 6238), **scoped API tokens** (`admin` / `readonly` / `monitor`), built-in **OpenAPI 3.0 spec** (`/api/openapi.json`), pure Go **LDAP / LDAPS** scheduled user sync, admin audit logs, custom panel base path (`-base-path` / `MCUI_BASE_PATH` or settings), and automated **dual-stack IPv4 + IPv6 short-lived certificate** issuance and renewal.
- **Modern Lightweight Frontend (EN / ZH)**
  - Built with React 19 + Ant Design 6 + React Router + TanStack Query + TypeScript, with embedded vector Favicon / ICO / Apple Touch Icon and unified branding (also inlined on the subscription status page).
  - Speed optimizations: in-memory gzipped static assets, icon `ETag` `304`, long-term vendor chunk caching, lazy-loaded routes and heavy panels, parallel boot prefetch with hover preload, and reduced node polling while WebSocket is connected.
  - UX polish: light / dark / system theme, flat vs. subtle elevated style, 6 color palettes (pre-hydrated tokens to avoid flash on reload; charts, progress bars, semantic colors, and browser `theme-color` stay synced), branded splash & skeletons, WebSocket live status, URL-persisted tabs & filters, non-wrapping tables with ellipsis and fixed action columns, overflow `More` menus for destructive actions, form/JSON dual-mode inbound editor, quick enable/sort/clone/migrate, REALITY Watch target scanner, quick node drawer editing, and unsaved routing change guards (sidebar navigation & `beforeunload`).
- **Smooth Telemetry & Recovery**
  - Agents report smoothed CPU, memory, disk, network, and traffic deltas, and maintain a local LKG (Last Known Good) config for fast recovery across restarts.

## Supported Systems & Architectures

| Component | OS / Init System | Notes |
| --- | --- | --- |
| **CPU Architectures** | `linux/amd64` (`x86_64`), `linux/arm64` (`aarch64`) | Master and Agent are statically compiled (`CGO_ENABLED=0`) without glibc dependency. |
| **Master Panel** | Docker / modern 64-bit Linux | Multi-arch image based on `alpine:3.22`, or run the static binary directly. |
| **Agent (`systemd`)** | Debian 11/12/13, Ubuntu 20.04/22.04/24.04, RHEL family (CentOS / AlmaLinux / Rocky Linux / Fedora), Arch Linux, openSUSE, etc. | Managed automatically as `mcui-agent.service`. |
| **Agent (`OpenRC`)** | Alpine Linux | Managed automatically via `/etc/init.d/mcui-agent` (BusyBox `wget` compatible, auto-installs `ca-certificates` if missing, supervised with `supervise-daemon`). |
| **[Agent (Docker)](#docker-agent)** | Linux + Docker Compose v2 | Standalone image with host networking. |
| **Agent (Other)** | Non-`systemd` / non-`OpenRC` | The installer downloads the binary and writes `/etc/mcui-agent/agent.json`; manage startup externally. |

- **Multiple Agents per Host**: Configure an "Agent service name suffix" under **Add Node → Advanced** or inside the **Agent Commands** dialog (automatically prefixed with `mcui-agent-` and persisted). Passing `--service mcui-agent-<suffix>` isolates binaries, configs, data directories, system services, and Hysteria 2 port-range forwarding rules.
- **Node Installer Prerequisites**: `root` access and `curl` or `wget`; valid root certificates (`ca-certificates`) are required for HTTPS connections to Master, public IP detection, and remote core downloads.

## One-Click Master Install

Run as `root` on a `systemd`-based Linux `amd64` or `arm64` server:

```bash
curl -fsSL https://raw.githubusercontent.com/hurried9326/mcui/master/scripts/install-master.sh -o /tmp/mcui-install.sh
bash /tmp/mcui-install.sh install
```

The interactive wizard supports custom ports, automated domain or public IP certificates, existing certificates, manual reverse proxy, **automatic Caddy reverse proxy**, and optional local Agent installation:

| TLS / Proxy Option | Details |
| --- | --- |
| **Automatic Caddy Reverse Proxy** | Reuses an existing Caddy instance via an isolated `/etc/caddy/conf.d/mcui.caddy` snippet (checks for domain conflicts and validates config before writing—never overwrites existing sites). Otherwise installs Caddy via the OS package manager, manages `caddy.service`, and automates Let's Encrypt issuance and renewal. Requires public ports `80` and `443` to be free. |
| **acme.sh Auto-Issuance** | Uses an isolated `acme.sh` setup with a `systemd` renewal timer. `HTTP-01` requires port `80` to be reachable and free; Cloudflare `DNS-01` requires an API token with Zone Read and DNS Edit permissions. Public IP certificates expire in ~6 days, so keep auto-renewal active. |

> Open the panel port in your firewall and cloud security group. After installation, run `mcui` to manage the service, upgrade, change ports, and inspect certificates. See [Technical Reference (ZH) · One-Click Master Install](docs/technical-reference.md#主控一键安装) for paths, maintenance, and caveats.

## Docker Compose Deployment

The repository ships **[`compose.yaml`](compose.yaml)** using the pre-built multi-arch image `ghcr.io/hurried9326/mcui:${MCUI_IMAGE_TAG:-v1.3.0}` with persistent volume `mcui-data:/data`.

> The default image tag is `v1.3.0`. Set `MCUI_IMAGE_TAG=latest` or pin a specific release (e.g., `v1.5.0`) in `.env`.

1. Ensure Docker Engine and Docker Compose v2 are installed, and save the following as [`compose.yaml`](compose.yaml) in your deployment directory (or reuse the file from the repository root). By default, Compose binds the backend HTTP port only to `127.0.0.1:2053` for a local HTTPS reverse proxy:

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
2. Optionally create a `.env` file alongside `compose.yaml`:

   ```dotenv
   MCUI_PORT=2053
   # Optional: override image tag (defaults to v1.3.0)
   # MCUI_IMAGE_TAG=latest
   # Optional: applied only on first database initialization; randomized if omitted
   # MCUI_ADMIN_USER=custom_user
   # MCUI_ADMIN_PASS=custom_pass
   # Optional: trust a proxy container by its fixed IP (replace the example address)
   # MCUI_TRUSTED_PROXIES=127.0.0.1/32,::1/128,172.18.0.5
   ```

3. Pull the image and start Master (omit `-f compose.yaml` when already inside that directory):

   ```bash
   docker compose -f compose.yaml up -d
   docker compose -f compose.yaml logs -f master
   ```

4. Point a trusted HTTPS reverse proxy at `127.0.0.1:2053` and access the panel via `https://your-panel-domain`:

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
> - If admin environment variables are unset on first startup, Master generates a random **8-character username** and **12-character password** and prints them once in startup logs (`docker compose logs master`). Change them after logging in; image upgrades never overwrite existing credentials.
> - The Master image does not automatically trust the Docker gateway or subnet by default. For host proxies (Caddy, Nginx or cloudflared), choose **Add gateway** only if traffic arriving from the IPv4 bridge gateway comes exclusively from trusted proxies. In **Settings → Account & Security** (`/settings?tab=security`), choose **No**, **Add gateway**, or **Add subnet**. Saving takes effect immediately. **No** disables automatic additions and preserves entries from `MCUI_TRUSTED_PROXIES` or `-trusted-proxies`.
> - Choose **Add subnet** only if you trust every device on the subnet. If direct connections also appear to come from the gateway, choose **No** and trust only the actual proxy IP to prevent clients from spoofing forwarded headers.

<details>
<summary><strong>Expand for Docker notes & reverse-proxy troubleshooting</strong></summary>

- **Data & Networking**: The database lives in the named volume `mcui-data` and persists across restarts and upgrades; stop with `docker compose -f compose.yaml down`. Make sure managed nodes can reach the panel over HTTPS.
- **Reverse proxies and Cloudflare Tunnel** If your proxy runs in another container, add its fixed IP to `MCUI_TRUSTED_PROXIES` and recreate the Master container. This also works with older images, undetected gateways, or proxies on other networks. Master ignores `X-Forwarded-Proto` from untrusted sources, which can cause the installer to generate HTTP URLs and enrollment to fail with `enroll rejected: endpoint not found` after an HTTPS redirect. Run `curl -fsSL https://panel.example.com/install-agent.sh | grep DEFAULT_MASTER_URL` and check for `https://`. For existing Agents, update `masterUrl` in `/etc/mcui-agent/agent.json` and restart `mcui-agent`.
- **Data Directory Permissions**: [`docker-entrypoint.sh`](docker-entrypoint.sh) adjusts `/data` ownership to `10001:10001` when needed and drops privileges via `su-exec` to run `mcui-master` as non-root (`10001`), supporting both named volumes and host bind mounts (e.g., `./data:/data`). On storage backends that disallow container `chown` (e.g., NFS with `root_squash`), temporarily set `user: "0:0"` and `entrypoint: ["./mcui-master"]`, or pre-`chown` the host directory to `10001:10001` and run with `user: "10001:10001"`.
- **Self-Built / Fork GHCR Notice**: After publishing an image from a fork to GHCR for the first time, set the `mcui` package visibility to **Public** in GitHub Packages so servers can pull without authentication.

</details>

## Docker Agent

Advanced users can run the standalone Agent on **Linux amd64 / arm64** with Docker Engine and Compose v2. No local Master or system service is required. As `root`, use a dedicated directory:

```bash
mkdir -p /opt/mcui-agent && cd /opt/mcui-agent
umask 077
curl -fsSLo compose.yaml https://raw.githubusercontent.com/hurried9326/mcui/master/compose.agent.yaml
mkdir -m 700 agent-config
vi agent-config/agent.json
```

Paste the initial JSON from **Nodes & Cores → Add Node → Agent Commands → Docker Compose deployment (advanced)**. On older panels, enter `{"masterUrl":"https://panel.example.com","enrollToken":"REPLACE_ME"}` using the Master URL reachable from this node and the single-use `--token` value from the install command. Do not run the script.

The [Compose file](compose.agent.yaml) uses `ghcr.io/hurried9326/mcui-agent:latest`. **Until the first stable release with this image**, set `MCUI_AGENT_IMAGE_TAG` in `.env` to a published Agent prerelease tag, or run `docker build --target agent -t ghcr.io/hurried9326/mcui-agent:local .` from the source root on this host and set `MCUI_AGENT_IMAGE_TAG=local`. Older releases have no Agent image.

```bash
chmod 600 agent-config/agent.json
docker compose up -d
docker compose logs -f agent
```

- **Networking:** Cores bind directly to host ports. Allow required inbound traffic in the host firewall; no management port is published. The default container has neither `NET_ADMIN` nor TUN access. Use a native installation for automatic port hopping or Tsubasa unless you manage the extra host permissions yourself.
- **Upgrades:** Enrollment replaces `agent-config/agent.json` with persistent credentials. **Never overwrite or share it.** Keep this directory and the `agent-data` volume. Adjust the tag as needed and run `docker compose pull && docker compose up -d` for published images, not the panel updater or host scripts. `docker compose down` removes the container; omit `-v` to keep data.

## Quick Start

### 1. Run Binaries Directly (Without Docker)

Start a pre-built or locally compiled Master binary (listens on `127.0.0.1:2053` by default behind a local HTTPS reverse proxy; for direct TLS termination, pass `-addr :2053 -tls-cert <cert> -tls-key <key>`; initial credentials are printed to startup logs):

```bash
./bin/mcui-master -db ./data/mcui.db -bin-dir ./bin
```

### 2. Four-Step Panel Workflow

1. **Add a Node & Install Agent** (native installation below; for containers use [Docker Agent](#docker-agent) instead)
   - Go to **Nodes & Cores** (`/nodes`), click **Add Node**, and run the generated command as `root` on the target server to install the Agent and establish a zero-port reverse tunnel.
   - **One-Click Agent Update**: Master polls GitHub Releases periodically (toggle `-alpha` pre-releases in **Settings**, or trigger a manual check). When an update is available on a self-update-capable node, click **Update Agent** on the node card, overview matrix, or node drawer to download, verify SHA-256, and restart over the encrypted tunnel.
   - **Batch Agent Update**: Click **Batch Update** to pre-select all online, self-updatable nodes with available updates. Search filters never clear other selections. Track progress, inspect errors, and retry eligible failures; leaving the page does not cancel accepted jobs.
   - **Upgrading Legacy Agents**: If the UI stays stuck on "Updating", inspect `journalctl -u mcui-agent -n 60` on the node. If it logs `binary applied` while still reporting the old version, run `systemctl restart mcui-agent` (substitute the custom service name if applicable). Even after a timeout, failure banners clear automatically once the target version checks in.
   - Copy manual `update` / `uninstall` commands from the node card's **Commands** dialog (or run `/install-agent.sh update|uninstall`). Toggle **Disable TLS verification (`insecure`)** for self-signed Master certificates. See [Technical Reference (ZH) · Agent Deployment](docs/technical-reference.md#agent-部署与命令行参数).
   - **Mobile Node Drawer**: Tapping a node card displays the name and online badge at the top, with Edit, Inbounds, Force Sync, and Delete placed below; tap the close button to return to the list.
2. **Install Core Runtimes**
   - Open an online node drawer (`/nodes/:id`) and install a version in its **Core Slots** (Tsubasa lists `v1.0.0-rc.3+` pre-releases and stable builds; other cores list stable releases).
   - Freshly installed cores stay **Pending Configuration** (stopped) until a valid inbound is enabled (Mieru and Tsubasa also require at least one active bound client).
3. **Configure Inbounds & Routing**
   - Open **Inbounds** (`/inbounds`), pick a node and installed core, and configure using **Form** or **JSON** mode. Toggle inbounds directly from the list and reset filters in one click.
   - Choose the default connection IP per inbound (IPv4 by default, or IPv6) for share links and subscriptions, or switch it inline beside the enable toggle.
   - For key generation rules, SS 2022 single/multi-user behavior, Mieru sharing limits, and Clash compatibility, see [Technical Reference (ZH) · Inbound Protocols](docs/technical-reference.md#入站协议与参数) (plus [SOCKS5](docs/technical-reference.md#socks5-认证入站) and [Tsubasa](docs/technical-reference.md#tsubasa-多用户隧道)).
   - For split routing, external outbounds, or multi-node outbound chains, visit **Routing & Outbounds** (`/routing`) for Xray or sing-box (or jump from the node's Core Slot). See [Technical Reference (ZH) · Multi-Core Routing](docs/technical-reference.md#多内核路由与出站入口).
4. **Create Clients & Distribute Subscriptions**
   - Visit **Clients** (`/clients`) to create accounts and bind inbounds across nodes and cores (supports select-all / clear-all).
   - Resets and renewals preserve manual holds. Master migrates the database automatically. Review disabled accounts marked **Unknown hold** after upgrading and turn on **Allow access** where appropriate. Quota, expiry and LDAP still apply.
   - Copy the aggregated subscription URL (default `/sub/{subId}`, customizable sub-path; supports `?format=raw`, `?format=clash`, `?format=singbox`, `?format=info`, plus a bilingual status page when opened in a browser) or scan the QR code. Click the QR icon in Clients to open **Node links** by default and copy individual links, Clash YAML or Yamabiko TOML where available. Switch to **Formats** to search entries, compare output counts and see why nodes were omitted. The QR code and copied URL follow the selected subscription format.
   - **Optional: distribute different profiles.** Open **Manage profiles** from a client. Follow all authorized inbounds or pick individual inbounds and groups. Share `/sub/p/{shareId}` or a QR code. Setting a default makes the original client URL use that profile too. Disabling the default returns no nodes there; unsetting it restores all authorized inbounds. Resetting SubID invalidates all previous URLs.
   - **Optional: Clash / Mihomo routing.** Select **Set routing** in the profile list or **Routing & templates** in the editor. Choose LAN/mainland bypass or ACL4SSR Lite/Standard, preview the draft, then **Save and share** the Clash / Mihomo URL. Add regional test groups, custom groups or remote rule sets as needed. Rule URLs are visible to subscribers and fetched by their clients; use only trusted public URLs.
   - **Optional: include remote feeds.** Save a public HTTPS URL under **Subscriptions → Remote subscriptions**, then select the feed in a profile. Refresh manually. URI/Base64 feeds supply raw links and Clash `proxies` supply Clash/Mihomo output; no cross-format conversion. Only redistribute trusted feeds with permission. Upstream credentials and traffic are independent of local quotas.
   - The desktop sidebar stays in place as you scroll. Open **Settings** (`/settings`) at the bottom of the sidebar or mobile menu to change the panel appearance and admin credentials.

## Build and Test from Source

```bash
# Build Master (with embedded frontend) plus linux/amd64 and linux/arm64 Agents
make build

# Build versioned deployment artifacts (bin/mcui-master & bin/mcui-agent-linux-{amd64,arm64})
make build VERSION=vX.Y.Z

# Run full race tests (end-to-end: enroll -> core install -> inbound push -> traffic -> sub)
make test
```

- **Agent-only build & test**: `go build ./cmd/agent` and `go test ./internal/agent/...`.
- **Version injection**: Both Master and Agent expose `-version`, injected automatically by GitHub Releases and GHCR builds (local builds without injection report `dev`; pass `--build-arg AGENT_VERSION=vX.Y.Z` for manual Docker builds). Upgrading the Master image does not automatically upgrade deployed Agents—use **Update Agent** or the manual command for native nodes, and replace the Agent image for containers.
- **Real-core integration tests & internals**: See [Technical Reference (ZH) · Build & Real-Core Tests](docs/technical-reference.md#开发构建与真实内核测试) for running tests against local `xray`, `sing-box`, `mita`/`mieru`, or official Tsubasa binaries, plus config validation, LKG rollback, and telemetry smoothing details.

## Documentation

> Note: The linked deep-dive documents below are currently written in Simplified Chinese.

| Document | Description |
| --- | --- |
| **[Technical Reference](docs/technical-reference.md)** | Detailed inbound parameters, subscription & Clash compatibility, Agent installer & CLI flags, core lifecycle & telemetry, and real-core tests. |
| **[Contributing Guide](CONTRIBUTING.md)** | Dev environment setup, repository layout, frontend/backend workflow, adding a new core, and commit guidelines. |
| **[Development Roadmap](docs/development-roadmap.md)** | Architecture principles and phased roadmap. |
| **[v1.0.0 Audit & Fix Report](docs/v1.0.0-audit-report-2026-11-29.md)** | Issue list, fix scope, and verification results from the v1.0.0 review. |
| **[Pre-Release Security Review (2026-11-29)](docs/security-review-2026-11-29.md)** | Identified findings, preconditions, remediation guidance, and verification status. |

## Acknowledgments

MCUI draws inspiration from the following open-source projects:

- **[MHSanaei/3x-ui](https://github.com/MHSanaei/3x-ui)**: Panel UX, centralized client management approach, and frontend stack choices.
- **[ike-sh/NoBrand-OneClick](https://github.com/ike-sh/NoBrand-OneClick)**: Mieru (`mita`) inbound profile presets and traffic mode design.

## Disclaimer

> [!IMPORTANT]
> By downloading, cloning, deploying, running, or otherwise using this project (including its source code, pre-built binaries, container images, scripts, and documentation), you acknowledge that you have read, understood, and agreed to all terms below. If you do not agree, stop using this project immediately and delete all related files.

1. **Educational & Lawful Use Only**: This open-source software is a self-hosted server and network orchestration tool (the default Agent ships with zero bundled third-party network cores). It is provided strictly for personal learning, research, technical exchange, and authorized intranet operations or network engineering testing, and may only be used for lawful and compliant purposes.
2. **Legal Compliance & Sole Responsibility**: Users must understand and strictly comply with all applicable laws, regulations, and policies in their own jurisdiction, the server hosting jurisdiction, transit jurisdictions, and any destination jurisdiction. All legal liability and consequences arising from using, deploying, distributing, or configuring this project rest solely with the user.
3. **Prohibited Activities**: You must not use this project for cyberattacks, exploitation, unauthorized scanning or penetration testing, data theft, illegal access, interception/hijacking, bypassing access controls or security/regulatory restrictions, spam, malicious forwarding, disrupting network operations, intellectual property or privacy infringement, or any other unlawful, abusive, or unauthorized activity.
4. **No Network Service & No Endorsement**: This project provides management panel source code and orchestration tooling only. It does not offer, sell, distribute, or operate any servers, access nodes, forwarding infrastructure, remote config services, or content. The authors and contributors are not affiliated with, do not review or control, and do not endorse any third-party instances, nodes, subscriptions, modified forks, third-party builds/images, or services operated using this project.
5. **Provided "AS IS" Without Warranty**: To the maximum extent permitted by applicable law, this project is provided "AS IS" and "AS AVAILABLE," without warranties of any kind—express, implied, or statutory—including but not limited to warranties of merchantability, fitness for a particular purpose, non-infringement, security, reliability, accuracy, completeness, absence of vulnerabilities or defects, or continued maintenance and updates.
6. **Limitation of Liability**: To the maximum extent permitted by applicable law, under no legal theory (contract, tort including negligence, strict liability, or otherwise) shall the authors or contributors be liable for any direct, indirect, incidental, special, punitive, consequential, or exemplary damages arising out of or relating to the download, installation, use, misuse, inability to use, or reliance on this project—including without limitation data loss or corruption, system failure, service interruption, business or profit loss, reputational harm, account or asset suspension, costs, security incidents, or legal disputes—even if advised of the possibility of such damages.
7. **Third-Party Components & External Services**: This project may interact with, download, or invoke third-party open-source cores and external services (e.g., `Xray-core`, `sing-box`, `Mieru`, `Tsubasa`, ACME certificate authorities, DNS/cloud providers, Telegram, LDAP/SMTP/S3/WebDAV). Those components and services are independently maintained and governed by their own licenses and terms of service; this project assumes no responsibility for their legality, security, reliability, or changes.
8. **Configuration & Security Risk Assumption**: Network management software involves elevated privileges, exposed ports, stored credentials, cryptographic settings, and transport security (e.g., enabling unencrypted `SOCKS5`, disabling TLS verification, exposing admin ports, weak passwords, misconfigured routing, or unpatched vulnerabilities). Deployment, hardening, and operational security are solely the user's responsibility.
9. **No Professional Advice & Right to Modify**: Documentation, example configs, and notes in this repository are for technical reference only and do not constitute legal, compliance, or commercial advice. The authors reserve the right to modify, suspend, or discontinue the project and to revise this disclaimer at any time; continued use constitutes acceptance of the updated terms.
10. **Severability & Relationship to License**: If any provision of this disclaimer is held invalid or unenforceable by a court or authority of competent jurisdiction, it shall be narrowed or severed to the minimum extent necessary without affecting the remaining provisions. This disclaimer supplements the warranty disclaimer and limitation of liability provisions in the [GNU General Public License v3.0 (GPL-3.0)](LICENSE) (including Sections 15–17 and permitted supplemental disclaimers under Section 7) without altering the license rights granted therein.

## License

Released under the **[GNU General Public License v3.0 (GPL-3.0)](LICENSE)**.
