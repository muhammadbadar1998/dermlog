package api

import (
	"net/http"

	"dermlog/internal/auth"
	"dermlog/internal/store"
)

func (s *Server) handleListSwitches(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	includeArchived := r.URL.Query().Get("include_archived") == "1" || r.URL.Query().Get("include_archived") == "true"
	switches, err := s.store.ListSwitches(r.Context(), u.ID, includeArchived)
	if err != nil {
		handleStoreErr(w, err, "list switches")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"switches": switches})
}

func (s *Server) handleCreateSwitch(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	var in store.SwitchInput
	if err := decodeJSON(w, r, 128<<10, &in); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	sw, err := s.store.CreateSwitch(r.Context(), u.ID, in)
	if err != nil {
		handleStoreErr(w, err, "create switch")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"switch": sw})
}

func (s *Server) handleUpdateSwitch(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	switchID := r.PathValue("id")
	var in store.SwitchInput
	if err := decodeJSON(w, r, 128<<10, &in); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	sw, err := s.store.UpdateSwitch(r.Context(), u.ID, switchID, in)
	if err != nil {
		handleStoreErr(w, err, "update switch")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"switch": sw})
}

func (s *Server) handleDeleteSwitch(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	switchID := r.PathValue("id")
	if err := s.store.DeleteSwitch(r.Context(), u.ID, switchID); err != nil {
		handleStoreErr(w, err, "delete switch")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleScanSwitch(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	switchID := r.PathValue("id")
	var body struct {
		Keywords []string `json:"keywords"`
	}
	// Body is optional; ignore EOF-like decode failure when empty.
	if r.ContentLength > 0 {
		if err := decodeJSON(w, r, 128<<10, &body); err != nil {
			writeError(w, http.StatusBadRequest, "Invalid JSON payload")
			return
		}
	}
	matches, err := s.store.ScanSwitchKeywords(r.Context(), u.ID, switchID, body.Keywords)
	if err != nil {
		handleStoreErr(w, err, "scan switch keywords")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"matches": matches})
}

func (s *Server) handleBulkTagSwitch(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	switchID := r.PathValue("id")
	var body struct {
		EntryIDs []string `json:"entry_ids"`
		State    *int     `json:"state"` // 1, 0, or null
		Source   string   `json:"source"`
	}
	if err := decodeJSON(w, r, 512<<10, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	updated, err := s.store.BulkSetSwitchState(r.Context(), u.ID, switchID, body.EntryIDs, body.State, body.Source)
	if err != nil {
		handleStoreErr(w, err, "bulk tag switch")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"updated": updated})
}
