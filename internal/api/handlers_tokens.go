package api

import (
	"net/http"
	"time"

	"dermlog/internal/auth"
)

func (s *Server) handleListTokens(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	tokens, err := s.store.ListUserTokens(r.Context(), u.ID)
	if err != nil {
		handleStoreErr(w, err, "list api tokens")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tokens": tokens})
}

func (s *Server) handleCreateToken(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	var body struct {
		Name        string `json:"name"`
		ExpiresDays int    `json:"expires_days"`
	}
	if err := decodeJSON(w, r, 64<<10, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	var expiresIn time.Duration
	if body.ExpiresDays > 0 {
		if body.ExpiresDays > 3650 {
			body.ExpiresDays = 3650
		}
		expiresIn = time.Duration(body.ExpiresDays) * 24 * time.Hour
	}
	tok, rawToken, err := s.store.CreatePersonalToken(r.Context(), u.ID, body.Name, expiresIn)
	if err != nil {
		handleStoreErr(w, err, "create personal token")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"token":        tok,
		"access_token": rawToken,
	})
}

func (s *Server) handleRevokeToken(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	tokenID := r.PathValue("id")
	if err := s.store.RevokeUserToken(r.Context(), u.ID, tokenID); err != nil {
		handleStoreErr(w, err, "revoke api token")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
