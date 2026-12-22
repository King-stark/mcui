package server

import (
	"net/http"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/pkg/proto"
)

func (s *Server) handleListSubscriptionRemotes(w http.ResponseWriter, r *http.Request, _ *model.User) {
	rows, err := s.subSvc.ListRemotes(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, proto.APIEnvelope[any]{Msg: "cannot load remote subscriptions"})
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[any]{Success: true, Obj: rows})
}

func (s *Server) handleSaveSubscriptionRemote(w http.ResponseWriter, r *http.Request, user *model.User) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var body struct{ Name, URL string }
	var row model.SubscriptionRemote
	if !decodeCatalogBody(w, r, &body) || !catalogSaveID(w, r, &row.ID) {
		return
	}
	row.Name, row.URL = body.Name, body.URL
	err := s.subSvc.SaveRemote(r.Context(), &row)
	s.writeCatalogMutation(w, r, user, "remote", row.ID, row, err)
}

func (s *Server) handleRefreshSubscriptionRemote(w http.ResponseWriter, r *http.Request, user *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	row, err := s.subSvc.RefreshRemote(r.Context(), id)
	s.writeCatalogMutation(w, r, user, "remote", id, row, err)
}

func (s *Server) handleDeleteSubscriptionRemote(w http.ResponseWriter, r *http.Request, user *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	err := s.subSvc.DeleteRemote(r.Context(), id)
	s.writeCatalogMutation(w, r, user, "remote", id, nil, err)
}
