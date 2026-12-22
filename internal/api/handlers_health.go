package api

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"dermlog/internal/auth"
	"dermlog/internal/health"
	"dermlog/internal/store"
)

func (s *Server) handleGoogleHealthConnect(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	if err := s.oauth.StartHealthConnect(w, r, u.ID, health.DefaultScopes); err != nil {
		if errors.Is(err, auth.ErrOAuthDisabled) {
			http.Redirect(w, r, "/#settings?health=disabled", http.StatusFound)
			return
		}
		slog.Error("start google health connect", "err", err)
		http.Redirect(w, r, "/#settings?health=error", http.StatusFound)
	}
}

func (s *Server) handleHealthStatus(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	hc, err := s.store.GetHealthConnection(r.Context(), u.ID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeJSON(w, http.StatusOK, map[string]any{
				"connected":      false,
				"google_enabled": s.oauth.Enabled(),
			})
			return
		}
		handleStoreErr(w, err, "get health status")
		return
	}
	scopes := []string{}
	if strings.TrimSpace(hc.Scopes) != "" {
		scopes = strings.Split(hc.Scopes, " ")
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"connected":      true,
		"google_enabled": s.oauth.Enabled(),
		"provider":       hc.Provider,
		"scopes":         scopes,
		"connected_at":   hc.ConnectedAt,
		"last_synced_at": hc.LastSyncedAt,
	})
}

func (s *Server) handleHealthSync(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	if s.health == nil {
		writeError(w, http.StatusServiceUnavailable, "Google Health integration is not enabled on this server")
		return
	}

	var body struct {
		Date string `json:"date"`
	}
	_ = decodeJSON(w, r, 16<<10, &body)
	targetDate := strings.TrimSpace(body.Date)
	if _, err := time.Parse("2006-01-02", targetDate); err != nil {
		targetDate = time.Now().UTC().Format("2006-01-02")
	}

	hc, err := s.store.GetHealthConnection(r.Context(), u.ID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "Fitbit / Google Health is not connected yet")
			return
		}
		handleStoreErr(w, err, "get health connection")
		return
	}

	tok, err := health.DecryptTokens(s.cfg.SessionSecret, u.ID, hc.EncryptedTokens)
	if err != nil {
		slog.Warn("decrypt health token failed", "user_id", u.ID, "err", err)
		writeJSON(w, http.StatusUnauthorized, map[string]any{
			"error":              "Stored Google Health token could not be read — please reconnect.",
			"reconnect_required": true,
		})
		return
	}

	if !tok.Valid() && tok.RefreshToken != "" && s.oauth.Enabled() {
		refreshed, err := s.oauth.RefreshHealthToken(r.Context(), tok, health.DefaultScopes)
		if err != nil {
			slog.Warn("refresh health token failed", "user_id", u.ID, "err", err)
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"error":              "Google Health session expired — please reconnect.",
				"reconnect_required": true,
			})
			return
		}
		tok = refreshed
		if enc, err := health.EncryptTokens(s.cfg.SessionSecret, u.ID, tok); err == nil {
			_ = s.store.UpsertHealthConnection(r.Context(), u.ID, hc.Provider, enc, hc.Scopes)
		}
	}

	summary, err := s.health.FetchDaySummary(r.Context(), tok.AccessToken, targetDate)
	if errors.Is(err, health.ErrTokenExpired) {
		// Try one refresh if we haven't already just refreshed.
		if tok.RefreshToken != "" && s.oauth.Enabled() {
			refreshed, rErr := s.oauth.RefreshHealthToken(r.Context(), tok, health.DefaultScopes)
			if rErr == nil {
				if enc, encErr := health.EncryptTokens(s.cfg.SessionSecret, u.ID, refreshed); encErr == nil {
					_ = s.store.UpsertHealthConnection(r.Context(), u.ID, hc.Provider, enc, hc.Scopes)
				}
				summary, err = s.health.FetchDaySummary(r.Context(), refreshed.AccessToken, targetDate)
			}
		}
	}
	if errors.Is(err, health.ErrTokenExpired) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{
			"error":              "Google Health session expired — please reconnect.",
			"reconnect_required": true,
		})
		return
	}
	if err != nil {
		slog.Warn("health sync failed", "user_id", u.ID, "err", err)
		writeError(w, http.StatusBadGateway, "Could not sync Fitbit / Google Health right now")
		return
	}

	if err := s.store.TouchHealthSynced(r.Context(), u.ID); err != nil {
		slog.Warn("touch health synced failed", "user_id", u.ID, "err", err)
	}
	writeJSON(w, http.StatusOK, summary)
}

func (s *Server) handleHealthDisconnect(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	if err := s.store.DeleteHealthConnection(r.Context(), u.ID); err != nil {
		handleStoreErr(w, err, "disconnect health")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
