package server

import (
	"net/http"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/sub"
	"github.com/hurried9326/mcui/pkg/proto"
)

func (s *Server) handleListSubscriptionTemplates(w http.ResponseWriter, r *http.Request, _ *model.User) {
	rows, err := s.subSvc.ListTemplates(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, proto.APIEnvelope[any]{Msg: "cannot load subscription templates"})
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[any]{Success: true, Obj: rows})
}

func decodeSubscriptionTemplate(w http.ResponseWriter, r *http.Request) (model.SubscriptionTemplate, bool) {
	var draft model.SubscriptionTemplate
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	ok := decodeCatalogBody(w, r, &draft)
	return draft, ok
}

func (s *Server) handlePreviewSubscriptionTemplate(w http.ResponseWriter, r *http.Request, _ *model.User) {
	draft, ok := decodeSubscriptionTemplate(w, r)
	if !ok {
		return
	}
	content, err := sub.PreviewTemplate(draft)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, proto.APIEnvelope[any]{Msg: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, proto.APIEnvelope[map[string]string]{Success: true, Obj: map[string]string{"content": content}})
}

func (s *Server) handleSaveSubscriptionTemplate(w http.ResponseWriter, r *http.Request, user *model.User) {
	draft, ok := decodeSubscriptionTemplate(w, r)
	if !ok || !catalogSaveID(w, r, &draft.ID) {
		return
	}
	err := s.subSvc.SaveTemplate(r.Context(), &draft)
	s.writeCatalogMutation(w, r, user, "template", draft.ID, draft, err)
}

func (s *Server) handleDeleteSubscriptionTemplate(w http.ResponseWriter, r *http.Request, user *model.User) {
	id, ok := parseUintParam(w, r, "id")
	if !ok {
		return
	}
	err := s.subSvc.DeleteTemplate(r.Context(), id)
	s.writeCatalogMutation(w, r, user, "template", id, nil, err)
}
