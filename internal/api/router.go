package api

import (
	"io/fs"
	"net/http"
	"strings"

	"dermlog/internal/auth"
	"dermlog/internal/config"
	"dermlog/internal/db"
	"dermlog/internal/health"
	"dermlog/internal/mcp"
	"dermlog/internal/photos"
	"dermlog/internal/store"
	"dermlog/internal/weather"
)

// Server bundles HTTP handlers and their shared dependencies.
type Server struct {
	cfg     *config.Config
	db      *db.DB
	store   *store.Store
	photos  *photos.Storage
	oauth   *auth.OAuthService
	weather *weather.Client
	health  *health.Client
	mcp     *mcp.Server
	webFS   fs.FS
}

// NewServer constructs an API Server and returns its root http.Handler.
func NewServer(
	cfg *config.Config,
	database *db.DB,
	st *store.Store,
	ps *photos.Storage,
	oauthSvc *auth.OAuthService,
	weatherClient *weather.Client,
	healthClient *health.Client,
	webFS fs.FS,
) http.Handler {
	s := &Server{
		cfg:     cfg,
		db:      database,
		store:   st,
		photos:  ps,
		oauth:   oauthSvc,
		weather: weatherClient,
		health:  healthClient,
		mcp:     mcp.NewServer(cfg, st, weatherClient),
		webFS:   webFS,
	}

	mux := http.NewServeMux()

	// Public / health / auth routes
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /auth/config", s.handleAuthConfig)
	mux.HandleFunc("GET /auth/google/login", s.handleGoogleLogin)
	mux.HandleFunc("GET /auth/google/callback", s.handleGoogleCallback)
	mux.Handle("POST /auth/dev/login", auth.CSRFProtect(cfg, auth.DevLoginHandler(cfg, st)))
	mux.Handle("POST /auth/logout", auth.CSRFProtect(cfg, http.HandlerFunc(s.handleLogout)))

	// Authenticated API helper
	authed := func(h http.HandlerFunc) http.Handler {
		return auth.CSRFProtect(cfg, auth.RequireAuth(st, h))
	}
	adminOnly := func(h http.HandlerFunc) http.Handler {
		return auth.CSRFProtect(cfg, auth.RequireAuth(st, auth.RequireAdmin(h)))
	}

	mux.Handle("GET /api/me", authed(s.handleMe))
	mux.Handle("PUT /api/me/preferences", authed(s.handleUpdatePreferences))
	mux.Handle("GET /api/weather/search", authed(s.handleWeatherSearch))
	mux.Handle("GET /api/weather/reverse", authed(s.handleWeatherReverse))
	mux.Handle("GET /api/weather/current", authed(s.handleWeatherCurrent))

	// Google Health / Fitbit incremental OAuth & sync
	mux.Handle("GET /auth/google/health/connect", auth.RequireAuth(st, http.HandlerFunc(s.handleGoogleHealthConnect)))
	mux.Handle("GET /api/health/status", authed(s.handleHealthStatus))
	mux.Handle("POST /api/health/sync", authed(s.handleHealthSync))
	mux.Handle("DELETE /api/health/connection", authed(s.handleHealthDisconnect))

	// Entries
	mux.Handle("GET /api/entries", authed(s.handleListEntries))
	mux.Handle("POST /api/entries", authed(s.handleCreateEntry))
	mux.Handle("GET /api/entries/suggestions", authed(s.handleGetSuggestions))
	mux.Handle("POST /api/entries/suggestions/hide", authed(s.handleHideSuggestion))
	mux.Handle("DELETE /api/entries/suggestions/hide", authed(s.handleUnhideSuggestion))
	mux.Handle("GET /api/entries/summary", authed(s.handleGetSummary))
	mux.Handle("GET /api/entries/calendar", authed(s.handleGetCalendar))

	// Mobile Home Screen widgets & Shortcuts (Bearer API token OR session cookie)
	mux.Handle("GET /api/widget/today", auth.RequireWidgetAuth(cfg, st, http.HandlerFunc(s.handleWidgetToday)))
	mux.Handle("POST /api/widget/quick", auth.RequireWidgetAuth(cfg, st, http.HandlerFunc(s.handleWidgetQuick)))
	mux.Handle("GET /api/entries/{id}", authed(s.handleGetEntry))
	mux.Handle("PUT /api/entries/{id}", authed(s.handleUpdateEntry))
	mux.Handle("DELETE /api/entries/{id}", authed(s.handleDeleteEntry))
	mux.Handle("POST /api/entries/{id}/moisturize", authed(s.handleIncrementMoisturizer))
	mux.Handle("PUT /api/entries/{id}/switches/{switchId}", authed(s.handleSetEntrySwitch))

	// Photos
	mux.Handle("GET /api/photos", authed(s.handleListPhotos))
	mux.Handle("POST /api/entries/{id}/photos", authed(s.handleUploadPhoto))
	mux.Handle("GET /api/photos/{id}", authed(s.handleGetPhoto))
	mux.Handle("PATCH /api/photos/{id}", authed(s.handleUpdatePhoto))
	mux.Handle("DELETE /api/photos/{id}", authed(s.handleDeletePhoto))

	// Switches
	mux.Handle("GET /api/switches", authed(s.handleListSwitches))
	mux.Handle("POST /api/switches", authed(s.handleCreateSwitch))
	mux.Handle("PUT /api/switches/{id}", authed(s.handleUpdateSwitch))
	mux.Handle("DELETE /api/switches/{id}", authed(s.handleDeleteSwitch))
	mux.Handle("POST /api/switches/{id}/scan", authed(s.handleScanSwitch))
	mux.Handle("POST /api/switches/{id}/bulk-tag", authed(s.handleBulkTagSwitch))

	// Routine changes / experiments
	mux.Handle("GET /api/experiments", authed(s.handleListExperiments))
	mux.Handle("POST /api/experiments", authed(s.handleCreateExperiment))
	mux.Handle("PUT /api/experiments/{id}", authed(s.handleUpdateExperiment))
	mux.Handle("DELETE /api/experiments/{id}", authed(s.handleDeleteExperiment))

	// Insights & export
	mux.Handle("POST /api/insights/analyze", authed(s.handleAnalyzeSituation))
	mux.Handle("GET /api/insights/ranking", authed(s.handleRankSwitches))
	mux.Handle("GET /api/export", authed(s.handleExport))

	// Connected Agents / Personal API tokens
	mux.Handle("GET /api/tokens", authed(s.handleListTokens))
	mux.Handle("POST /api/tokens", authed(s.handleCreateToken))
	mux.Handle("DELETE /api/tokens/{id}", authed(s.handleRevokeToken))

	// Remote MCP Server & OAuth 2.1 (no CSRFProtect — uses PKCE / Bearer token auth)
	mux.HandleFunc("GET /.well-known/oauth-protected-resource", s.mcp.HandleProtectedResourceMetadata)
	mux.HandleFunc("OPTIONS /.well-known/oauth-protected-resource", s.mcp.HandleOptions)
	mux.HandleFunc("GET /.well-known/oauth-protected-resource/mcp", s.mcp.HandleProtectedResourceMetadata)
	mux.HandleFunc("OPTIONS /.well-known/oauth-protected-resource/mcp", s.mcp.HandleOptions)
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", s.mcp.HandleAuthServerMetadata)
	mux.HandleFunc("OPTIONS /.well-known/oauth-authorization-server", s.mcp.HandleOptions)
	mux.HandleFunc("POST /oauth/register", s.mcp.HandleRegister)
	mux.HandleFunc("OPTIONS /oauth/register", s.mcp.HandleOptions)
	mux.HandleFunc("GET /oauth/authorize", s.mcp.HandleAuthorizeGet)
	mux.HandleFunc("POST /oauth/authorize", s.mcp.HandleAuthorizePost)
	mux.HandleFunc("POST /oauth/token", s.mcp.HandleToken)
	mux.HandleFunc("OPTIONS /oauth/token", s.mcp.HandleOptions)
	mux.HandleFunc("POST /mcp", s.mcp.HandleMCP)
	mux.HandleFunc("GET /mcp", s.mcp.HandleMCP)
	mux.HandleFunc("DELETE /mcp", s.mcp.HandleMCP)
	mux.HandleFunc("OPTIONS /mcp", s.mcp.HandleMCP)

	// Admin invite & user management
	mux.Handle("GET /api/admin/invites", adminOnly(s.handleListInvites))
	mux.Handle("POST /api/admin/invites", adminOnly(s.handleCreateInvite))
	mux.Handle("DELETE /api/admin/invites/{id}", adminOnly(s.handleRevokeInvite))
	mux.Handle("GET /api/admin/users", adminOnly(s.handleListUsers))
	mux.Handle("PATCH /api/admin/users/{id}", adminOnly(s.handleUpdateUser))

	// Static PWA fallback
	if webFS != nil {
		fileServer := http.FileServer(http.FS(webFS))
		mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
			path := strings.TrimPrefix(r.URL.Path, "/")
			if strings.HasPrefix(path, "api/") || strings.HasPrefix(path, "auth/") ||
				strings.HasPrefix(path, "oauth/") || strings.HasPrefix(path, ".well-known/") ||
				path == "mcp" || strings.HasPrefix(path, "mcp/") {
				writeError(w, http.StatusNotFound, "Not found")
				return
			}
			if path == "sw.js" {
				w.Header().Set("Cache-Control", "no-cache")
				w.Header().Set("Service-Worker-Allowed", "/")
			} else if strings.HasSuffix(path, ".js") || strings.HasSuffix(path, ".css") || strings.HasSuffix(path, ".webmanifest") {
				w.Header().Set("Cache-Control", "no-cache")
			}
			if path != "" {
				if info, err := fs.Stat(webFS, path); err == nil && !info.IsDir() {
					fileServer.ServeHTTP(w, r)
					return
				}
			}
			// SPA fallback: serve index.html
			data, err := fs.ReadFile(webFS, "index.html")
			if err != nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
		})
	}

	return auth.SecurityHeaders(mux)
}
