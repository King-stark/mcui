package server

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"html/template"
	"math"
	"net/http"
	"time"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/service"
	"github.com/hurried9326/mcui/pkg/proto"
)

//go:embed public_status.html
var statusHTML string

type statusMetric struct {
	Value   string
	Width   string
	Level   string
	Numeric int
	Valid   bool
}

type statusViewRow struct {
	Alias        string
	Online       bool
	CPU          *statusMetric
	Memory       *statusMetric
	Disk         *statusMetric
	HasFreshData bool
}

type statusSummary struct {
	Total        int
	Online       int
	Offline      int
	State        string
	Availability string
	AvailWidth   string
	GridClass    string
	UseBarStrip  bool
	AvgCPU       *statusMetric
	AvgMemory    *statusMetric
	AvgDisk      *statusMetric
}

type statusPageData struct {
	Title       string
	Theme       string
	ThemeColor  string
	ColorScheme string
	Layout      string
	English     bool
	ShowCPU     bool
	ShowMemory  bool
	ShowDisk    bool
	ShowMetrics bool
	UpdatedAt   string
	Summary     statusSummary
	Rows        []statusViewRow
}

func formatStatusMetric(v *float64) *statusMetric {
	if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) {
		return nil
	}
	val := math.Max(0, *v)
	clamped := math.Min(100, val)
	level := "ok"
	if val >= 90 {
		level = "crit"
	} else if val >= 70 {
		level = "warn"
	}
	return &statusMetric{
		Value:   fmt.Sprintf("%.1f%%", val),
		Width:   fmt.Sprintf("%.1f%%", clamped),
		Level:   level,
		Numeric: int(math.Round(clamped)),
		Valid:   true,
	}
}

func averageStatusMetric(sum float64, count int) *statusMetric {
	if count == 0 {
		return nil
	}
	avg := sum / float64(count)
	return formatStatusMetric(&avg)
}

func buildStatusPageData(cfg service.StatusSettings, rows []service.PublicStatusRow, english bool, now time.Time) statusPageData {
	viewRows := make([]statusViewRow, 0, len(rows))
	var onlineCount int
	var cpuSum, memSum, diskSum float64
	var cpuN, memN, diskN int

	for _, r := range rows {
		if r.Online {
			onlineCount++
		}
		vr := statusViewRow{
			Alias:  r.Alias,
			Online: r.Online,
		}
		if cfg.CPU {
			if m := formatStatusMetric(r.CPU); m != nil {
				vr.CPU = m
				vr.HasFreshData = true
				cpuSum += math.Max(0, *r.CPU)
				cpuN++
			}
		}
		if cfg.Memory {
			if m := formatStatusMetric(r.Memory); m != nil {
				vr.Memory = m
				vr.HasFreshData = true
				memSum += math.Max(0, *r.Memory)
				memN++
			}
		}
		if cfg.Disk {
			if m := formatStatusMetric(r.Disk); m != nil {
				vr.Disk = m
				vr.HasFreshData = true
				diskSum += math.Max(0, *r.Disk)
				diskN++
			}
		}
		viewRows = append(viewRows, vr)
	}

	total := len(viewRows)
	offlineCount := total - onlineCount
	state := "empty"
	avail := "—"
	availWidth := "0%"
	if total > 0 {
		pct := 100 * float64(onlineCount) / float64(total)
		availWidth = fmt.Sprintf("%.1f%%", pct)
		if pct == math.Trunc(pct) {
			avail = fmt.Sprintf("%.0f%%", pct)
		} else {
			avail = fmt.Sprintf("%.1f%%", pct)
		}
		switch {
		case offlineCount == 0:
			state = "operational"
		case onlineCount == 0:
			state = "down"
		default:
			state = "degraded"
		}
	}

	gridClass := ""
	if cfg.Layout == "cards" {
		switch total {
		case 1:
			gridClass = "cols-1"
		case 2:
			gridClass = "cols-2"
		}
	}

	colorScheme := "light dark"
	themeColor := "#f5f7fb"
	switch cfg.Theme {
	case "dark":
		colorScheme = "dark"
		themeColor = "#090e17"
	case "light":
		colorScheme = "light"
		themeColor = "#f5f7fb"
	}

	return statusPageData{
		Title:       cfg.Title,
		Theme:       cfg.Theme,
		ThemeColor:  themeColor,
		ColorScheme: colorScheme,
		Layout:      cfg.Layout,
		English:     english,
		ShowCPU:     cfg.CPU,
		ShowMemory:  cfg.Memory,
		ShowDisk:    cfg.Disk,
		ShowMetrics: cfg.CPU || cfg.Memory || cfg.Disk,
		UpdatedAt:   now.UTC().Format("2006-01-02 15:04:05 UTC"),
		Summary: statusSummary{
			Total:        total,
			Online:       onlineCount,
			Offline:      offlineCount,
			State:        state,
			Availability: avail,
			AvailWidth:   availWidth,
			GridClass:    gridClass,
			UseBarStrip:  total > 0 && total <= 48,
			AvgCPU:       averageStatusMetric(cpuSum, cpuN),
			AvgMemory:    averageStatusMetric(memSum, memN),
			AvgDisk:      averageStatusMetric(diskSum, diskN),
		},
		Rows: viewRows,
	}
}

var statusTemplate = template.Must(template.New("status").Parse(statusHTML))

func (s *Server) statusPathAvailable() bool {
	return !service.PathsConflict("/status", s.effectiveBasePath()) && !service.PathsConflict("/status", s.effectiveSubPath())
}

func (s *Server) handleGetStatusSettings(w http.ResponseWriter, _ *http.Request, _ *model.User) {
	cfg, err := s.statsSvc.StatusSettings()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, proto.APIEnvelope[any]{Msg: "cannot read status settings"})
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[service.StatusSettings]{Success: true, Obj: cfg})
}

func (s *Server) handleSetStatusSettings(w http.ResponseWriter, r *http.Request, user *model.User) {
	var cfg service.StatusSettings
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cfg); err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: "invalid status settings"})
		return
	}
	if cfg.Enabled && !s.statusPathAvailable() {
		writeJSON(w, http.StatusConflict, proto.APIEnvelope[any]{Msg: "/status conflicts with panel or subscription path"})
		return
	}
	if err := s.statsSvc.SetStatusSettings(cfg); err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "settings.status", "/status", fmt.Sprintf("enabled=%t nodes=%d cpu=%t memory=%t disk=%t", cfg.Enabled, len(cfg.Nodes), cfg.CPU, cfg.Memory, cfg.Disk), true)
	s.handleGetStatusSettings(w, r, user)
}

func (s *Server) servePublicStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.NotFound(w, r)
		return
	}
	now := time.Now()
	if !s.allowAgentRequest("public-status:"+s.clientIP(r), 60, now) {
		http.Error(w, "Too many requests", http.StatusTooManyRequests)
		return
	}
	cfg, err := s.statsSvc.StatusSettings()
	if err != nil || !cfg.Enabled {
		http.NotFound(w, r)
		return
	}
	rows, err := s.statsSvc.PublicStatusRows(cfg, s.tunnels.IsOnline)
	if err != nil {
		http.Error(w, "Unavailable", http.StatusServiceUnavailable)
		return
	}
	page := buildStatusPageData(cfg, rows, r.URL.Query().Get("lang") == "en", now)
	var buf bytes.Buffer
	if err := statusTemplate.Execute(&buf, page); err != nil {
		http.Error(w, "Unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = buf.WriteTo(w)
}
