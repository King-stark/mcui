package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/sub"
	"github.com/hurried9326/mcui/pkg/proto"
	"gorm.io/gorm"
)

func (s *Server) registerSubscriptionCatalog(mux *http.ServeMux) {
	register := func(pattern string, handler adminHandler) {
		admin := s.requireAdmin(handler)
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			admin(w, r)
		})
	}
	register("GET /api/subscriptions/groups", s.handleListSubscriptionGroups)
	register("POST /api/subscriptions/groups", s.handleSaveSubscriptionGroup)
	register("PUT /api/subscriptions/groups/{id}", s.handleSaveSubscriptionGroup)
	register("DELETE /api/subscriptions/groups/{id}", s.handleDeleteSubscriptionGroup)
	register("GET /api/subscriptions/remotes", s.handleListSubscriptionRemotes)
	register("POST /api/subscriptions/remotes", s.handleSaveSubscriptionRemote)
	register("PUT /api/subscriptions/remotes/{id}", s.handleSaveSubscriptionRemote)
	register("POST /api/subscriptions/remotes/{id}/refresh", s.handleRefreshSubscriptionRemote)
	register("DELETE /api/subscriptions/remotes/{id}", s.handleDeleteSubscriptionRemote)
	register("GET /api/subscriptions/profiles", s.handleListSubscriptionProfiles)
	register("POST /api/subscriptions/profiles", s.handleSaveSubscriptionProfile)
	register("PUT /api/subscriptions/profiles/{id}", s.handleSaveSubscriptionProfile)
	register("DELETE /api/subscriptions/profiles/{id}", s.handleDeleteSubscriptionProfile)
	register("POST /api/subscriptions/preview", s.handleSubscriptionDraftPreview)
	register("GET /api/subscriptions/templates", s.handleListSubscriptionTemplates)
	register("POST /api/subscriptions/templates", s.handleSaveSubscriptionTemplate)
	register("PUT /api/subscriptions/templates/{id}", s.handleSaveSubscriptionTemplate)
	register("DELETE /api/subscriptions/templates/{id}", s.handleDeleteSubscriptionTemplate)
	register("POST /api/subscriptions/templates/preview", s.handlePreviewSubscriptionTemplate)
}

func decodeCatalogBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if dec.Decode(dst) != nil || dec.Decode(new(any)) != io.EOF {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: "invalid subscription JSON"})
		return false
	}
	return true
}

// Only the URL can select a record. A POST must never update an existing row.
func catalogSaveID(w http.ResponseWriter, r *http.Request, id *uint) bool {
	var pathID uint
	if r.Method == http.MethodPut {
		var ok bool
		pathID, ok = parseUintParam(w, r, "id")
		if !ok {
			return false
		}
	}
	if *id != 0 && *id != pathID {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: "unexpected subscription id"})
		return false
	}
	*id = pathID
	return true
}

func (s *Server) writeCatalogMutation(w http.ResponseWriter, r *http.Request, user *model.User, kind string, id uint, obj any, err error) {
	action, status := "update", http.StatusOK
	switch r.Method {
	case http.MethodPost:
		action, status = "create", http.StatusCreated
		if kind == "remote" && r.PathValue("id") != "" {
			action, status = "refresh", http.StatusOK
		}
	case http.MethodDelete:
		action = "delete"
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "subscription_"+kind+"."+action, fmt.Sprintf("%s#%d", kind, id), "", err == nil)
	switch {
	case err == nil:
		writeJSON(w, status, proto.APIEnvelope[any]{Success: true, Obj: obj})
	case errors.Is(err, sub.ErrDefaultProfile), errors.Is(err, sub.ErrGroupInUse), errors.Is(err, sub.ErrTemplateInUse),
		errors.Is(err, sub.ErrRemoteInUse), errors.Is(err, sub.ErrRemoteChanged):
		writeJSON(w, http.StatusConflict, proto.APIEnvelope[any]{Msg: err.Error()})
	case errors.Is(err, gorm.ErrDuplicatedKey), strings.Contains(err.Error(), "UNIQUE constraint failed: subscription_"):
		writeJSON(w, http.StatusConflict, proto.APIEnvelope[any]{Msg: kind + " name already exists"})
	default:
		writeGormErr(w, err)
	}
}

func (s *Server) handleListSubscriptionGroups(w http.ResponseWriter, r *http.Request, _ *model.User) {
	rows, err := s.subSvc.ListGroups(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, proto.APIEnvelope[any]{Msg: "cannot load subscription groups"})
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[any]{Success: true, Obj: rows})
}

func (s *Server) handleSaveSubscriptionGroup(w http.ResponseWriter, r *http.Request, user *model.User) {
	var g model.SubscriptionGroup
	if !decodeCatalogBody(w, r, &g) || !catalogSaveID(w, r, &g.ID) {
		return
	}
	err := s.subSvc.SaveGroup(r.Context(), &g)
	s.writeCatalogMutation(w, r, user, "group", g.ID, g, err)
}

func (s *Server) handleDeleteSubscriptionGroup(w http.ResponseWriter, r *http.Request, user *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	err := s.subSvc.DeleteGroup(r.Context(), id)
	s.writeCatalogMutation(w, r, user, "group", id, nil, err)
}

func (s *Server) handleListSubscriptionProfiles(w http.ResponseWriter, r *http.Request, _ *model.User) {
	rows, err := s.subSvc.ListProfiles(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, proto.APIEnvelope[any]{Msg: "cannot load subscription profiles"})
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[any]{Success: true, Obj: rows})
}

func (s *Server) handleSaveSubscriptionProfile(w http.ResponseWriter, r *http.Request, user *model.User) {
	var p model.SubscriptionProfile
	if !decodeCatalogBody(w, r, &p) || !catalogSaveID(w, r, &p.ID) {
		return
	}
	err := s.subSvc.SaveProfile(r.Context(), &p)
	s.writeCatalogMutation(w, r, user, "profile", p.ID, p, err)
}

func (s *Server) handleDeleteSubscriptionProfile(w http.ResponseWriter, r *http.Request, user *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	err := s.subSvc.DeleteProfile(r.Context(), id)
	s.writeCatalogMutation(w, r, user, "profile", id, nil, err)
}

func (s *Server) handleSubscriptionDraftPreview(w http.ResponseWriter, r *http.Request, _ *model.User) {
	var profile model.SubscriptionProfile
	if !decodeCatalogBody(w, r, &profile) {
		return
	}
	format := r.URL.Query().Get("format")
	switch format {
	case "":
		format = "raw"
	case "raw", "clash", "singbox", "surge", "loon", "qx":
	default:
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: "unsupported subscription format"})
		return
	}
	bundle, err := s.subSvc.BuildDraft(profile)
	if err != nil {
		writeGormErr(w, err)
		return
	}
	output, err := sub.RenderFormat(bundle, format, nil)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[map[string]any]{Success: true, Obj: map[string]any{
		"preview": bundle.Preview,
		"output":  string(output),
	}})
}
