package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"

	"dermlog/internal/config"
	"dermlog/internal/store"
)

const (
	oauthStateCookieName = "dermlog_oauth_state"
	oauthStateTTL        = 10 * time.Minute
	googleUserInfoURL    = "https://openidconnect.googleapis.com/v1/userinfo"
)

var (
	ErrOAuthDisabled   = errors.New("google oauth is not configured")
	ErrOAuthState      = errors.New("invalid or expired oauth state")
	ErrEmailUnverified = errors.New("google account email is not verified")
)

type oauthCookiePayload struct {
	State       string `json:"s"`
	Verifier    string `json:"v"`
	InviteToken string `json:"i,omitempty"`
	Purpose     string `json:"p,omitempty"`
	UserID      string `json:"u,omitempty"`
	Exp         int64  `json:"e"`
}

// CallbackResult holds the outcome of handling a Google OAuth callback.
type CallbackResult struct {
	Purpose     string
	UserID      string
	InviteToken string
	Identity    *store.OAuthIdentity
	Token       *oauth2.Token
}

// OAuthService handles Google OAuth2 authorization code flow with PKCE S256
// and HMAC-signed short-lived state cookies.
type OAuthService struct {
	cfg         *config.Config
	oauthConfig *oauth2.Config
	httpClient  *http.Client
}

// NewOAuthService initializes Google OAuth2 if credentials are configured.
func NewOAuthService(cfg *config.Config) *OAuthService {
	var oc *oauth2.Config
	if cfg.GoogleEnabled() {
		oc = &oauth2.Config{
			ClientID:     cfg.GoogleClientID,
			ClientSecret: cfg.GoogleClientSecret,
			RedirectURL:  cfg.BaseURL + "/auth/google/callback",
			Scopes:       []string{"openid", "email", "profile"},
			Endpoint:     google.Endpoint,
		}
	}
	return &OAuthService{
		cfg:         cfg,
		oauthConfig: oc,
		httpClient:  &http.Client{Timeout: 10 * time.Second},
	}
}

// Enabled reports whether Google OAuth is active.
func (o *OAuthService) Enabled() bool {
	return o.oauthConfig != nil
}

// StartLogin sets a signed state/PKCE/invite cookie and redirects the user to Google.
func (o *OAuthService) StartLogin(w http.ResponseWriter, r *http.Request) error {
	if !o.Enabled() {
		return ErrOAuthDisabled
	}

	stateBytes := make([]byte, 24)
	if _, err := rand.Read(stateBytes); err != nil {
		return err
	}
	state := base64.RawURLEncoding.EncodeToString(stateBytes)
	verifier := oauth2.GenerateVerifier()
	inviteToken := strings.TrimSpace(r.URL.Query().Get("invite"))

	payload := oauthCookiePayload{
		State:       state,
		Verifier:    verifier,
		InviteToken: inviteToken,
		Exp:         time.Now().UTC().Add(oauthStateTTL).Unix(),
	}
	signed, err := signPayload(payload, o.cfg.SessionSecret)
	if err != nil {
		return err
	}

	http.SetCookie(w, &http.Cookie{
		Name:     oauthStateCookieName,
		Value:    signed,
		Path:     "/auth/google",
		HttpOnly: true,
		Secure:   o.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(oauthStateTTL.Seconds()),
	})

	authURL := o.oauthConfig.AuthCodeURL(
		state,
		oauth2.AccessTypeOnline,
		oauth2.S256ChallengeOption(verifier),
		oauth2.SetAuthURLParam("prompt", "select_account"),
	)
	http.Redirect(w, r, authURL, http.StatusFound)
	return nil
}

// StartHealthConnect begins an incremental Google OAuth2 flow requesting Google Health scopes
// with offline access so refresh tokens can be stored encrypted per user.
func (o *OAuthService) StartHealthConnect(w http.ResponseWriter, r *http.Request, userID string, scopes []string) error {
	if !o.Enabled() {
		return ErrOAuthDisabled
	}

	stateBytes := make([]byte, 24)
	if _, err := rand.Read(stateBytes); err != nil {
		return err
	}
	state := base64.RawURLEncoding.EncodeToString(stateBytes)
	verifier := oauth2.GenerateVerifier()

	payload := oauthCookiePayload{
		State:    state,
		Verifier: verifier,
		Purpose:  "health",
		UserID:   userID,
		Exp:      time.Now().UTC().Add(oauthStateTTL).Unix(),
	}
	signed, err := signPayload(payload, o.cfg.SessionSecret)
	if err != nil {
		return err
	}

	http.SetCookie(w, &http.Cookie{
		Name:     oauthStateCookieName,
		Value:    signed,
		Path:     "/auth/google",
		HttpOnly: true,
		Secure:   o.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(oauthStateTTL.Seconds()),
	})

	hc := *o.oauthConfig
	hc.Scopes = append([]string{"openid", "email"}, scopes...)
	authURL := hc.AuthCodeURL(
		state,
		oauth2.AccessTypeOffline,
		oauth2.S256ChallengeOption(verifier),
		oauth2.SetAuthURLParam("prompt", "consent"),
		oauth2.SetAuthURLParam("include_granted_scopes", "true"),
	)
	http.Redirect(w, r, authURL, http.StatusFound)
	return nil
}

// RefreshHealthToken refreshes an expired Google Health OAuth2 token using its refresh token.
func (o *OAuthService) RefreshHealthToken(ctx context.Context, tok *oauth2.Token, scopes []string) (*oauth2.Token, error) {
	if !o.Enabled() {
		return nil, ErrOAuthDisabled
	}
	if tok == nil || tok.RefreshToken == "" {
		return nil, errors.New("missing refresh token")
	}
	hc := *o.oauthConfig
	hc.Scopes = append([]string{"openid", "email"}, scopes...)
	ctx = context.WithValue(ctx, oauth2.HTTPClient, o.httpClient)
	return hc.TokenSource(ctx, tok).Token()
}

// HandleCallback validates the state cookie, exchanges the authorization code using
// PKCE, fetches verified Google userinfo, and returns the identity + invite token.
func (o *OAuthService) HandleCallback(w http.ResponseWriter, r *http.Request) (*store.OAuthIdentity, string, error) {
	res, err := o.HandleCallbackFull(w, r)
	if err != nil {
		return nil, "", err
	}
	return res.Identity, res.InviteToken, nil
}

// HandleCallbackFull validates the state cookie and exchanges the authorization code,
// returning either a login identity or a Google Health token depending on cookie Purpose.
func (o *OAuthService) HandleCallbackFull(w http.ResponseWriter, r *http.Request) (*CallbackResult, error) {
	if !o.Enabled() {
		return nil, ErrOAuthDisabled
	}

	// Clear the one-shot OAuth state cookie regardless of outcome.
	http.SetCookie(w, &http.Cookie{
		Name:     oauthStateCookieName,
		Value:    "",
		Path:     "/auth/google",
		HttpOnly: true,
		Secure:   o.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})

	if errParam := r.URL.Query().Get("error"); errParam != "" {
		return nil, fmt.Errorf("google oauth error: %s", errParam)
	}

	stateParam := r.URL.Query().Get("state")
	code := r.URL.Query().Get("code")
	if stateParam == "" || code == "" {
		return nil, ErrOAuthState
	}

	c, err := r.Cookie(oauthStateCookieName)
	if err != nil {
		return nil, ErrOAuthState
	}
	payload, err := verifyPayload(c.Value, o.cfg.SessionSecret)
	if err != nil {
		return nil, ErrOAuthState
	}
	if payload.Exp < time.Now().UTC().Unix() {
		return nil, ErrOAuthState
	}
	if !hmac.Equal([]byte(payload.State), []byte(stateParam)) {
		return nil, ErrOAuthState
	}

	ctx := context.WithValue(r.Context(), oauth2.HTTPClient, o.httpClient)
	token, err := o.oauthConfig.Exchange(ctx, code, oauth2.VerifierOption(payload.Verifier))
	if err != nil {
		return nil, fmt.Errorf("exchange code: %w", err)
	}

	if payload.Purpose == "health" {
		return &CallbackResult{
			Purpose: "health",
			UserID:  payload.UserID,
			Token:   token,
		}, nil
	}

	identity, err := o.fetchUserInfo(r.Context(), token)
	if err != nil {
		return nil, err
	}
	return &CallbackResult{
		Purpose:     "login",
		InviteToken: payload.InviteToken,
		Identity:    identity,
		Token:       token,
	}, nil
}

func (o *OAuthService) fetchUserInfo(ctx context.Context, token *oauth2.Token) (*store.OAuthIdentity, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, googleUserInfoURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	resp, err := o.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch userinfo: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("google userinfo returned %d", resp.StatusCode)
	}

	var info struct {
		Sub           string `json:"sub"`
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		Name          string `json:"name"`
		Picture       string `json:"picture"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return nil, fmt.Errorf("decode userinfo: %w", err)
	}
	if !info.EmailVerified {
		return nil, ErrEmailUnverified
	}
	if strings.TrimSpace(info.Email) == "" || strings.TrimSpace(info.Sub) == "" {
		return nil, errors.New("incomplete google profile")
	}

	return &store.OAuthIdentity{
		GoogleSub: info.Sub,
		Email:     strings.ToLower(strings.TrimSpace(info.Email)),
		Name:      strings.TrimSpace(info.Name),
		AvatarURL: strings.TrimSpace(info.Picture),
	}, nil
}

func signPayload(p oauthCookiePayload, secret []byte) (string, error) {
	raw, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	encoded := base64.RawURLEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(encoded))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return encoded + "." + sig, nil
}

func verifyPayload(cookieVal string, secret []byte) (*oauthCookiePayload, error) {
	encoded, sig, ok := strings.Cut(cookieVal, ".")
	if !ok || encoded == "" || sig == "" {
		return nil, ErrOAuthState
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(encoded))
	expected := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(sig), []byte(expected)) {
		return nil, ErrOAuthState
	}
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return nil, ErrOAuthState
	}
	var p oauthCookiePayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, ErrOAuthState
	}
	return &p, nil
}

const returnToCookieName = "dermlog_return_to"

// SetReturnToCookie stores a signed short-lived return path strictly restricted
// to /oauth/authorize so post-login redirects complete MCP OAuth consent flows.
func SetReturnToCookie(w http.ResponseWriter, secret []byte, targetPath string, secure bool) {
	if !strings.HasPrefix(targetPath, "/oauth/authorize") {
		return
	}
	payload := oauthCookiePayload{
		State: targetPath,
		Exp:   time.Now().UTC().Add(oauthStateTTL).Unix(),
	}
	signed, err := signPayload(payload, secret)
	if err != nil {
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     returnToCookieName,
		Value:    signed,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(oauthStateTTL.Seconds()),
	})
}

// ConsumeReturnToCookie validates, clears, and returns the saved /oauth/authorize path, if any.
func ConsumeReturnToCookie(w http.ResponseWriter, r *http.Request, secret []byte, secure bool) string {
	c, err := r.Cookie(returnToCookieName)
	if err != nil {
		return ""
	}
	http.SetCookie(w, &http.Cookie{
		Name:     returnToCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
	p, err := verifyPayload(c.Value, secret)
	if err != nil || p.Exp < time.Now().UTC().Unix() {
		return ""
	}
	if !strings.HasPrefix(p.State, "/oauth/authorize") {
		return ""
	}
	return p.State
}
