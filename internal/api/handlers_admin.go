package api

import (
	"net/http"
	"strings"
	"time"

	"dermlog/internal/auth"
)

func (s *Server) handleListInvites(w http.ResponseWriter, r *http.Request) {
	invites, err := s.store.ListInvites(r.Context())
	if err != nil {
		handleStoreErr(w, err, "list invites")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"invites": invites})
}

func (s *Server) handleCreateInvite(w http.ResponseWriter, r *http.Request) {
	admin := auth.UserFromContext(r.Context())
	var body struct {
		Type        string `json:"type"` // "email" | "link"
		Email       string `json:"email"`
		Role        string `json:"role"`
		Note        string `json:"note"`
		ExpiresDays int    `json:"expires_days"`
	}
	if err := decodeJSON(w, r, 64<<10, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	var expiresIn time.Duration
	if body.ExpiresDays > 0 {
		if body.ExpiresDays > 365 {
			body.ExpiresDays = 365
		}
		expiresIn = time.Duration(body.ExpiresDays) * 24 * time.Hour
	}

	invType := strings.ToLower(strings.TrimSpace(body.Type))
	if invType == "" {
		if strings.TrimSpace(body.Email) != "" {
			invType = "email"
		} else {
			invType = "link"
		}
	}

	switch invType {
	case "email":
		inv, err := s.store.CreateEmailInvite(r.Context(), body.Email, body.Role, body.Note, admin.ID, expiresIn)
		if err != nil {
			handleStoreErr(w, err, "create email invite")
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"invite": inv})
	case "link":
		inv, rawToken, err := s.store.CreateLinkInvite(r.Context(), body.Email, body.Role, body.Note, admin.ID, expiresIn)
		if err != nil {
			handleStoreErr(w, err, "create link invite")
			return
		}
		inviteURL := s.cfg.BaseURL + "/?invite=" + rawToken
		writeJSON(w, http.StatusCreated, map[string]any{
			"invite":     inv,
			"invite_url": inviteURL,
		})
	default:
		writeError(w, http.StatusBadRequest, "type must be 'email' or 'link'")
	}
}

func (s *Server) handleRevokeInvite(w http.ResponseWriter, r *http.Request) {
	inviteID := r.PathValue("id")
	if err := s.store.RevokeInvite(r.Context(), inviteID); err != nil {
		handleStoreErr(w, err, "revoke invite")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.store.ListUsers(r.Context())
	if err != nil {
		handleStoreErr(w, err, "list users")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
}

func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	admin := auth.UserFromContext(r.Context())
	targetID := r.PathValue("id")
	var body struct {
		Active *bool   `json:"active"`
		Role   *string `json:"role"`
	}
	if err := decodeJSON(w, r, 64<<10, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if body.Active != nil && !*body.Active && targetID == admin.ID {
		writeError(w, http.StatusBadRequest, "You cannot deactivate your own account")
		return
	}
	if body.Role != nil && *body.Role != "admin" && targetID == admin.ID {
		writeError(w, http.StatusBadRequest, "You cannot remove your own admin role")
		return
	}

	var updated any
	if body.Active != nil {
		u, err := s.store.SetUserActive(r.Context(), targetID, *body.Active)
		if err != nil {
			handleStoreErr(w, err, "update user active")
			return
		}
		updated = u
	}
	if body.Role != nil {
		u, err := s.store.SetUserRole(r.Context(), targetID, strings.ToLower(strings.TrimSpace(*body.Role)))
		if err != nil {
			handleStoreErr(w, err, "update user role")
			return
		}
		updated = u
	}
	if updated == nil {
		writeError(w, http.StatusBadRequest, "No fields provided to update")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": updated})
}
