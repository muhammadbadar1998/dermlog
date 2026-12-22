package auth

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"dermlog/internal/config"
	"dermlog/internal/store"
)

// DevLoginHandler allows testing the full invite-only authorization flow locally
// before Google OAuth credentials are configured. Strictly gated to localhost.
func DevLoginHandler(cfg *config.Config, st *store.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !cfg.DevAuthEnabled || !cfg.IsLocalhost() {
			http.NotFound(w, r)
			return
		}

		var body struct {
			Email       string `json:"email"`
			Name        string `json:"name"`
			InviteToken string `json:"invite_token"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
			writeAuthError(w, http.StatusBadRequest, "Invalid JSON payload")
			return
		}
		email := strings.ToLower(strings.TrimSpace(body.Email))
		if email == "" || !strings.Contains(email, "@") {
			writeAuthError(w, http.StatusBadRequest, "Valid email is required")
			return
		}
		name := strings.TrimSpace(body.Name)
		if name == "" {
			local, _, _ := strings.Cut(email, "@")
			name = local
		}

		sum := sha256.Sum256([]byte("dev:" + email))
		devSub := "dev_" + hex.EncodeToString(sum[:12])

		user, err := st.AuthorizeAndUpsertOAuthUser(
			r.Context(),
			store.OAuthIdentity{
				GoogleSub: devSub,
				Email:     email,
				Name:      name,
			},
			body.InviteToken,
			cfg.AdminEmails,
		)
		if err != nil {
			switch {
			case errors.Is(err, store.ErrNotInvited):
				writeAuthError(w, http.StatusForbidden, "This email has not been invited.")
			case errors.Is(err, store.ErrAccountDisabled):
				writeAuthError(w, http.StatusForbidden, "This account has been deactivated.")
			default:
				writeAuthError(w, http.StatusInternalServerError, "Login failed")
			}
			return
		}

		if err := CreateSessionCookie(w, r, st, user.ID, cfg.CookieSecure); err != nil {
			writeAuthError(w, http.StatusInternalServerError, "Failed to create session")
			return
		}

		resp := map[string]any{"user": user}
		if rt := ConsumeReturnToCookie(w, r, cfg.SessionSecret, cfg.CookieSecure); rt != "" {
			resp["redirect"] = rt
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(resp)
	}
}
