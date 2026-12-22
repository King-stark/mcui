package sub

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"math"
	"net/url"
	"strings"
	"time"
)

type SubscriptionNodeInfo struct {
	NodeName       string `json:"nodeName"`
	InboundRemark  string `json:"inboundRemark"`
	CoreType       string `json:"coreType"`
	Protocol       string `json:"protocol"`
	Port           int    `json:"port"`
	Link           string `json:"link"`
	ClashConfig    string `json:"clashConfig,omitempty"`
	YamabikoConfig string `json:"yamabikoConfig,omitempty"`
}

type SubscriptionInfo struct {
	Email           string                 `json:"email"`
	Status          string                 `json:"status"`
	StatusText      string                 `json:"statusText"`
	Enabled         bool                   `json:"enabled"`
	UploadBytes     int64                  `json:"uploadBytes"`
	DownloadBytes   int64                  `json:"downloadBytes"`
	UsedBytes       int64                  `json:"usedBytes"`
	TotalBytes      int64                  `json:"totalBytes"`
	RemainingBytes  int64                  `json:"remainingBytes"`
	UploadHuman     string                 `json:"uploadHuman"`
	DownloadHuman   string                 `json:"downloadHuman"`
	UsedHuman       string                 `json:"usedHuman"`
	TotalHuman      string                 `json:"totalHuman"`
	RemainingHuman  string                 `json:"remainingHuman"`
	UsagePercent    int                    `json:"usagePercent"`
	ExpiryTime      int64                  `json:"expiryTime"`
	ExpiryText      string                 `json:"expiryText"`
	DaysRemaining   *int                   `json:"daysRemaining,omitempty"`
	TrafficReset    string                 `json:"trafficReset"`
	TrafficResetDay int                    `json:"trafficResetDay"`
	ResetPolicyText string                 `json:"resetPolicyText"`
	SubURL          string                 `json:"subUrl,omitempty"`
	ClashURL        string                 `json:"clashUrl,omitempty"`
	SingboxURL      string                 `json:"singboxUrl,omitempty"`
	RawURL          string                 `json:"rawUrl,omitempty"`
	NodeCount       int                    `json:"nodeCount"`
	Nodes           []SubscriptionNodeInfo `json:"nodes"`
}

// BuildSubscriptionInfo computes display-ready traffic, status, and node metadata for a subscription bundle.
func BuildSubscriptionInfo(bundle *SubscriptionBundle, originURL, subPath, rawQuery string) SubscriptionInfo {
	return BuildSubscriptionInfoWithLang(bundle, originURL, subPath, rawQuery, "zh")
}

// BuildSubscriptionInfoWithLang computes display-ready metadata localized to "zh" or "en".
func BuildSubscriptionInfoWithLang(bundle *SubscriptionBundle, originURL, subPath, rawQuery, lang string) SubscriptionInfo {
	isEn := strings.HasPrefix(strings.ToLower(strings.TrimSpace(lang)), "en")
	cl := bundle.Client
	now := time.Now().UnixMilli()

	up := max(cl.Up, 0)
	down := max(cl.Down, 0)
	used := up + down

	status := "active"
	statusText := "正常可用"
	if isEn {
		statusText = "Active"
	}
	switch {
	case !cl.Enable:
		status = "disabled"
		if isEn {
			statusText = "Disabled"
		} else {
			statusText = "已禁用"
		}
	case cl.ExpiryTime > 0 && now >= cl.ExpiryTime:
		status = "expired"
		if isEn {
			statusText = "Expired"
		} else {
			statusText = "已过期"
		}
	case cl.TotalBytes > 0 && used >= cl.TotalBytes:
		status = "exhausted"
		if isEn {
			statusText = "Traffic Depleted"
		} else {
			statusText = "流量已用尽"
		}
	}

	remainingBytes := int64(-1)
	totalHuman := "无限制"
	remainingHuman := "无限制"
	if isEn {
		totalHuman = "Unlimited"
		remainingHuman = "Unlimited"
	}
	usagePct := 0
	if cl.TotalBytes > 0 {
		remainingBytes = max(cl.TotalBytes-used, 0)
		totalHuman = formatHumanBytes(cl.TotalBytes)
		remainingHuman = formatHumanBytes(remainingBytes)
		usagePct = int(math.Round(float64(used) * 100 / float64(cl.TotalBytes)))
		if usagePct < 0 {
			usagePct = 0
		} else if usagePct > 100 {
			usagePct = 100
		}
	}

	expiryText := "永不过期"
	if isEn {
		expiryText = "Never"
	}
	var daysRemaining *int
	if cl.ExpiryTime > 0 {
		expiryText = time.UnixMilli(cl.ExpiryTime).UTC().Format("2006-01-02 15:04 UTC")
		days := 0
		if cl.ExpiryTime > now {
			days = int(math.Ceil(float64(cl.ExpiryTime-now) / float64(24*time.Hour/time.Millisecond)))
		}
		daysRemaining = &days
	}

	resetPolicyText := formatResetPolicyLang(cl.TrafficReset, cl.TrafficResetDay, isEn)

	cleanSubPath := strings.TrimRight(strings.TrimSpace(subPath), "/")
	if cleanSubPath == "" {
		cleanSubPath = "/sub"
	}
	basePath := cleanSubPath + "/" + url.PathEscape(cl.SubID)
	cleanOrigin := strings.TrimRight(strings.TrimSpace(originURL), "/")
	baseURL := basePath
	if cleanOrigin != "" {
		baseURL = cleanOrigin + basePath
	}

	extraParams := preserveSubscriptionQueryParams(rawQuery)
	subURL := appendQueryParams(baseURL, extraParams)
	clashURL := appendQueryParams(baseURL, appendParam(extraParams, "format", "clash"))
	singboxURL := appendQueryParams(baseURL, appendParam(extraParams, "format", "singbox"))
	rawURL := appendQueryParams(baseURL, appendParam(extraParams, "format", "raw"))

	nodes := make([]SubscriptionNodeInfo, 0, len(bundle.LinkItems))
	for _, item := range bundle.LinkItems {
		nodes = append(nodes, SubscriptionNodeInfo{
			NodeName:       item.NodeName,
			InboundRemark:  item.InboundRemark,
			CoreType:       string(item.CoreType),
			Protocol:       string(item.Protocol),
			Port:           item.Port,
			Link:           item.Link,
			ClashConfig:    item.ClashConfig,
			YamabikoConfig: item.YamabikoConfig,
		})
	}

	return SubscriptionInfo{
		Email:           cl.Email,
		Status:          status,
		StatusText:      statusText,
		Enabled:         cl.Enable,
		UploadBytes:     up,
		DownloadBytes:   down,
		UsedBytes:       used,
		TotalBytes:      cl.TotalBytes,
		RemainingBytes:  remainingBytes,
		UploadHuman:     formatHumanBytes(up),
		DownloadHuman:   formatHumanBytes(down),
		UsedHuman:       formatHumanBytes(used),
		TotalHuman:      totalHuman,
		RemainingHuman:  remainingHuman,
		UsagePercent:    usagePct,
		ExpiryTime:      cl.ExpiryTime,
		ExpiryText:      expiryText,
		DaysRemaining:   daysRemaining,
		TrafficReset:    cl.TrafficReset,
		TrafficResetDay: cl.TrafficResetDay,
		ResetPolicyText: resetPolicyText,
		SubURL:          subURL,
		ClashURL:        clashURL,
		SingboxURL:      singboxURL,
		RawURL:          rawURL,
		NodeCount:       len(nodes),
		Nodes:           nodes,
	}
}

func preserveSubscriptionQueryParams(rawQuery string) url.Values {
	out := url.Values{}
	if strings.TrimSpace(rawQuery) == "" {
		return out
	}
	parsed, err := url.ParseQuery(rawQuery)
	if err != nil {
		return out
	}
	for _, key := range []string{"node_suffix", "skip", "exclude"} {
		if vals, ok := parsed[key]; ok && len(vals) > 0 && vals[0] != "" {
			out.Set(key, vals[0])
		}
	}
	return out
}

func appendParam(base url.Values, key, val string) url.Values {
	out := url.Values{}
	for k, v := range base {
		out[k] = append([]string(nil), v...)
	}
	out.Set(key, val)
	return out
}

func appendQueryParams(baseURL string, params url.Values) string {
	if len(params) == 0 {
		return baseURL
	}
	return baseURL + "?" + params.Encode()
}

func formatResetPolicy(reset string, day int) string {
	return formatResetPolicyLang(reset, day, false)
}

func formatResetPolicyLang(reset string, day int, isEn bool) string {
	switch strings.ToLower(strings.TrimSpace(reset)) {
	case "daily":
		if isEn {
			return "Resets daily"
		}
		return "每日自动重置"
	case "weekly":
		wd := day
		if wd == 0 {
			wd = 7
		}
		if isEn {
			weekdays := []string{"", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}
			if wd >= 1 && wd < len(weekdays) {
				return "Resets weekly (" + weekdays[wd] + ")"
			}
			return "Resets weekly"
		}
		weekdays := []string{"", "周一", "周二", "周三", "周四", "周五", "周六", "周日"}
		if wd >= 1 && wd < len(weekdays) {
			return "每周自动重置 (" + weekdays[wd] + ")"
		}
		return "每周自动重置"
	case "monthly":
		if day <= 0 {
			day = 1
		}
		if isEn {
			return fmt.Sprintf("Resets monthly (day %d)", day)
		}
		return fmt.Sprintf("每月 %d 日自动重置", day)
	default:
		if isEn {
			return "No auto-reset"
		}
		return "不自动重置"
	}
}

func formatHumanBytes(b int64) string {
	if b <= 0 {
		return "0 B"
	}
	units := []string{"B", "KB", "MB", "GB", "TB", "PB"}
	val := float64(b)
	idx := 0
	for val >= 1024 && idx < len(units)-1 {
		val /= 1024
		idx++
	}
	if idx == 0 {
		return fmt.Sprintf("%d B", b)
	}
	return fmt.Sprintf("%.2f %s", val, units[idx])
}

var subPageTmpl = template.Must(template.New("subpage").Parse(`<!doctype html>
<html lang="{{.HTMLLang}}">
<head>
  <meta charset="UTF-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <meta name="robots" content="noindex, nofollow" />
  <link rel="icon" type="image/svg+xml" href="data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 64 64'%3E%3Cdefs%3E%3ClinearGradient id='g' x1='0' y1='0' x2='1' y2='1'%3E%3Cstop offset='0%25' stop-color='%232563eb'/%3E%3Cstop offset='100%25' stop-color='%230ea5e9'/%3E%3C/linearGradient%3E%3C/defs%3E%3Crect width='64' height='64' rx='15' fill='url(%23g)'/%3E%3Cpath d='M17 45V19L32 34L47 19V45' fill='none' stroke='%23fff' stroke-width='7.5' stroke-linecap='round' stroke-linejoin='round'/%3E%3C/svg%3E" />
  <title>{{.Email}} - {{.L.TitleSuffix}}</title>
  <style>
    :root {
      color-scheme: light dark;
      --bg: #f4f6fa;
      --surface: #ffffff;
      --surface-subtle: #f8fafc;
      --border: rgba(15, 23, 42, 0.09);
      --text: #0f172a;
      --text-muted: #64748b;
      --accent: #2563eb;
      --accent-soft: rgba(37, 99, 235, 0.1);
      --ok: #16a34a;
      --ok-soft: rgba(22, 163, 74, 0.12);
      --warn: #d97706;
      --warn-soft: rgba(217, 119, 6, 0.14);
      --danger: #dc2626;
      --danger-soft: rgba(220, 38, 38, 0.12);
      --shadow: 0 10px 28px -12px rgba(15, 23, 42, 0.12);
    }
    @media (prefers-color-scheme: dark) {
      :root {
        --bg: #0b0f17;
        --surface: #111827;
        --surface-subtle: #161f31;
        --border: rgba(255, 255, 255, 0.1);
        --text: #f1f5f9;
        --text-muted: #94a3b8;
        --accent: #3b82f6;
        --accent-soft: rgba(59, 130, 246, 0.16);
        --ok: #22c55e;
        --ok-soft: rgba(34, 197, 94, 0.16);
        --warn: #f59e0b;
        --warn-soft: rgba(245, 158, 11, 0.16);
        --danger: #ef4444;
        --danger-soft: rgba(239, 68, 68, 0.16);
        --shadow: 0 16px 36px -14px rgba(0, 0, 0, 0.55);
      }
    }
    * { box-sizing: border-box; }
    body {
      margin: 0;
      padding: 24px 16px 48px;
      background: var(--bg);
      color: var(--text);
      font-family: -apple-system, BlinkMacSystemFont, "Inter", "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif;
      line-height: 1.5;
    }
    .container {
      max-width: 820px;
      margin: 0 auto;
      display: flex;
      flex-direction: column;
      gap: 16px;
    }
    .card {
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: 14px;
      padding: 20px;
      box-shadow: var(--shadow);
    }
    .header-row {
      display: flex;
      justify-content: space-between;
      align-items: flex-start;
      gap: 12px;
      flex-wrap: wrap;
    }
    .title {
      margin: 0;
      font-size: 20px;
      font-weight: 700;
      word-break: break-word;
    }
    .subtitle {
      margin-top: 4px;
      font-size: 13px;
      color: var(--text-muted);
    }
    .badge {
      display: inline-flex;
      align-items: center;
      gap: 6px;
      padding: 4px 10px;
      border-radius: 999px;
      font-size: 12px;
      font-weight: 600;
      white-space: nowrap;
    }
    .badge-active { color: var(--ok); background: var(--ok-soft); }
    .badge-disabled, .badge-expired { color: var(--danger); background: var(--danger-soft); }
    .badge-exhausted { color: var(--warn); background: var(--warn-soft); }
    .stats-grid {
      display: grid;
      grid-template-columns: repeat(auto-fit, minmax(160px, 1fr));
      gap: 12px;
      margin-top: 16px;
    }
    .stat-box {
      background: var(--surface-subtle);
      border: 1px solid var(--border);
      border-radius: 10px;
      padding: 12px 14px;
    }
    .stat-label {
      font-size: 12px;
      color: var(--text-muted);
    }
    .stat-value {
      margin-top: 4px;
      font-size: 16px;
      font-weight: 700;
      font-variant-numeric: tabular-nums;
    }
    .stat-sub {
      margin-top: 2px;
      font-size: 12px;
      color: var(--text-muted);
    }
    .progress-wrap {
      margin-top: 16px;
    }
    .progress-head {
      display: flex;
      justify-content: space-between;
      font-size: 12px;
      color: var(--text-muted);
      margin-bottom: 6px;
    }
    .progress-track {
      height: 8px;
      border-radius: 999px;
      background: var(--surface-subtle);
      border: 1px solid var(--border);
      overflow: hidden;
    }
    .progress-bar {
      height: 100%;
      border-radius: 999px;
      background: var(--accent);
      transition: width 0.25s ease;
    }
    .progress-bar.warn { background: var(--warn); }
    .progress-bar.danger { background: var(--danger); }
    .section-title {
      margin: 0 0 12px;
      font-size: 15px;
      font-weight: 600;
    }
    .sub-url-box {
      font-family: "JetBrains Mono", Consolas, Menlo, monospace;
      font-size: 12px;
      background: var(--surface-subtle);
      border: 1px solid var(--border);
      border-radius: 10px;
      padding: 10px 12px;
      word-break: break-all;
      margin-bottom: 12px;
    }
    .btn-row {
      display: flex;
      flex-wrap: wrap;
      gap: 8px;
    }
    .btn {
      appearance: none;
      border: 1px solid var(--border);
      background: var(--surface-subtle);
      color: var(--text);
      border-radius: 8px;
      padding: 7px 12px;
      font-size: 13px;
      font-weight: 500;
      cursor: pointer;
      text-decoration: none;
      display: inline-flex;
      align-items: center;
      gap: 6px;
    }
    .btn:hover {
      border-color: var(--accent);
      color: var(--accent);
    }
    .btn-primary {
      background: var(--accent);
      border-color: var(--accent);
      color: #ffffff;
    }
    .btn-primary:hover {
      opacity: 0.92;
      color: #ffffff;
    }
    .node-list {
      display: flex;
      flex-direction: column;
      gap: 8px;
    }
    .node-item {
      display: flex;
      flex-wrap: wrap;
      justify-content: space-between;
      align-items: center;
      gap: 12px;
      padding: 10px 12px;
      border: 1px solid var(--border);
      border-radius: 10px;
      background: var(--surface-subtle);
    }
    .node-meta {
      min-width: 0;
    }
    .node-name {
      font-size: 14px;
      font-weight: 600;
      word-break: break-word;
    }
    .node-tags {
      margin-top: 3px;
      display: flex;
      flex-wrap: wrap;
      gap: 6px;
      font-size: 12px;
      color: var(--text-muted);
    }
    .pill {
      padding: 1px 7px;
      border-radius: 6px;
      background: var(--accent-soft);
      color: var(--accent);
      font-size: 11px;
      font-weight: 600;
      text-transform: uppercase;
    }
    .empty-tip {
      font-size: 13px;
      color: var(--text-muted);
      padding: 8px 0;
    }
    .toast {
      position: fixed;
      bottom: 24px;
      left: 50%;
      transform: translateX(-50%) translateY(16px);
      background: rgba(15, 23, 42, 0.9);
      color: #fff;
      padding: 8px 16px;
      border-radius: 999px;
      font-size: 13px;
      opacity: 0;
      pointer-events: none;
      transition: opacity 0.2s ease, transform 0.2s ease;
    }
    .toast.show {
      opacity: 1;
      transform: translateX(-50%) translateY(0);
    }
  </style>
</head>
<body>
  <div class="container">
    <div class="card">
      <div class="header-row">
        <div>
          <h1 class="title">{{.Email}}</h1>
          <div class="subtitle">{{.L.SubtitlePrefix}}{{.ResetPolicyText}}</div>
        </div>
        <div style="display:flex;align-items:center;gap:8px;">
          <a class="btn" style="padding:4px 10px;font-size:12px;" href="?html=1&lang={{.ToggleLang}}">{{.ToggleLangLabel}}</a>
          <span class="badge badge-{{.Status}}">{{.StatusText}}</span>
        </div>
      </div>

      <div class="stats-grid">
        <div class="stat-box">
          <div class="stat-label">{{.L.RemainingTraffic}}</div>
          <div class="stat-value">{{.RemainingHuman}}</div>
          <div class="stat-sub">{{.L.TotalQuota}}{{.TotalHuman}}</div>
        </div>
        <div class="stat-box">
          <div class="stat-label">{{.L.UsedTraffic}}</div>
          <div class="stat-value">{{.UsedHuman}}</div>
          <div class="stat-sub">↑ {{.UploadHuman}} · ↓ {{.DownloadHuman}}</div>
        </div>
        <div class="stat-box">
          <div class="stat-label">{{.L.ExpiryTime}}</div>
          <div class="stat-value" id="expiry-text">{{.ExpiryText}}</div>
          <div class="stat-sub">
            {{- if eq .Status "expired"}}{{.L.ExpiredLabel}}{{else if .DaysRemaining}}{{.L.DaysLeftPrefix}}{{.DaysRemaining}}{{.L.DaysLeftSuffix}}{{else}}{{.L.LongTermLabel}}{{end -}}
          </div>
        </div>
        <div class="stat-box">
          <div class="stat-label">{{.L.AvailableNodes}}</div>
          <div class="stat-value">{{.NodeCount}}</div>
          <div class="stat-sub">{{.L.AutoAdaptClients}}</div>
        </div>
      </div>

      {{if gt .TotalBytes 0}}
      <div class="progress-wrap">
        <div class="progress-head">
          <span>{{.L.UsageProgress}}</span>
          <span>{{.UsagePercent}}%</span>
        </div>
        <div class="progress-track">
          <div class="progress-bar {{if ge .UsagePercent 95}}danger{{else if ge .UsagePercent 80}}warn{{end}}" style="width: {{.UsagePercent}}%"></div>
        </div>
      </div>
      {{end}}
    </div>

    <div class="card">
      <h2 class="section-title">{{.L.SubURLSection}}</h2>
      <div class="sub-url-box" id="sub-url-display">{{.SubURL}}</div>
      <div class="btn-row">
        <button type="button" class="btn btn-primary" data-copy-key="subUrl">{{.L.CopyUniversal}}</button>
        <button type="button" class="btn" data-copy-key="clashUrl">{{.L.CopyClash}}</button>
        <button type="button" class="btn" data-copy-key="singboxUrl">{{.L.CopySingbox}}</button>
        <button type="button" class="btn" data-copy-key="rawUrl">{{.L.CopyRaw}}</button>
      </div>
      <div class="btn-row" style="margin-top: 10px;">
        <a class="btn" id="open-clash" href="#">{{.L.ImportClash}}</a>
        <a class="btn" id="open-singbox" href="#">{{.L.ImportSingbox}}</a>
        <a class="btn" id="open-hiddify" href="#">{{.L.ImportHiddify}}</a>
      </div>
    </div>

    <div class="card">
      <h2 class="section-title">{{.L.NodeListTitle}} ({{.NodeCount}})</h2>
      {{if eq .NodeCount 0}}
      <div class="empty-tip">
        {{if ne .Status "active"}}{{.L.InactivePrefix}}{{.StatusText}}{{.L.InactiveSuffix}}{{else}}{{.L.EmptyActiveTip}}{{end}}
      </div>
      {{else}}
      <div class="node-list">
        {{range $idx, $node := .Nodes}}
        <div class="node-item">
          <div class="node-meta">
            <div class="node-name">{{$node.NodeName}}{{if $node.InboundRemark}} · {{$node.InboundRemark}}{{end}}</div>
            <div class="node-tags">
              <span class="pill">{{$node.Protocol}}</span>
              {{if $node.CoreType}}<span>{{$.L.CoreLabel}}: {{$node.CoreType}}</span>{{end}}
              {{if gt $node.Port 0}}<span>{{$.L.PortLabel}}: {{$node.Port}}</span>{{end}}
            </div>
          </div>
          {{if or $node.Link $node.ClashConfig}}
          <div class="btn-row">
            <button type="button" class="btn" data-node-idx="{{$idx}}">{{$.L.CopyLink}}</button>
            {{if $node.YamabikoConfig}}
            <button type="button" class="btn" data-node-idx="{{$idx}}" data-yamabiko>{{$.L.CopyYamabiko}}</button>
            {{end}}
          </div>
          {{end}}
        </div>
        {{end}}
      </div>
      {{end}}
    </div>
  </div>

  <div class="toast" id="toast">{{.L.CopiedToast}}</div>
  <script id="mcui-sub-data" type="application/json">{{.PayloadJSON}}</script>
  <script>
    (function () {
      var dataEl = document.getElementById('mcui-sub-data');
      var data = {};
      try { data = JSON.parse(dataEl ? dataEl.textContent : '{}'); } catch (e) {}

      function resolveAbsolute(u) {
        if (!u) return '';
        if (/^https?:\/\//i.test(u)) return u;
        return window.location.origin + (u.charAt(0) === '/' ? u : '/' + u);
      }

      var urls = {
        subUrl: resolveAbsolute(data.subUrl),
        clashUrl: resolveAbsolute(data.clashUrl),
        singboxUrl: resolveAbsolute(data.singboxUrl),
        rawUrl: resolveAbsolute(data.rawUrl)
      };

      var subBox = document.getElementById('sub-url-display');
      if (subBox && urls.subUrl) subBox.textContent = urls.subUrl;

      var expiryEl = document.getElementById('expiry-text');
      if (expiryEl && data.expiryTime > 0) {
        try {
          var d = new Date(data.expiryTime);
          if (!isNaN(d.getTime())) {
            expiryEl.textContent = d.toLocaleString();
          }
        } catch (e) {}
      }

      var clashLink = document.getElementById('open-clash');
      if (clashLink && urls.clashUrl) {
        clashLink.href = 'clash://install-config?url=' + encodeURIComponent(urls.clashUrl) + '&name=' + encodeURIComponent(data.email || 'mcui');
      }
      var sbLink = document.getElementById('open-singbox');
      if (sbLink && urls.singboxUrl) {
        sbLink.href = 'sing-box://import-remote-profile?url=' + encodeURIComponent(urls.singboxUrl) + '#' + encodeURIComponent(data.email || 'mcui');
      }
      var hidLink = document.getElementById('open-hiddify');
      if (hidLink && urls.singboxUrl) {
        hidLink.href = 'hiddify://import/' + urls.singboxUrl + '#' + encodeURIComponent(data.email || 'mcui');
      }

      var toastTimer;
      function showToast(msg) {
        var toast = document.getElementById('toast');
        if (!toast) return;
        toast.textContent = msg;
        toast.classList.add('show');
        clearTimeout(toastTimer);
        toastTimer = setTimeout(function () { toast.classList.remove('show'); }, 1800);
      }

      function copyText(text) {
        if (!text) return;
        if (navigator.clipboard && navigator.clipboard.writeText) {
          navigator.clipboard.writeText(text).then(function () {
            showToast('{{js .L.CopiedToast}}');
          }).catch(function () { fallbackCopy(text); });
          return;
        }
        fallbackCopy(text);
      }

      function fallbackCopy(text) {
        var ta = document.createElement('textarea');
        ta.value = text;
        ta.style.position = 'fixed';
        ta.style.opacity = '0';
        document.body.appendChild(ta);
        ta.select();
        try {
          document.execCommand('copy');
          showToast('{{js .L.CopiedToast}}');
        } catch (e) {
          showToast('{{js .L.CopyFailedToast}}');
        }
        document.body.removeChild(ta);
      }

      document.querySelectorAll('[data-copy-key]').forEach(function (btn) {
        btn.addEventListener('click', function () {
          var key = btn.getAttribute('data-copy-key');
          copyText(urls[key] || '');
        });
      });

      document.querySelectorAll('[data-node-idx]').forEach(function (btn) {
        btn.addEventListener('click', function () {
          var idx = parseInt(btn.getAttribute('data-node-idx') || '-1', 10);
          var nodes = Array.isArray(data.nodes) ? data.nodes : [];
          var node = nodes[idx];
          if (node) copyText(btn.hasAttribute('data-yamabiko') ? node.yamabikoConfig : node.link || node.clashConfig);
        });
      });
    })();
  </script>
</body>
</html>
`))

type subPageLabels struct {
	TitleSuffix      string
	SubtitlePrefix   string
	RemainingTraffic string
	TotalQuota       string
	UsedTraffic      string
	ExpiryTime       string
	ExpiredLabel     string
	DaysLeftPrefix   string
	DaysLeftSuffix   string
	LongTermLabel    string
	AvailableNodes   string
	AutoAdaptClients string
	UsageProgress    string
	SubURLSection    string
	CopyUniversal    string
	CopyClash        string
	CopySingbox      string
	CopyRaw          string
	ImportClash      string
	ImportSingbox    string
	ImportHiddify    string
	NodeListTitle    string
	InactivePrefix   string
	InactiveSuffix   string
	EmptyActiveTip   string
	CoreLabel        string
	PortLabel        string
	CopyLink         string
	CopyYamabiko     string
	CopiedToast      string
	CopyFailedToast  string
}

var (
	subLabelsZH = subPageLabels{
		TitleSuffix:      "订阅详情",
		SubtitlePrefix:   "订阅状态与节点概览 · 重置策略：",
		RemainingTraffic: "剩余流量",
		TotalQuota:       "总配额：",
		UsedTraffic:      "已用流量",
		ExpiryTime:       "到期时间",
		ExpiredLabel:     "已到期",
		DaysLeftPrefix:   "剩余 ",
		DaysLeftSuffix:   " 天",
		LongTermLabel:    "长期有效",
		AvailableNodes:   "可用节点数",
		AutoAdaptClients: "自动适配 Clash / sing-box / 通用客户端",
		UsageProgress:    "流量使用进度",
		SubURLSection:    "订阅地址与客户端导入",
		CopyUniversal:    "复制通用订阅",
		CopyClash:        "复制 Clash / Mihomo 订阅",
		CopySingbox:      "复制 sing-box 订阅",
		CopyRaw:          "复制原始节点链接",
		ImportClash:      "导入 Clash",
		ImportSingbox:    "导入 sing-box",
		ImportHiddify:    "导入 Hiddify",
		NodeListTitle:    "可用节点列表",
		InactivePrefix:   "当前订阅处于「",
		InactiveSuffix:   "」状态，暂不返回节点。",
		EmptyActiveTip:   "当前暂无可用节点，请联系管理员确认节点与入站绑定状态。",
		CoreLabel:        "内核",
		PortLabel:        "端口",
		CopyLink:         "复制链接",
		CopyYamabiko:     "复制 Yamabiko TOML",
		CopiedToast:      "已复制到剪贴板",
		CopyFailedToast:  "复制失败，请手动复制",
	}
	subLabelsEN = subPageLabels{
		TitleSuffix:      "Subscription",
		SubtitlePrefix:   "Subscription overview · Reset policy: ",
		RemainingTraffic: "Remaining Traffic",
		TotalQuota:       "Quota: ",
		UsedTraffic:      "Used Traffic",
		ExpiryTime:       "Expiration",
		ExpiredLabel:     "Expired",
		DaysLeftPrefix:   "",
		DaysLeftSuffix:   " days left",
		LongTermLabel:    "No expiration",
		AvailableNodes:   "Available Nodes",
		AutoAdaptClients: "Auto-adapts for Clash / sing-box / universal clients",
		UsageProgress:    "Traffic Usage",
		SubURLSection:    "Subscription URLs & Quick Import",
		CopyUniversal:    "Copy Universal URL",
		CopyClash:        "Copy Clash / Mihomo",
		CopySingbox:      "Copy sing-box",
		CopyRaw:          "Copy Raw Links",
		ImportClash:      "Import to Clash",
		ImportSingbox:    "Import to sing-box",
		ImportHiddify:    "Import to Hiddify",
		NodeListTitle:    "Nodes",
		InactivePrefix:   "Subscription status is \"",
		InactiveSuffix:   "\" — no nodes returned.",
		EmptyActiveTip:   "No active nodes yet. Please contact your administrator.",
		CoreLabel:        "Core",
		PortLabel:        "Port",
		CopyLink:         "Copy Link",
		CopyYamabiko:     "Copy Yamabiko TOML",
		CopiedToast:      "Copied to clipboard",
		CopyFailedToast:  "Copy failed, please copy manually",
	}
)

type subPageView struct {
	SubscriptionInfo
	PayloadJSON     template.JS
	HTMLLang        string
	ToggleLang      string
	ToggleLangLabel string
	L               subPageLabels
}

// RenderSubscriptionHTML renders a self-contained HTML status page for browser visitors.
func RenderSubscriptionHTML(info SubscriptionInfo) ([]byte, error) {
	return RenderSubscriptionHTMLWithLang(info, "zh")
}

// RenderSubscriptionHTMLWithLang renders the subscription HTML status page in "zh" or "en".
func RenderSubscriptionHTMLWithLang(info SubscriptionInfo, lang string) ([]byte, error) {
	isEn := strings.HasPrefix(strings.ToLower(strings.TrimSpace(lang)), "en")
	payload, err := json.Marshal(info)
	if err != nil {
		payload = []byte("{}")
	}
	view := subPageView{
		SubscriptionInfo: info,
		PayloadJSON:      template.JS(payload),
		HTMLLang:         "zh-CN",
		ToggleLang:       "en",
		ToggleLangLabel:  "EN",
		L:                subLabelsZH,
	}
	if isEn {
		view.HTMLLang = "en"
		view.ToggleLang = "zh"
		view.ToggleLangLabel = "中文"
		view.L = subLabelsEN
	}
	var buf bytes.Buffer
	err = subPageTmpl.Execute(&buf, view)
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
