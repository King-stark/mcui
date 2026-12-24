package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/service"
	"github.com/hurried9326/mcui/pkg/proto"
)

func (s *Server) handleListCloudflareCredentials(w http.ResponseWriter, _ *http.Request, _ *model.User) {
	items, err := s.acmeSvc.CloudflareCredentials()
	if err != nil {
		writeJSON(w, 500, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	writeJSON(w, 200, proto.APIEnvelope[*[]service.CloudflareCredentialView]{Success: true, Obj: &items})
}

func (s *Server) handleSaveCloudflareCredential(w http.ResponseWriter, r *http.Request, user *model.User) {
	var input struct {
		Name  string `json:"name"`
		Token string `json:"token"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&input); err != nil {
		writeJSON(w, 400, proto.APIEnvelope[any]{Msg: "invalid credential request"})
		return
	}
	id := r.PathValue("id")
	item, err := s.acmeSvc.SaveCloudflareCredential(id, input.Name, input.Token)
	if err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "cert.credential.save", id, "failed", false)
		writeJSON(w, 400, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "cert.credential.save", item.ID, r.Method, true)
	writeJSON(w, 200, proto.APIEnvelope[service.CloudflareCredentialView]{Success: true, Obj: item})
}

func (s *Server) handleDeleteCloudflareCredential(w http.ResponseWriter, r *http.Request, user *model.User) {
	id := r.PathValue("id")
	err := s.acmeSvc.DeleteCloudflareCredential(id)
	s.auditSvc.Record(user.Username, s.clientIP(r), "cert.credential.delete", id, "", err == nil)
	if err != nil {
		writeJSON(w, 400, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	writeJSON(w, 200, proto.APIEnvelope[bool]{Success: true, Obj: true})
}

func (s *Server) handleACMEHTTPChallenge(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	value, ok := s.acmeSvc.ChallengeResponse(token)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(value))
}

func (s *Server) handleListManagedCertificates(w http.ResponseWriter, _ *http.Request, _ *model.User) {
	items, err := s.acmeSvc.List()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[*[]service.ManagedCertificateView]{Success: true, Obj: &items})
}

func (s *Server) handleCreateManagedCertificate(w http.ResponseWriter, r *http.Request, user *model.User) {
	var input service.CreateManagedCertificateRequest
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Minute)
	defer cancel()
	item, err := s.acmeSvc.Create(ctx, input)
	if input.DNSNodeID != 0 {
		s.auditSvc.Record(user.Username, s.clientIP(r), "cert.dns", strings.Join(input.Domains, ","), fmt.Sprintf("node=%d addresses=%v certificate=%s", input.DNSNodeID, input.DNSAddresses, item.ID), item.ID != "")
	}
	if err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "cert.create", strings.Join(input.Domains, ","), err.Error(), false)
		writeJSON(w, http.StatusBadGateway, proto.APIEnvelope[service.ManagedCertificateView]{Msg: err.Error(), Obj: item})
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "cert.create", strings.Join(item.Domains, ","), fmt.Sprintf("id=%s challenge=%s", item.ID, item.Challenge), true)
	writeJSON(w, http.StatusCreated, proto.APIEnvelope[service.ManagedCertificateView]{Success: true, Obj: item})
}

func (s *Server) handleRenewManagedCertificate(w http.ResponseWriter, r *http.Request, user *model.User) {
	id := r.PathValue("id")
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Minute)
	defer cancel()
	item, err := s.acmeSvc.Renew(ctx, id)
	if err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "cert.renew", id, err.Error(), false)
		writeJSON(w, http.StatusBadGateway, proto.APIEnvelope[service.ManagedCertificateView]{Msg: err.Error(), Obj: item})
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "cert.renew", id, strings.Join(item.Domains, ","), true)
	writeJSON(w, http.StatusOK, proto.APIEnvelope[service.ManagedCertificateView]{Success: true, Obj: item})
}

func (s *Server) handleDeployManagedCertificate(w http.ResponseWriter, r *http.Request, user *model.User) {
	id := r.PathValue("id")
	var input struct {
		NodeIDs []uint `json:"nodeIds"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	item, err := s.acmeSvc.Deploy(ctx, id, input.NodeIDs)
	if err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "cert.deploy", id, err.Error(), false)
		writeJSON(w, http.StatusBadGateway, proto.APIEnvelope[service.ManagedCertificateView]{Msg: err.Error(), Obj: item})
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "cert.deploy", id, fmt.Sprintf("nodes=%v", input.NodeIDs), true)
	writeJSON(w, http.StatusOK, proto.APIEnvelope[service.ManagedCertificateView]{Success: true, Obj: item})
}

func (s *Server) handleDeleteManagedCertificate(w http.ResponseWriter, r *http.Request, user *model.User) {
	id := strings.TrimSpace(r.PathValue("id"))
	if err := s.acmeSvc.Delete(id); err != nil {
		s.auditSvc.Record(user.Username, s.clientIP(r), "cert.delete", id, err.Error(), false)
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: fmt.Sprintf("delete certificate: %v", err)})
		return
	}
	s.auditSvc.Record(user.Username, s.clientIP(r), "cert.delete", id, "deleted", true)
	writeJSON(w, http.StatusOK, proto.APIEnvelope[bool]{Success: true, Obj: true})
}
