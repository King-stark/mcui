package server

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"time"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/service"
	"github.com/hurried9326/mcui/pkg/proto"
)

//go:embed public_status.html
var statusHTML string

var statusTemplate = template.Must(template.New("status").Funcs(template.FuncMap{
	"pct": func(v *float64) string { return fmt.Sprintf("%.1f%%", *v) },
}).Parse(statusHTML))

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
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.NotFound(w, r)
		return
	}
	if !s.allowAgentRequest("public-status:"+s.clientIP(r), 60, time.Now()) {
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
	page := struct {
		Title, Theme, Layout string
		English              bool
		Rows                 []service.PublicStatusRow
	}{cfg.Title, cfg.Theme, cfg.Layout, r.URL.Query().Get("lang") == "en", rows}
	var buf bytes.Buffer
	if err := statusTemplate.Execute(&buf, page); err != nil {
		http.Error(w, "Unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = buf.WriteTo(w)
}
