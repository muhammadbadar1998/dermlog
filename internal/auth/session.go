package auth

import (
	"net/http"
	"time"

	"dermlog/internal/store"
)

const (
	SessionCookieName = "dermlog_session"
	SessionTTL        = 30 * 24 * time.Hour
)

// CreateSessionCookie stores a hashed session in SQLite and sets an HttpOnly cookie.
func CreateSessionCookie(w http.ResponseWriter, r *http.Request, st *store.Store, userID string, secure bool) error {
	token, err := st.CreateSession(r.Context(), userID, r.UserAgent(), SessionTTL)
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(SessionTTL.Seconds()),
	})
	return nil
}

// ClearSessionCookie removes the session cookie from the browser.
func ClearSessionCookie(w http.ResponseWriter, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

// ReadSessionToken extracts the session token from the request cookie.
func ReadSessionToken(r *http.Request) string {
	c, err := r.Cookie(SessionCookieName)
	if err != nil {
		return ""
	}
	return c.Value
}
