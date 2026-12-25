package server

import (
	"net/http"

	"github.com/hurried9326/mcui/internal/master/model"
)

func buildOpenAPISpec() map[string]any {
	pathParam := func(name, schemaType, desc string) map[string]any {
		return map[string]any{
			"name":        name,
			"in":          "path",
			"required":    true,
			"description": desc,
			"schema":      map[string]any{"type": schemaType},
		}
	}
	queryParam := func(name, schemaType, desc string) map[string]any {
		return map[string]any{
			"name":        name,
			"in":          "query",
			"required":    false,
			"description": desc,
			"schema":      map[string]any{"type": schemaType},
		}
	}
	jsonRefBody := func(schemaRef string, required bool) map[string]any {
		schema := map[string]any{"type": "object"}
		if schemaRef != "" {
			schema = map[string]any{"$ref": "#/components/schemas/" + schemaRef}
		}
		return map[string]any{
			"required": required,
			"content": map[string]any{
				"application/json": map[string]any{"schema": schema},
			},
		}
	}
	multipartBody := func(desc string) map[string]any {
		return map[string]any{
			"required":    true,
			"description": desc,
			"content": map[string]any{
				"multipart/form-data": map[string]any{
					"schema": map[string]any{"type": "object"},
				},
			},
		}
	}

	type opOpts struct {
		summary     string
		tag         string
		scope       string // "public" | "session" | "monitor" | "readonly" | "admin"
		bodyRef     string
		hasBody     bool
		bodyOpt     bool
		multipart   string
		params      []map[string]any
		respDesc    string
		successCode string
		binaryResp  bool
		extraStatus map[string]any
	}

	makeOp := func(o opOpts) map[string]any {
		okResp := map[string]any{"description": "Success envelope `{success, msg, obj}`"}
		if o.respDesc != "" {
			okResp["description"] = o.respDesc
		}
		if o.binaryResp {
			okResp["content"] = map[string]any{
				"application/octet-stream": map[string]any{
					"schema": map[string]any{"type": "string", "format": "binary"},
				},
			}
		} else {
			okResp["content"] = map[string]any{
				"application/json": map[string]any{
					"schema": map[string]any{"$ref": "#/components/schemas/APIEnvelope"},
				},
			}
		}

		if o.successCode == "" {
			o.successCode = "200"
		}
		responses := map[string]any{o.successCode: okResp}
		if o.scope != "public" {
			responses["401"] = map[string]any{"description": "Unauthorized"}
			responses["403"] = map[string]any{"description": "Insufficient token scope or session required"}
		}
		for k, v := range o.extraStatus {
			responses[k] = v
		}

		m := map[string]any{
			"summary":   o.summary,
			"tags":      []string{o.tag},
			"responses": responses,
		}
		switch o.scope {
		case "public":
		case "session":
			m["security"] = []map[string][]string{{"cookieAuth": {}}}
			m["description"] = "Requires an interactive browser session cookie (API tokens are rejected)."
		default:
			m["security"] = []map[string][]string{{"bearerAuth": {o.scope}}, {"cookieAuth": {}}}
		}
		if len(o.params) > 0 {
			m["parameters"] = o.params
		}
		if o.multipart != "" {
			m["requestBody"] = multipartBody(o.multipart)
		} else if o.hasBody || o.bodyRef != "" {
			m["requestBody"] = jsonRefBody(o.bodyRef, !o.bodyOpt)
		}
		return m
	}

	idParam := pathParam("id", "integer", "Resource numeric ID")
	credentialIDParam := pathParam("id", "string", "Cloudflare credential UUID")
	certIDParam := pathParam("id", "string", "Managed certificate UUID")
	coreTypeSchema := map[string]any{"type": "string", "enum": []string{"xray", "sing-box", "mita", "tsubasa"}}
	coreTypeParam := pathParam("coreType", "string", "Proxy core type")
	coreTypeParam["schema"] = coreTypeSchema

	return map[string]any{
		"openapi": "3.0.3",
		"info": map[string]any{
			"title":       "MCUI Control Plane API",
			"version":     "1.4.0",
			"description": "Distributed multi-node, multi-core proxy management panel REST API. Authenticate using session cookie or `Authorization: Bearer <token>` (session JWT or scoped `mcui_...` API token).",
		},
		"components": map[string]any{
			"securitySchemes": map[string]any{
				"bearerAuth": map[string]any{
					"type":         "http",
					"scheme":       "bearer",
					"bearerFormat": "MCUI Session or Scoped API Token (mcui_...)",
				},
				"cookieAuth": map[string]any{
					"type": "apiKey",
					"in":   "cookie",
					"name": "mcui_session",
				},
			},
			"schemas": map[string]any{
				"APIEnvelope": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"success": map[string]any{"type": "boolean"},
						"msg":     map[string]any{"type": "string"},
						"obj":     map[string]any{},
					},
					"required": []string{"success"},
				},
				"LoginRequest": map[string]any{
					"type":     "object",
					"required": []string{"username", "password"},
					"properties": map[string]any{
						"username": map[string]any{"type": "string"},
						"password": map[string]any{"type": "string"},
						"totpCode": map[string]any{"type": "string"},
					},
				},
				"AgentBatchUpdateRequest": map[string]any{
					"type":     "object",
					"required": []string{"nodeIds", "targetVersion"},
					"properties": map[string]any{
						"nodeIds": map[string]any{
							"type": "array", "minItems": 1, "uniqueItems": true,
							"items": map[string]any{"type": "integer", "minimum": 1},
						},
						"targetVersion": map[string]any{"type": "string", "minLength": 1, "description": "Confirmed latest release tag for the configured channel."},
					},
				},
				"NodeInput": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"name":                 map[string]any{"type": "string"},
						"publicHost":           map[string]any{"type": "string", "description": "Optional on PUT; omit to preserve existing value, pass empty string to clear."},
						"agentService":         map[string]any{"type": "string", "description": "Optional Agent service name for multi-Agent hosts. Empty or 'mcui-agent' uses the default service; custom names must use the 'mcui-agent-' prefix followed by 1-36 lowercase letters, digits, hyphens, or underscores. Omit on PUT to preserve existing value."},
						"expectedAgentService": map[string]any{"type": "string", "description": "Optional compare-and-swap guard used when agentService is set; returns 409 Conflict if the current value differs."},
						"remark":               map[string]any{"type": "string", "description": "Optional on PUT; omit to preserve existing value, pass empty string to clear."},
						"enabled":              map[string]any{"type": "boolean"},
					},
				},
				"NodeAgentServiceInput": map[string]any{
					"type":     "object",
					"required": []string{"agentService"},
					"properties": map[string]any{
						"agentService":         map[string]any{"type": "string", "description": "Empty or 'mcui-agent' resets to the default service; custom names must start with 'mcui-agent-' followed by 1-36 lowercase letters, digits, hyphens, or underscores."},
						"expectedAgentService": map[string]any{"type": "string", "description": "Optional compare-and-swap guard; normalized identically to agentService. Returns 409 Conflict with the latest node in obj when mismatched."},
					},
				},
				"InboundInput": map[string]any{
					"type":     "object",
					"required": []string{"nodeId", "coreType", "port", "protocol"},
					"properties": map[string]any{
						"nodeId":          map[string]any{"type": "integer"},
						"coreType":        coreTypeSchema,
						"tag":             map[string]any{"type": "string"},
						"remark":          map[string]any{"type": "string"},
						"enable":          map[string]any{"type": "boolean"},
						"listen":          map[string]any{"type": "string"},
						"connectIpFamily": map[string]any{"type": "string", "enum": []string{"ipv4", "ipv6"}},
						"port":            map[string]any{"type": "integer"},
						"protocol":        map[string]any{"type": "string", "description": "Use socks (alias socks5) for authenticated SOCKS5 on xray or sing-box, or tsubasa for the tsubasa core (one UDP inbound per node)."},
						"settings": map[string]any{
							"type":        "object",
							"description": "SOCKS5 uses bound client email/password only, plain TCP, and optional udp (boolean, Xray only, default false). For tsubasa, tunAddr is the server's private IPv4 CIDR; portEnd is inclusive (0 for a single port, 64 ports maximum). maxRate caps streams, e.g. 100M. reorderHold is a duration (40ms). Generation 300+ supports tunAddr6 (ULA CIDR) and clientToClient (boolean). Generation 310+ supports reorderDepth (0..65536), connWindow (e.g. 32M, requires streams) and control (boolean, local Unix socket only). Example shows tsubasa defaults.",
							"example": map[string]any{
								"tunAddr": "10.9.0.1/24", "portEnd": 0, "gateway": true, "streams": true,
								"fec": true, "harq": true, "obfs": true, "maxRate": "",
							},
						},
						"streamSettings": map[string]any{"type": "object"},
						"sniffing":       map[string]any{"type": "object"},
					},
				},
				"ClientInput": map[string]any{
					"type":     "object",
					"required": []string{"email"},
					"properties": map[string]any{
						"email":           map[string]any{"type": "string"},
						"uuid":            map[string]any{"type": "string"},
						"password":        map[string]any{"type": "string", "description": "Must be unique per tsubasa inbound (up to 64 clients)."},
						"flow":            map[string]any{"type": "string"},
						"totalBytes":      map[string]any{"type": "integer"},
						"expiryTime":      map[string]any{"type": "integer"},
						"trafficReset":    map[string]any{"type": "string", "enum": []string{"never", "daily", "weekly", "monthly"}},
						"trafficResetDay": map[string]any{"type": "integer"},
						"enable":          map[string]any{"type": "boolean", "description": "False sets a manual hold, true releases it subject to quota, expiry and LDAP. Omit to preserve manual intent."},
						"comment":         map[string]any{"type": "string"},
						"inboundIds":      map[string]any{"type": "array", "items": map[string]any{"type": "integer"}},
						"flowOverrides":   map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}},
					},
				},
				"CloudflareCredentialRequest": map[string]any{
					"type": "object", "required": []string{"name", "token"}, "properties": map[string]any{
						"name": map[string]any{"type": "string", "maxLength": 64}, "token": map[string]any{"type": "string", "writeOnly": true},
					},
				},
				"CertificateCreateRequest": map[string]any{
					"type":     "object",
					"required": []string{"domains", "challenge"},
					"properties": map[string]any{
						"domains":                map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"challenge":              map[string]any{"type": "string", "enum": []string{"dns-01", "http-01"}},
						"cloudflareToken":        map[string]any{"type": "string", "writeOnly": true},
						"cloudflareCredentialId": map[string]any{"type": "string", "description": "Saved credential instead of cloudflareToken (DNS-01)"},
						"dnsNodeId":              map[string]any{"type": "integer", "description": "Opt in to creating DNS-only records for a single non-wildcard domain"},
						"dnsAddresses":           map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Selected public IPs must match dnsNodeId"},
						"directory":              map[string]any{"type": "string", "enum": []string{"production", "staging"}},
						"email":                  map[string]any{"type": "string"},
						"nodeIds":                map[string]any{"type": "array", "items": map[string]any{"type": "integer"}},
					},
				},
				"ReorderIDsRequest": map[string]any{
					"type":     "object",
					"required": []string{"ids"},
					"properties": map[string]any{
						"ids": map[string]any{"type": "array", "items": map[string]any{"type": "integer"}},
					},
				},
			},
		},
		"paths": map[string]any{
			"/api/agent/enroll": map[string]any{
				"post": makeOp(opOpts{summary: "Enroll a new Agent node with a one-time enrollToken", tag: "Agent", scope: "public", hasBody: true}),
			},
			"/api/agent/tunnel": map[string]any{
				"get": makeOp(opOpts{summary: "Agent reverse WebSocket + yamux tunnel handshake", tag: "Agent", scope: "public"}),
			},
			"/api/auth/login": map[string]any{
				"post": makeOp(opOpts{summary: "Admin login (supports TOTP 2FA)", tag: "Auth", scope: "public", bodyRef: "LoginRequest", respDesc: "Session token & user info"}),
			},
			"/api/auth/logout": map[string]any{
				"post": makeOp(opOpts{summary: "Log out current interactive session", tag: "Auth", scope: "public"}),
			},
			"/api/auth/me": map[string]any{
				"get": makeOp(opOpts{summary: "Get current authenticated principal", tag: "Auth", scope: "monitor"}),
			},
			"/api/auth/password": map[string]any{
				"post": makeOp(opOpts{summary: "Change admin username or password", tag: "Auth", scope: "session", hasBody: true}),
			},
			"/api/auth/totp/setup": map[string]any{
				"post": makeOp(opOpts{summary: "Begin TOTP 2FA setup and generate secret/URI", tag: "Auth", scope: "session"}),
			},
			"/api/auth/totp/enable": map[string]any{
				"post": makeOp(opOpts{summary: "Verify TOTP code and enable 2FA", tag: "Auth", scope: "session", hasBody: true}),
			},
			"/api/auth/totp/disable": map[string]any{
				"post": makeOp(opOpts{summary: "Verify password and TOTP code to disable 2FA", tag: "Auth", scope: "session", hasBody: true}),
			},
			"/api/audit-logs": map[string]any{
				"get": makeOp(opOpts{
					summary: "List administrative audit logs",
					tag:     "Ecosystem",
					scope:   "readonly",
					params: []map[string]any{
						queryParam("limit", "integer", "Page size"),
						queryParam("offset", "integer", "Offset"),
						queryParam("action", "string", "Filter by action prefix/exact"),
					},
				}),
			},
			"/api/sub-logs": map[string]any{
				"get": makeOp(opOpts{
					summary: "List recent subscription access logs across all clients",
					tag:     "Ecosystem",
					scope:   "readonly",
					params:  []map[string]any{queryParam("limit", "integer", "Max records")},
				}),
			},
			"/api/openapi.json": map[string]any{
				"get": makeOp(opOpts{summary: "Download OpenAPI 3.0.3 JSON specification", tag: "Ecosystem", scope: "readonly"}),
			},
			"/api/tokens": map[string]any{
				"get":  makeOp(opOpts{summary: "List scoped API tokens", tag: "Ecosystem", scope: "admin"}),
				"post": makeOp(opOpts{summary: "Create a scoped API token (admin | readonly | monitor)", tag: "Ecosystem", scope: "admin", hasBody: true}),
			},
			"/api/tokens/{id}": map[string]any{
				"patch":  makeOp(opOpts{summary: "Enable or disable an API token", tag: "Ecosystem", scope: "admin", hasBody: true, params: []map[string]any{idParam}}),
				"delete": makeOp(opOpts{summary: "Revoke and delete an API token", tag: "Ecosystem", scope: "admin", params: []map[string]any{idParam}}),
			},
			"/api/settings/ldap": map[string]any{
				"get": makeOp(opOpts{summary: "Get LDAP/LDAPS directory sync settings", tag: "Ecosystem", scope: "admin"}),
				"put": makeOp(opOpts{summary: "Update LDAP/LDAPS directory sync settings", tag: "Ecosystem", scope: "admin", hasBody: true}),
			},
			"/api/settings/ldap/test": map[string]any{
				"post": makeOp(opOpts{summary: "Test LDAP/LDAPS connection & preview matched users", tag: "Ecosystem", scope: "admin", hasBody: true, bodyOpt: true}),
			},
			"/api/settings/ldap/sync": map[string]any{
				"post": makeOp(opOpts{summary: "Trigger immediate LDAP user synchronization", tag: "Ecosystem", scope: "admin"}),
			},
			"/api/settings/agent-update": map[string]any{
				"get": makeOp(opOpts{summary: "Get Agent self-update channel settings and latest version info", tag: "Settings", scope: "readonly"}),
				"put": makeOp(opOpts{summary: "Update Agent self-update release channel settings", tag: "Settings", scope: "admin", hasBody: true}),
			},
			"/api/settings/security": map[string]any{
				"get": makeOp(opOpts{summary: "Get panel and subscription paths, rate limits and Docker proxy settings", tag: "Settings", scope: "readonly"}),
				"put": makeOp(opOpts{summary: "Update panel and subscription paths, rate limits and Docker proxy mode (none, gateway or subnet)", tag: "Settings", scope: "admin", hasBody: true}),
			},
			"/api/settings/notifications": map[string]any{
				"get": makeOp(opOpts{summary: "Get alert notification & Telegram Bot Ops settings", tag: "Settings", scope: "admin"}),
				"put": makeOp(opOpts{summary: "Update alert notification & Telegram Bot Ops settings", tag: "Settings", scope: "admin", hasBody: true}),
			},
			"/api/settings/notifications/test": map[string]any{
				"post": makeOp(opOpts{summary: "Send synchronous test alert across enabled notification channels", tag: "Settings", scope: "admin"}),
			},
			"/api/backup/export": map[string]any{
				"post": makeOp(opOpts{summary: "Export encrypted or plain SQLite + ACME snapshot archive", tag: "Backup", scope: "session", hasBody: true, bodyOpt: true, binaryResp: true}),
			},
			"/api/backup/restore": map[string]any{
				"post": makeOp(opOpts{summary: "Restore panel database and ACME directory from snapshot archive", tag: "Backup", scope: "session", multipart: "Snapshot file (`file`) and optional `passphrase`"}),
			},
			"/api/backup/settings": map[string]any{
				"get": makeOp(opOpts{summary: "Get scheduled remote backup settings (S3 / WebDAV / Telegram)", tag: "Backup", scope: "admin"}),
				"put": makeOp(opOpts{summary: "Update scheduled remote backup settings", tag: "Backup", scope: "session", hasBody: true}),
			},
			"/api/backup/run": map[string]any{
				"post": makeOp(opOpts{summary: "Trigger an immediate remote backup upload", tag: "Backup", scope: "admin"}),
			},
			"/api/migration/3x-ui": map[string]any{
				"post": makeOp(opOpts{summary: "Import inbounds and clients from a 3x-ui SQLite database", tag: "Backup", scope: "admin", multipart: "3x-ui `x-ui.db` (`file`), `nodeId`, and `coreType`"}),
			},
			"/api/cloudflare-credentials": map[string]any{
				"get":  makeOp(opOpts{summary: "List credential IDs and names only", tag: "Certificates", scope: "admin"}),
				"post": makeOp(opOpts{summary: "Save Cloudflare credential", tag: "Certificates", scope: "admin", bodyRef: "CloudflareCredentialRequest"}),
			},
			"/api/cloudflare-credentials/{id}": map[string]any{
				"put":    makeOp(opOpts{summary: "Rotate Cloudflare credential", tag: "Certificates", scope: "admin", bodyRef: "CloudflareCredentialRequest", params: []map[string]any{credentialIDParam}}),
				"delete": makeOp(opOpts{summary: "Delete unused Cloudflare credential", tag: "Certificates", scope: "admin", params: []map[string]any{credentialIDParam}}),
			},
			"/api/certificates": map[string]any{
				"get":  makeOp(opOpts{summary: "List managed ACME certificates (domain & dual-stack IP)", tag: "Certificates", scope: "readonly"}),
				"post": makeOp(opOpts{summary: "Issue new ACME certificate", tag: "Certificates", scope: "admin", bodyRef: "CertificateCreateRequest"}),
			},
			"/api/certificates/{id}/renew": map[string]any{
				"post": makeOp(opOpts{summary: "Renew managed ACME certificate and deploy to configured nodes", tag: "Certificates", scope: "admin", params: []map[string]any{certIDParam}}),
			},
			"/api/certificates/{id}/deploy": map[string]any{
				"post": makeOp(opOpts{summary: "Deploy issued ACME certificate to specified nodes", tag: "Certificates", scope: "admin", hasBody: true, params: []map[string]any{certIDParam}}),
			},
			"/api/certificates/{id}": map[string]any{
				"delete": makeOp(opOpts{summary: "Delete managed ACME certificate record and Master key material", tag: "Certificates", scope: "admin", params: []map[string]any{certIDParam}}),
			},
			"/api/ws": map[string]any{
				"get": makeOp(opOpts{summary: "Real-time WebSocket event stream for panel UI", tag: "Monitoring", scope: "monitor"}),
			},
			"/api/overview": map[string]any{
				"get": makeOp(opOpts{summary: "Cluster overview KPIs (nodes, cores, inbounds, clients, traffic)", tag: "Monitoring", scope: "monitor"}),
			},
			"/api/settings/public-status": map[string]any{
				"get": makeOp(opOpts{summary: "Get public status page settings and publication list", tag: "Settings", scope: "admin"}),
				"put": makeOp(opOpts{summary: "Set /status publication, title, layout, theme, CPU/memory/disk flags and ordered node aliases", tag: "Settings", scope: "admin", hasBody: true}),
			},
			"/api/overview/tasks": map[string]any{
				"get": makeOp(opOpts{summary: "Current node, core, client quota/expiry and certificate action items", tag: "Monitoring", scope: "readonly"}),
			},
			"/api/overview/analytics": map[string]any{
				"get": makeOp(opOpts{
					summary: "Time-series traffic & node uptime analytics",
					tag:     "Monitoring",
					scope:   "monitor",
					params:  []map[string]any{queryParam("range", "string", "Time range (24h | 7d | 30d)")},
				}),
			},
			"/api/nodes": map[string]any{
				"get":  makeOp(opOpts{summary: "List all nodes with telemetry and core slots", tag: "Nodes", scope: "monitor"}),
				"post": makeOp(opOpts{summary: "Create a new node and generate enrollment token", tag: "Nodes", scope: "admin", bodyRef: "NodeInput"}),
			},
			"/api/nodes/{id}": map[string]any{
				"get":    makeOp(opOpts{summary: "Get node details", tag: "Nodes", scope: "monitor", params: []map[string]any{idParam}}),
				"put":    makeOp(opOpts{summary: "Partially update node metadata (omitted fields are preserved)", tag: "Nodes", scope: "admin", bodyRef: "NodeInput", params: []map[string]any{idParam}, extraStatus: map[string]any{"409": map[string]any{"description": "expectedAgentService conflict; obj contains the latest node when available"}}}),
				"delete": makeOp(opOpts{summary: "Delete node", tag: "Nodes", scope: "admin", params: []map[string]any{idParam}}),
			},
			"/api/node-assets": map[string]any{
				"get": makeOp(opOpts{summary: "Server inventory, billing and UTC month network usage", tag: "Nodes", scope: "readonly"}),
			},
			"/api/nodes/{id}/asset": map[string]any{
				"put": makeOp(opOpts{summary: "Replace server asset metadata, renewal date and monthly traffic budget", tag: "Nodes", scope: "admin", params: []map[string]any{idParam}, hasBody: true}),
			},
			"/api/nodes/{id}/performance": map[string]any{
				"get": makeOp(opOpts{summary: "Performance history with sample counts and null gaps", tag: "Monitoring", scope: "monitor", params: []map[string]any{idParam, queryParam("range", "string", "24h, 7d or 30d")}}),
			},
			"/api/settings/performance": map[string]any{
				"put": makeOp(opOpts{summary: "Set global performance history retentionDays (1–365)", tag: "Settings", scope: "admin", hasBody: true}),
			},
			"/api/nodes/{id}/agent-service": map[string]any{
				"patch": makeOp(opOpts{summary: "Atomically update node Agent service name with optional CAS guard", tag: "Nodes", scope: "admin", bodyRef: "NodeAgentServiceInput", params: []map[string]any{idParam}, extraStatus: map[string]any{"409": map[string]any{"description": "Concurrent agentService modification; obj contains the latest node when available"}}}),
			},
			"/api/nodes/{id}/enroll-token": map[string]any{
				"post": makeOp(opOpts{summary: "Rotate node enrollment token", tag: "Nodes", scope: "admin", params: []map[string]any{idParam}}),
			},
			"/api/nodes/{id}/reconcile": map[string]any{
				"post": makeOp(opOpts{summary: "Force push desired core configs to node", tag: "Nodes", scope: "admin", params: []map[string]any{idParam}}),
			},
			"/api/nodes/agent/batch-update": map[string]any{
				"post": makeOp(opOpts{
					summary: "Queue Agent updates for selected nodes",
					tag:     "Nodes", scope: "admin", bodyRef: "AgentBatchUpdateRequest",
					successCode: "202",
					respDesc:    "obj contains batch id, targetVersion, accepted node IDs and skipped reasons keyed by node ID. Acceptance does not confirm installation.",
					extraStatus: map[string]any{"400": map[string]any{"description": "Invalid selection, changed release or update preparation failed"}},
				}),
			},
			"/api/nodes/{id}/agent/update": map[string]any{
				"post": makeOp(opOpts{
					summary: "Trigger remote Agent self-update over tunnel", tag: "Nodes", scope: "admin", successCode: "202",
					params:      []map[string]any{idParam, queryParam("targetVersion", "string", "Confirmed release tag. Reject if latest has changed; omit to accept latest.")},
					extraStatus: map[string]any{"400": map[string]any{"description": "Changed release or update preparation failed"}},
				}),
			},
			"/api/nodes/{id}/probe-outbounds": map[string]any{
				"post": makeOp(opOpts{summary: "Probe node Xray or sing-box outbound connectivity & latency", tag: "Routing", scope: "admin", hasBody: true, params: []map[string]any{idParam}}),
			},
			"/api/nodes/{id}/xray-config": map[string]any{
				"get":    makeOp(opOpts{summary: "Get per-node Xray routing/outbounds/DNS config", tag: "Routing", scope: "readonly", params: []map[string]any{idParam}}),
				"put":    makeOp(opOpts{summary: "Update per-node Xray routing/outbounds/DNS config", tag: "Routing", scope: "admin", hasBody: true, params: []map[string]any{idParam}}),
				"delete": makeOp(opOpts{summary: "Reset per-node Xray config to default", tag: "Routing", scope: "admin", params: []map[string]any{idParam}}),
			},
			"/api/nodes/{id}/singbox-config": map[string]any{
				"get":    makeOp(opOpts{summary: "Get per-node sing-box routing/outbounds/DNS config", tag: "Routing", scope: "readonly", params: []map[string]any{idParam}}),
				"put":    makeOp(opOpts{summary: "Update per-node sing-box routing/outbounds/DNS config", tag: "Routing", scope: "admin", hasBody: true, params: []map[string]any{idParam}}),
				"delete": makeOp(opOpts{summary: "Reset per-node sing-box config to default", tag: "Routing", scope: "admin", params: []map[string]any{idParam}}),
			},
			"/api/cores/{coreType}/versions": map[string]any{
				"get": makeOp(opOpts{summary: "List available release versions for a proxy core", tag: "Cores", scope: "readonly", params: []map[string]any{coreTypeParam}}),
			},
			"/api/nodes/{id}/cores/install": map[string]any{
				"post": makeOp(opOpts{summary: "Install or upgrade a proxy core on a node", tag: "Cores", scope: "admin", hasBody: true, params: []map[string]any{idParam}}),
			},
			"/api/nodes/{id}/cores/uninstall": map[string]any{
				"post": makeOp(opOpts{summary: "Uninstall a proxy core from a node", tag: "Cores", scope: "admin", hasBody: true, params: []map[string]any{idParam}}),
			},
			"/api/nodes/{id}/cores/action": map[string]any{
				"post": makeOp(opOpts{summary: "Start, stop, or restart a proxy core on a node", tag: "Cores", scope: "admin", hasBody: true, params: []map[string]any{idParam}}),
			},
			"/api/nodes/{id}/cores/{coreType}/logs": map[string]any{
				"get": makeOp(opOpts{
					summary: "Fetch recent logs from a proxy core on a node",
					tag:     "Cores",
					scope:   "readonly",
					params:  []map[string]any{idParam, coreTypeParam, queryParam("lines", "integer", "Number of log lines")},
				}),
			},
			"/api/inbounds": map[string]any{
				"get":  makeOp(opOpts{summary: "List inbounds (ordered by custom sortOrder)", tag: "Inbounds", scope: "readonly", params: []map[string]any{queryParam("nodeId", "integer", "Optional node ID filter")}}),
				"post": makeOp(opOpts{summary: "Create inbound", tag: "Inbounds", scope: "admin", bodyRef: "InboundInput"}),
			},
			"/api/inbounds/reorder": map[string]any{
				"put": makeOp(opOpts{summary: "Update custom inbound display & subscription order", tag: "Inbounds", scope: "admin", bodyRef: "ReorderIDsRequest"}),
			},
			"/api/inbounds/{id}": map[string]any{
				"put":    makeOp(opOpts{summary: "Update inbound", tag: "Inbounds", scope: "admin", bodyRef: "InboundInput", params: []map[string]any{idParam}}),
				"delete": makeOp(opOpts{summary: "Delete inbound", tag: "Inbounds", scope: "admin", params: []map[string]any{idParam}}),
			},
			"/api/inbounds/{id}/connect-ip-family": map[string]any{
				"patch": makeOp(opOpts{summary: "Toggle inbound subscription connect IP family (ipv4 | ipv6)", tag: "Inbounds", scope: "admin", hasBody: true, params: []map[string]any{idParam}}),
			},
			"/api/inbounds/{id}/clone": map[string]any{
				"post": makeOp(opOpts{summary: "Clone inbound to the same or another node", tag: "Inbounds", scope: "admin", hasBody: true, params: []map[string]any{idParam}}),
			},
			"/api/inbounds/{id}/move": map[string]any{
				"post": makeOp(opOpts{summary: "Migrate inbound (with client bindings & host rules) to another node", tag: "Inbounds", scope: "admin", hasBody: true, params: []map[string]any{idParam}}),
			},
			"/api/inbounds/{id}/host-rules": map[string]any{
				"get":  makeOp(opOpts{summary: "List Host override rules for an inbound", tag: "Host Rules", scope: "readonly", params: []map[string]any{idParam}}),
				"post": makeOp(opOpts{summary: "Create a Host override rule for an inbound", tag: "Host Rules", scope: "admin", hasBody: true, params: []map[string]any{idParam}}),
			},
			"/api/inbounds/{id}/host-rules/reorder": map[string]any{
				"put": makeOp(opOpts{summary: "Reorder Host override rules for an inbound", tag: "Host Rules", scope: "admin", bodyRef: "ReorderIDsRequest", params: []map[string]any{idParam}}),
			},
			"/api/host-rules/{id}": map[string]any{
				"put":    makeOp(opOpts{summary: "Update Host override rule", tag: "Host Rules", scope: "admin", hasBody: true, params: []map[string]any{idParam}}),
				"delete": makeOp(opOpts{summary: "Delete Host override rule", tag: "Host Rules", scope: "admin", params: []map[string]any{idParam}}),
			},
			"/api/reality-watches": map[string]any{
				"get": makeOp(opOpts{summary: "List all REALITY Watch statuses across inbounds", tag: "REALITY Watch", scope: "readonly"}),
			},
			"/api/inbounds/{id}/reality-watch": map[string]any{
				"get": makeOp(opOpts{summary: "Get REALITY Watch config and status for an inbound", tag: "REALITY Watch", scope: "readonly", params: []map[string]any{idParam}}),
				"put": makeOp(opOpts{summary: "Save REALITY Watch config and spare targets", tag: "REALITY Watch", scope: "admin", hasBody: true, params: []map[string]any{idParam}}),
			},
			"/api/inbounds/{id}/reality-watch/check": map[string]any{
				"post": makeOp(opOpts{summary: "Run immediate REALITY target TLS 1.3 probe from node", tag: "REALITY Watch", scope: "admin", params: []map[string]any{idParam}}),
			},
			"/api/xray/reality-scan": map[string]any{
				"post": makeOp(opOpts{summary: "Scan candidate REALITY camouflage targets from a node", tag: "REALITY Watch", scope: "admin", hasBody: true}),
			},
			"/api/xray/reality-keys": map[string]any{
				"post": makeOp(opOpts{summary: "Generate Xray REALITY x25519 keypair", tag: "Inbounds", scope: "admin"}),
			},
			"/api/xray/vless-encryption": map[string]any{
				"post": makeOp(opOpts{summary: "Generate Xray VLESS encryption keypair", tag: "Inbounds", scope: "admin"}),
			},
			"/api/xray/shadowsocks-2022-key": map[string]any{
				"post": makeOp(opOpts{summary: "Generate Shadowsocks 2022 server password for chosen cipher", tag: "Inbounds", scope: "admin", hasBody: true, bodyOpt: true}),
			},
			"/api/subscriptions/groups": map[string]any{
				"get":  makeOp(opOpts{summary: "List ordered inbound groups", tag: "Subscriptions", scope: "admin"}),
				"post": makeOp(opOpts{summary: "Create group (name, region, ordered inboundIds)", tag: "Subscriptions", scope: "admin", hasBody: true, successCode: "201"}),
			},
			"/api/subscriptions/groups/{id}": map[string]any{
				"put":    makeOp(opOpts{summary: "Replace group membership and region", tag: "Subscriptions", scope: "admin", params: []map[string]any{idParam}, hasBody: true}),
				"delete": makeOp(opOpts{summary: "Delete unused group", tag: "Subscriptions", scope: "admin", params: []map[string]any{idParam}}),
			},
			"/api/subscriptions/remotes": map[string]any{
				"get":  makeOp(opOpts{summary: "List remote subscription metadata without URLs or credentials", tag: "Subscriptions", scope: "admin"}),
				"post": makeOp(opOpts{summary: "Fetch and save a remote subscription (name, public HTTPS url)", tag: "Subscriptions", scope: "admin", hasBody: true, successCode: "201"}),
			},
			"/api/subscriptions/remotes/{id}": map[string]any{
				"put":    makeOp(opOpts{summary: "Replace and fetch a remote subscription (empty url keeps the source)", tag: "Subscriptions", scope: "admin", params: []map[string]any{idParam}, hasBody: true}),
				"delete": makeOp(opOpts{summary: "Delete unused remote subscription", tag: "Subscriptions", scope: "admin", params: []map[string]any{idParam}}),
			},
			"/api/subscriptions/remotes/{id}/refresh": map[string]any{
				"post": makeOp(opOpts{summary: "Refresh a remote subscription snapshot", tag: "Subscriptions", scope: "admin", params: []map[string]any{idParam}}),
			},
			"/api/subscriptions/profiles": map[string]any{
				"get":  makeOp(opOpts{summary: "List profiles and their private share IDs", tag: "Subscriptions", scope: "admin"}),
				"post": makeOp(opOpts{summary: "Create profile (name, clientId, enabled, isDefault, followClient, groupIds, inboundIds, remoteIds, templateId, options)", tag: "Subscriptions", scope: "admin", hasBody: true, successCode: "201"}),
			},
			"/api/subscriptions/profiles/{id}": map[string]any{
				"put":    makeOp(opOpts{summary: "Replace a profile without changing its owner", tag: "Subscriptions", scope: "admin", params: []map[string]any{idParam}, hasBody: true}),
				"delete": makeOp(opOpts{summary: "Delete a non-default profile and invalidate its URL", tag: "Subscriptions", scope: "admin", params: []map[string]any{idParam}}),
			},
			"/api/subscriptions/preview": map[string]any{
				"post": makeOp(opOpts{summary: "Render an unsaved profile as enabled (contains client credentials)", tag: "Subscriptions", scope: "admin", hasBody: true, params: []map[string]any{queryParam("format", "string", "raw (default), clash, singbox, surge, loon or qx")}}),
			},
			"/api/subscriptions/templates": map[string]any{
				"get":  makeOp(opOpts{summary: "List output templates", tag: "Subscriptions", scope: "admin"}),
				"post": makeOp(opOpts{summary: "Create a Clash or sing-box template", tag: "Subscriptions", scope: "admin", hasBody: true, successCode: "201"}),
			},
			"/api/subscriptions/templates/{id}": map[string]any{
				"put":    makeOp(opOpts{summary: "Replace template settings", tag: "Subscriptions", scope: "admin", params: []map[string]any{idParam}, hasBody: true}),
				"delete": makeOp(opOpts{summary: "Delete unused template", tag: "Subscriptions", scope: "admin", params: []map[string]any{idParam}}),
			},
			"/api/subscriptions/templates/preview": map[string]any{
				"post": makeOp(opOpts{summary: "Preview an output template with sample data", tag: "Subscriptions", scope: "admin", hasBody: true}),
			},
			"/api/clients": map[string]any{
				"get":  makeOp(opOpts{summary: "List global clients", tag: "Clients", scope: "readonly", respDesc: "Clients with per-inbound flowOverrides and read-only tunnelIps (tsubasa inbound ID to assigned IPv4 address without prefix). Disabled clients include read-only disableReason: manual, unknown, ldap, expired or quota."}),
				"post": makeOp(opOpts{summary: "Create global client", tag: "Clients", scope: "admin", bodyRef: "ClientInput"}),
			},
			"/api/clients/{id}": map[string]any{
				"put":    makeOp(opOpts{summary: "Update client and inbound bindings/flowOverrides", tag: "Clients", scope: "admin", bodyRef: "ClientInput", params: []map[string]any{idParam}}),
				"delete": makeOp(opOpts{summary: "Delete client", tag: "Clients", scope: "admin", params: []map[string]any{idParam}}),
			},
			"/api/clients/{id}/reset-traffic": map[string]any{
				"post": makeOp(opOpts{summary: "Reset traffic counters without lifting manual, legacy, expiry or LDAP holds", tag: "Clients", scope: "admin", params: []map[string]any{idParam}}),
			},
			"/api/clients/{id}/reset-sub-id": map[string]any{
				"post": makeOp(opOpts{summary: "Rotate client subscription token (subId) and invalidate all previous profile URLs", tag: "Clients", scope: "admin", params: []map[string]any{idParam}}),
			},
			"/api/clients/{id}/traffic": map[string]any{
				"get": makeOp(opOpts{
					summary:  "Get client quota counters and traffic history",
					tag:      "Clients",
					scope:    "readonly",
					params:   []map[string]any{idParam, queryParam("range", "string", "24h (default), 7d or 30d")},
					respDesc: "UTC series (timestamp in ms, up/down in bytes) through asOf, including the current partial interval. totalUp/totalDown cover the selected range; usedBytes, quotaBytes (0 = unlimited) and lastTrafficResetAt describe the current quota.",
				}),
			},
			"/api/clients/{id}/sub-logs": map[string]any{
				"get": makeOp(opOpts{
					summary: "List recent subscription access logs for a client",
					tag:     "Clients",
					scope:   "readonly",
					params:  []map[string]any{idParam, queryParam("limit", "integer", "Max records")},
				}),
			},
			"/api/clients/{id}/links": map[string]any{
				"get": makeOp(opOpts{
					summary: "Get client subscription URLs and generated node share links",
					tag:     "Clients",
					scope:   "admin",
					params: []map[string]any{
						idParam,
						queryParam("preview", "integer", "Set to 1 for obj.preview.status and rows with raw, clash, singbox, surge, loon and qx output results or omission reasons"),
						queryParam("node_suffix", "integer", "Set to 1 to append node names to duplicate inbound remarks"),
					},
					respDesc: "obj.rawBase64 includes tsubasa:// links alongside other protocols. For tsubasa, obj.linkItems[].yamabikoConfig is a complete single-node TOML with the client's assigned tun-addr, FEC and obfuscation settings. Clash and sing-box omit tsubasa.",
				}),
			},
		},
	}
}

func (s *Server) handleOpenAPISpec(w http.ResponseWriter, _ *http.Request, _ *model.User) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	writeRawJSON(w, buildOpenAPISpec())
}
