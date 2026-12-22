package api

import (
	"errors"
	"log/slog"
	"net/http"

	"dermlog/internal/auth"
	"dermlog/internal/store"
)

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	if err := s.db.Ping(r.Context()); err != nil {
		slog.Error("healthz db ping failed", "err", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "error"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleAuthConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"googleEnabled":  s.oauth.Enabled(),
		"devAuthEnabled": s.cfg.DevAuthEnabled && s.cfg.IsLocalhost(),
		"devAdminEmail":  s.cfg.FirstAdminEmail,
	})
}

func (s *Server) handleGoogleLogin(w http.ResponseWriter, r *http.Request) {
	if err := s.oauth.StartLogin(w, r); err != nil {
		if errors.Is(err, auth.ErrOAuthDisabled) {
			http.Redirect(w, r, "/?error=oauth_disabled#login", http.StatusFound)
			return
		}
		slog.Error("start google oauth", "err", err)
		http.Redirect(w, r, "/?error=oauth_failed#login", http.StatusFound)
	}
}

func (s *Server) handleGoogleCallback(w http.ResponseWriter, r *http.Request) {
	identity, inviteToken, err := s.oauth.HandleCallback(w, r)
	if err != nil {
		slog.Warn("google oauth callback failed", "err", err)
		http.Redirect(w, r, "/?error=oauth_failed#login", http.StatusFound)
		return
	}

	user, err := s.store.AuthorizeAndUpsertOAuthUser(r.Context(), *identity, inviteToken, s.cfg.AdminEmails)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotInvited):
			http.Redirect(w, r, "/?error=not_invited#login", http.StatusFound)
		case errors.Is(err, store.ErrAccountDisabled):
			http.Redirect(w, r, "/?error=account_disabled#login", http.StatusFound)
		default:
			slog.Error("oauth user upsert failed", "err", err)
			http.Redirect(w, r, "/?error=oauth_failed#login", http.StatusFound)
		}
		return
	}

	if err := auth.CreateSessionCookie(w, r, s.store, user.ID, s.cfg.CookieSecure); err != nil {
		slog.Error("create session cookie failed", "err", err)
		http.Redirect(w, r, "/?error=oauth_failed#login", http.StatusFound)
		return
	}

	if rt := auth.ConsumeReturnToCookie(w, r, s.cfg.SessionSecret, s.cfg.CookieSecure); rt != "" {
		http.Redirect(w, r, rt, http.StatusFound)
		return
	}
	http.Redirect(w, r, "/#log", http.StatusFound)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	tok := auth.ReadSessionToken(r)
	if tok != "" {
		if err := s.store.DeleteSession(r.Context(), tok); err != nil {
			slog.Warn("delete session failed", "err", err)
		}
	}
	auth.ClearSessionCookie(w, s.cfg.CookieSecure)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"user": u})
}

func (s *Server) handleUpdatePreferences(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	var body struct {
		WeatherCity string   `json:"weather_city"`
		WeatherLat  *float64 `json:"weather_lat"`
		WeatherLon  *float64 `json:"weather_lon"`
	}
	if err := decodeJSON(w, r, 64<<10, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	updated, err := s.store.UpdateUserWeatherLocation(r.Context(), u.ID, body.WeatherCity, body.WeatherLat, body.WeatherLon)
	if err != nil {
		handleStoreErr(w, err, "update user preferences")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": updated})
}

func (s *Server) handleWeatherSearch(w http.ResponseWriter, r *http.Request) {
	if s.weather == nil {
		writeJSON(w, http.StatusOK, map[string]any{"results": []any{}})
		return
	}
	q := r.URL.Query().Get("q")
	results, err := s.weather.SearchCities(r.Context(), q)
	if err != nil {
		slog.Warn("weather city search failed", "err", err)
		writeError(w, http.StatusBadGateway, "Could not search cities right now")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}
