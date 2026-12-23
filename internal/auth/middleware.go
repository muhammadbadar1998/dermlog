package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"dermlog/internal/config"
	"dermlog/internal/store"
)

type ctxKey string

const userCtxKey ctxKey = "dermlog_user"

// UserFromContext returns the authenticated *store.User stored by RequireAuth.
func UserFromContext(ctx context.Context) *store.User {
	u, _ := ctx.Value(userCtxKey).(*store.User)
	return u
}

// WithUser attaches a user to the given context (also useful in tests).
func WithUser(ctx context.Context, u *store.User) context.Context {
	return context.WithValue(ctx, userCtxKey, u)
}

// SecurityHeaders attaches strict security headers compatible with our self-hosted PWA.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "camera=(self), microphone=(self), geolocation=(self)")
		formAction := "'self'"
		if strings.HasPrefix(r.URL.Path, "/oauth/") {
			// Allow OAuth 2.1 consent POST to 302-redirect back to external agent redirect URIs.
			formAction = "'self' https: http:"
		}
		h.Set("Content-Security-Policy",
			"default-src 'self'; "+
				"script-src 'self'; "+
				"style-src 'self' 'unsafe-inline'; "+
				"img-src 'self' data: blob: https:; "+
				"connect-src 'self'; "+
				"font-src 'self'; "+
				"manifest-src 'self'; "+
				"worker-src 'self'; "+
				"frame-ancestors 'none'; "+
				"base-uri 'self'; "+
				"form-action "+formAction)
		next.ServeHTTP(w, r)
	})
}

// CSRFProtect verifies mutating requests come from our own app via either
// `X-Requested-With: fetch` or a matching same-origin `Origin` header.
func CSRFProtect(cfg *config.Config, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		if strings.EqualFold(r.Header.Get("X-Requested-With"), "fetch") {
			next.ServeHTTP(w, r)
			return
		}
		if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
			if isSameOrigin(origin, r, cfg) {
				next.ServeHTTP(w, r)
				return
			}
		}
		writeAuthError(w, http.StatusForbidden, "CSRF check failed")
	})
}

func isSameOrigin(origin string, r *http.Request, cfg *config.Config) bool {
	if strings.EqualFold(strings.TrimRight(origin, "/"), strings.TrimRight(cfg.BaseURL, "/")) {
		return true
	}
	ou, err := url.Parse(origin)
	if err != nil || ou.Host == "" {
		return false
	}
	reqHost := r.Host
	if cfg.TrustProxy {
		if fh := strings.TrimSpace(r.Header.Get("X-Forwarded-Host")); fh != "" {
			reqHost = strings.TrimSpace(strings.Split(fh, ",")[0])
		}
	}
	return strings.EqualFold(ou.Host, reqHost)
}

// RequireAuth ensures a valid session cookie is present and attaches the user to context.
func RequireAuth(st *store.Store, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := ReadSessionToken(r)
		if tok == "" {
			writeAuthError(w, http.StatusUnauthorized, "Authentication required")
			return
		}
		user, err := st.GetUserBySessionToken(r.Context(), tok)
		if err != nil {
			writeAuthError(w, http.StatusUnauthorized, "Session expired or invalid")
			return
		}
		next.ServeHTTP(w, r.WithContext(WithUser(r.Context(), user)))
	})
}

// RequireWidgetAuth authenticates either a Bearer Personal API Token (stateless, no CSRF needed)
// or falls back to standard CSRF-protected browser session cookies.
func RequireWidgetAuth(cfg *config.Config, st *store.Store, next http.Handler) http.Handler {
	sessionHandler := CSRFProtect(cfg, RequireAuth(st, next))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHdr := strings.TrimSpace(r.Header.Get("Authorization"))
		if len(authHdr) > 7 && strings.EqualFold(authHdr[:7], "bearer ") {
			token := strings.TrimSpace(authHdr[7:])
			user, _, err := st.GetUserByAPIToken(r.Context(), token)
			if err != nil {
				writeAuthError(w, http.StatusUnauthorized, "Invalid or expired API token")
				return
			}
			next.ServeHTTP(w, r.WithContext(WithUser(r.Context(), user)))
			return
		}
		sessionHandler.ServeHTTP(w, r)
	})
}

// RequireAdmin ensures the authenticated user has role "admin".
func RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := UserFromContext(r.Context())
		if u == nil || u.Role != "admin" {
			writeAuthError(w, http.StatusForbidden, "Admin access required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeAuthError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
