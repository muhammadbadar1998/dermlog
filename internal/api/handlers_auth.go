package api

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"

	"dermlog/internal/auth"
	"dermlog/internal/health"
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
	res, err := s.oauth.HandleCallbackFull(w, r)
	if err != nil {
		slog.Warn("google oauth callback failed", "err", err)
		http.Redirect(w, r, "/?error=oauth_failed#login", http.StatusFound)
		return
	}

	if res.Purpose == "health" {
		tok := auth.ReadSessionToken(r)
		if tok == "" {
			http.Redirect(w, r, "/#settings?health=error", http.StatusFound)
			return
		}
		sessUser, err := s.store.GetUserBySessionToken(r.Context(), tok)
		if err != nil || sessUser.ID != res.UserID {
			slog.Warn("google health callback user mismatch", "err", err)
			http.Redirect(w, r, "/#settings?health=error", http.StatusFound)
			return
		}
		enc, err := health.EncryptTokens(s.cfg.SessionSecret, sessUser.ID, res.Token)
		if err != nil {
			slog.Error("encrypt health tokens failed", "err", err)
			http.Redirect(w, r, "/#settings?health=error", http.StatusFound)
			return
		}
		if err := s.store.UpsertHealthConnection(r.Context(), sessUser.ID, "google_health", enc, strings.Join(health.DefaultScopes, " ")); err != nil {
			slog.Error("save health connection failed", "err", err)
			http.Redirect(w, r, "/#settings?health=error", http.StatusFound)
			return
		}
		http.Redirect(w, r, "/#settings?health=connected", http.StatusFound)
		return
	}

	user, err := s.store.AuthorizeAndUpsertOAuthUser(r.Context(), *res.Identity, res.InviteToken, s.cfg.AdminEmails)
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
		WeatherCity *string  `json:"weather_city"`
		WeatherLat  *float64 `json:"weather_lat"`
		WeatherLon  *float64 `json:"weather_lon"`
		Theme       *string  `json:"theme"`
	}
	if err := decodeJSON(w, r, 64<<10, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	updated := u
	var err error
	if body.WeatherCity != nil || body.WeatherLat != nil || body.WeatherLon != nil {
		city := ""
		if body.WeatherCity != nil {
			city = *body.WeatherCity
		}
		updated, err = s.store.UpdateUserWeatherLocation(r.Context(), u.ID, city, body.WeatherLat, body.WeatherLon)
		if err != nil {
			handleStoreErr(w, err, "update user weather preferences")
			return
		}
	}
	if body.Theme != nil {
		updated, err = s.store.UpdateUserTheme(r.Context(), u.ID, *body.Theme)
		if err != nil {
			handleStoreErr(w, err, "update user theme")
			return
		}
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

func (s *Server) handleWeatherReverse(w http.ResponseWriter, r *http.Request) {
	latStr := r.URL.Query().Get("lat")
	lonStr := r.URL.Query().Get("lon")
	lat, errLat := strconv.ParseFloat(latStr, 64)
	lon, errLon := strconv.ParseFloat(lonStr, 64)
	if errLat != nil || errLon != nil ||
		math.IsNaN(lat) || math.IsInf(lat, 0) ||
		math.IsNaN(lon) || math.IsInf(lon, 0) ||
		lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		writeError(w, http.StatusBadRequest, "Invalid latitude or longitude")
		return
	}

	// Round to ~1 km precision for privacy before reverse-geocoding or returning.
	lat = math.Round(lat*100) / 100
	lon = math.Round(lon*100) / 100

	label := fmt.Sprintf("%.2f, %.2f", lat, lon)
	if s.weather != nil {
		if resolved, err := s.weather.ReverseGeocode(r.Context(), lat, lon); err != nil {
			slog.Warn("weather reverse geocode failed", "err", err)
		} else if resolved != "" {
			label = resolved
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"label":     label,
		"latitude":  lat,
		"longitude": lon,
	})
}

func (s *Server) handleWeatherCurrent(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	if u.WeatherLat == nil || u.WeatherLon == nil || s.weather == nil {
		writeJSON(w, http.StatusOK, map[string]any{"configured": false})
		return
	}
	snap, err := s.weather.FetchCurrent(r.Context(), *u.WeatherLat, *u.WeatherLon)
	if err != nil {
		slog.Warn("current weather preview failed", "user_id", u.ID, "err", err)
		writeJSON(w, http.StatusOK, map[string]any{
			"configured":  true,
			"city":        u.WeatherCity,
			"snapshot":    nil,
			"unavailable": true,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"configured": true,
		"city":       u.WeatherCity,
		"snapshot":   snap,
	})
}
