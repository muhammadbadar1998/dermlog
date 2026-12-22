package api

import (
	"net/http"

	"dermlog/internal/auth"
	"dermlog/internal/store"
)

func (s *Server) handleListExperiments(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	changes, err := s.store.ListRoutineChanges(r.Context(), u.ID)
	if err != nil {
		handleStoreErr(w, err, "list routine changes")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"experiments": changes})
}

func (s *Server) handleCreateExperiment(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	var in store.RoutineChangeInput
	if err := decodeJSON(w, r, 64<<10, &in); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	rc, err := s.store.CreateRoutineChange(r.Context(), u.ID, in)
	if err != nil {
		handleStoreErr(w, err, "create routine change")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"experiment": rc})
}

func (s *Server) handleUpdateExperiment(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	id := r.PathValue("id")
	var in store.RoutineChangeInput
	if err := decodeJSON(w, r, 64<<10, &in); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	rc, err := s.store.UpdateRoutineChange(r.Context(), u.ID, id, in)
	if err != nil {
		handleStoreErr(w, err, "update routine change")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"experiment": rc})
}

func (s *Server) handleDeleteExperiment(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	id := r.PathValue("id")
	if err := s.store.DeleteRoutineChange(r.Context(), u.ID, id); err != nil {
		handleStoreErr(w, err, "delete routine change")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
