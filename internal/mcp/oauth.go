package mcp

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"dermlog/internal/auth"
	"dermlog/internal/config"
	"dermlog/internal/store"
	"dermlog/internal/weather"
)

const (
	consentCSRFCookie = "dermlog_oauth_csrf"
	oauthAccessTTL    = 24 * time.Hour
)

// Server serves both the MCP Streamable HTTP endpoint (/mcp) and the OAuth 2.1
// authorization endpoints required by remote MCP clients (Gemini, Claude, ChatGPT, etc.).
type Server struct {
	cfg     *config.Config
	store   *store.Store
	weather *weather.Client
}

// NewServer constructs a new MCP + OAuth 2.1 server.
func NewServer(cfg *config.Config, st *store.Store, wc *weather.Client) *Server {
	return &Server{cfg: cfg, store: st, weather: wc}
}

func (s *Server) setCORS(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
	h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Accept, Mcp-Session-Id, MCP-Protocol-Version")
	h.Set("Access-Control-Expose-Headers", "WWW-Authenticate, Mcp-Session-Id")
}

// HandleOptions responds to CORS preflight requests.
func (s *Server) HandleOptions(w http.ResponseWriter, r *http.Request) {
	s.setCORS(w)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) resourceURL() string {
	return strings.TrimRight(s.cfg.BaseURL, "/") + "/mcp"
}

func (s *Server) metadataURL() string {
	return strings.TrimRight(s.cfg.BaseURL, "/") + "/.well-known/oauth-protected-resource"
}

// HandleProtectedResourceMetadata implements RFC 9728.
func (s *Server) HandleProtectedResourceMetadata(w http.ResponseWriter, r *http.Request) {
	s.setCORS(w)
	writeJSON(w, http.StatusOK, map[string]any{
		"resource":                 s.resourceURL(),
		"authorization_servers":    []string{strings.TrimRight(s.cfg.BaseURL, "/")},
		"bearer_methods_supported": []string{"header"},
		"scopes_supported":         []string{"read", "write"},
		"resource_documentation":   strings.TrimRight(s.cfg.BaseURL, "/"),
	})
}

// HandleAuthServerMetadata implements RFC 8414.
func (s *Server) HandleAuthServerMetadata(w http.ResponseWriter, r *http.Request) {
	s.setCORS(w)
	base := strings.TrimRight(s.cfg.BaseURL, "/")
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                base,
		"authorization_endpoint":                base + "/oauth/authorize",
		"token_endpoint":                        base + "/oauth/token",
		"registration_endpoint":                 base + "/oauth/register",
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":      []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"none"},
		"scopes_supported":                      []string{"read", "write"},
	})
}

// HandleRegister implements RFC 7591 Dynamic Client Registration for public PKCE clients.
func (s *Server) HandleRegister(w http.ResponseWriter, r *http.Request) {
	s.setCORS(w)
	var body struct {
		ClientName              string   `json:"client_name"`
		RedirectURIs            []string `json:"redirect_uris"`
		GrantTypes              []string `json:"grant_types"`
		ResponseTypes           []string `json:"response_types"`
		TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
		writeOAuthError(w, http.StatusBadRequest, "invalid_client_metadata", "Invalid JSON payload")
		return
	}
	if len(body.RedirectURIs) == 0 {
		writeOAuthError(w, http.StatusBadRequest, "invalid_redirect_uri", "redirect_uris is required")
		return
	}
	for _, rawURI := range body.RedirectURIs {
		if !isAllowedRedirectURI(rawURI) {
			writeOAuthError(w, http.StatusBadRequest, "invalid_redirect_uri", "Redirect URI must use https:// or http://localhost / http://127.0.0.1")
			return
		}
	}

	client, err := s.store.CreateOAuthClient(r.Context(), body.ClientName, body.RedirectURIs, body.GrantTypes)
	if err != nil {
		writeOAuthError(w, http.StatusBadRequest, "invalid_client_metadata", err.Error())
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"client_id":                  client.ClientID,
		"client_name":                client.ClientName,
		"redirect_uris":              client.RedirectURIs,
		"grant_types":                client.GrantTypes,
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
		"client_id_issued_at":        time.Now().UTC().Unix(),
	})
}

func isAllowedRedirectURI(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Scheme, "https") {
		return true
	}
	if strings.EqualFold(u.Scheme, "http") {
		h := strings.ToLower(u.Hostname())
		return h == "localhost" || h == "127.0.0.1"
	}
	return false
}

var consentTemplate = template.Must(template.New("consent").Parse(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>Authorize {{.ClientName}} — DermLog</title>
  <link rel="stylesheet" href="/css/app.css" />
</head>
<body>
  <div class="login-page">
    <div class="login-card">
      <img src="/icons/icon.svg" alt="DermLog logo" class="login-logo" />
      <h1 style="margin:0 0 6px;font-size:22px;letter-spacing:-0.02em;">Connect {{.ClientName}}</h1>
      <p class="card-muted" style="margin:0 0 16px;">
        Signed in as <strong>{{.UserEmail}}</strong>. This external AI agent is requesting access to your private DermLog account:
      </p>
      <div class="alert alert-info" style="margin-bottom:16px;">
        <ul style="margin:0;padding-left:18px;font-size:13.5px;line-height:1.55;">
          <li>Read your journal entries, custom switches, and skin insights</li>
          <li>Create and update eczema log entries (tagged <strong>Agent Filled</strong>)</li>
          <li>Create custom switches on your behalf</li>
        </ul>
      </div>
      <p class="card-muted" style="font-size:12.5px;margin:0 0 18px;">
        You can revoke this connection anytime in <strong>Settings &rarr; Connected Agents</strong>.
      </p>
      <form method="POST" action="/oauth/authorize" class="stack">
        <input type="hidden" name="csrf" value="{{.CSRF}}" />
        <input type="hidden" name="client_id" value="{{.ClientID}}" />
        <input type="hidden" name="redirect_uri" value="{{.RedirectURI}}" />
        <input type="hidden" name="state" value="{{.State}}" />
        <input type="hidden" name="scope" value="{{.Scope}}" />
        <input type="hidden" name="code_challenge" value="{{.CodeChallenge}}" />
        <input type="hidden" name="code_challenge_method" value="{{.CodeChallengeMethod}}" />
        <input type="hidden" name="resource" value="{{.Resource}}" />
        <div class="row" style="gap:10px;">
          <button type="submit" name="decision" value="deny" class="btn" style="flex:1;">Deny</button>
          <button type="submit" name="decision" value="allow" class="btn btn-primary" style="flex:1;">Allow Access</button>
        </div>
      </form>
    </div>
  </div>
</body>
</html>`))

// HandleAuthorizeGet validates the OAuth 2.1 authorization request, ensures the user
// is signed into DermLog, and displays the consent screen.
func (s *Server) HandleAuthorizeGet(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	clientID := strings.TrimSpace(q.Get("client_id"))
	redirectURI := strings.TrimSpace(q.Get("redirect_uri"))
	responseType := strings.TrimSpace(q.Get("response_type"))
	codeChallenge := strings.TrimSpace(q.Get("code_challenge"))
	codeMethod := strings.TrimSpace(q.Get("code_challenge_method"))
	state := q.Get("state")
	scope := strings.TrimSpace(q.Get("scope"))
	resource := strings.TrimSpace(q.Get("resource"))

	if responseType != "code" {
		writeOAuthError(w, http.StatusBadRequest, "unsupported_response_type", "response_type must be code")
		return
	}
	client, err := s.store.GetOAuthClient(r.Context(), clientID)
	if err != nil {
		writeOAuthError(w, http.StatusBadRequest, "invalid_client", "Unknown OAuth client_id")
		return
	}
	if !slices.Contains(client.RedirectURIs, redirectURI) {
		writeOAuthError(w, http.StatusBadRequest, "invalid_redirect_uri", "redirect_uri does not match registered client")
		return
	}
	if codeChallenge == "" || codeMethod != "S256" {
		redirectOAuthErr(w, r, redirectURI, state, "invalid_request", "PKCE S256 code_challenge is required")
		return
	}
	if scope == "" {
		scope = "read write"
	}

	// Ensure user is logged into DermLog; if not, remember this exact URL and bounce to login.
	sessTok := auth.ReadSessionToken(r)
	user, err := s.store.GetUserBySessionToken(r.Context(), sessTok)
	if err != nil {
		returnPath := r.URL.Path
		if r.URL.RawQuery != "" {
			returnPath += "?" + r.URL.RawQuery
		}
		auth.SetReturnToCookie(w, s.cfg.SessionSecret, returnPath, s.cfg.CookieSecure)
		http.Redirect(w, r, "/#login", http.StatusFound)
		return
	}

	csrfBytes := make([]byte, 18)
	_, _ = rand.Read(csrfBytes)
	csrf := base64.RawURLEncoding.EncodeToString(csrfBytes)
	http.SetCookie(w, &http.Cookie{
		Name:     consentCSRFCookie,
		Value:    csrf,
		Path:     "/oauth/authorize",
		HttpOnly: true,
		Secure:   s.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   600,
	})

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = consentTemplate.Execute(w, map[string]string{
		"ClientName":          client.ClientName,
		"UserEmail":           user.Email,
		"CSRF":                csrf,
		"ClientID":            client.ClientID,
		"RedirectURI":         redirectURI,
		"State":               state,
		"Scope":               scope,
		"CodeChallenge":       codeChallenge,
		"CodeChallengeMethod": codeMethod,
		"Resource":            resource,
	})
}

// HandleAuthorizePost processes the user's Allow/Deny decision on the consent form.
func (s *Server) HandleAuthorizePost(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "Invalid form payload")
		return
	}

	csrfCookie, err := r.Cookie(consentCSRFCookie)
	formCSRF := r.FormValue("csrf")
	// Clear one-shot CSRF cookie.
	http.SetCookie(w, &http.Cookie{
		Name:     consentCSRFCookie,
		Value:    "",
		Path:     "/oauth/authorize",
		HttpOnly: true,
		Secure:   s.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
	if err != nil || formCSRF == "" || subtle.ConstantTimeCompare([]byte(csrfCookie.Value), []byte(formCSRF)) != 1 {
		writeOAuthError(w, http.StatusForbidden, "access_denied", "Consent form expired or invalid")
		return
	}

	sessTok := auth.ReadSessionToken(r)
	user, err := s.store.GetUserBySessionToken(r.Context(), sessTok)
	if err != nil {
		writeOAuthError(w, http.StatusUnauthorized, "access_denied", "Please sign in first")
		return
	}

	clientID := strings.TrimSpace(r.FormValue("client_id"))
	redirectURI := strings.TrimSpace(r.FormValue("redirect_uri"))
	state := r.FormValue("state")
	scope := strings.TrimSpace(r.FormValue("scope"))
	codeChallenge := strings.TrimSpace(r.FormValue("code_challenge"))
	codeMethod := strings.TrimSpace(r.FormValue("code_challenge_method"))
	resource := strings.TrimSpace(r.FormValue("resource"))
	decision := strings.TrimSpace(r.FormValue("decision"))

	client, err := s.store.GetOAuthClient(r.Context(), clientID)
	if err != nil || !slices.Contains(client.RedirectURIs, redirectURI) {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "Invalid client or redirect URI")
		return
	}
	if decision != "allow" {
		redirectOAuthErr(w, r, redirectURI, state, "access_denied", "User denied access")
		return
	}
	if codeChallenge == "" || codeMethod != "S256" {
		redirectOAuthErr(w, r, redirectURI, state, "invalid_request", "PKCE S256 required")
		return
	}

	code, err := s.store.CreateOAuthCode(r.Context(), store.OAuthCode{
		ClientID:            client.ClientID,
		UserID:              user.ID,
		RedirectURI:         redirectURI,
		Scope:               scope,
		CodeChallenge:       codeChallenge,
		CodeChallengeMethod: codeMethod,
		Resource:            resource,
	})
	if err != nil {
		redirectOAuthErr(w, r, redirectURI, state, "server_error", "Could not issue authorization code")
		return
	}

	u, _ := url.Parse(redirectURI)
	q := u.Query()
	q.Set("code", code)
	if state != "" {
		q.Set("state", state)
	}
	u.RawQuery = q.Encode()
	http.Redirect(w, r, u.String(), http.StatusFound)
}

// HandleToken exchanges authorization codes (with strict PKCE S256 check) or rotates refresh tokens.
func (s *Server) HandleToken(w http.ResponseWriter, r *http.Request) {
	s.setCORS(w)
	var grantType, code, redirectURI, clientID, codeVerifier, refreshToken string

	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.Contains(ct, "application/json") {
		var body struct {
			GrantType    string `json:"grant_type"`
			Code         string `json:"code"`
			RedirectURI  string `json:"redirect_uri"`
			ClientID     string `json:"client_id"`
			CodeVerifier string `json:"code_verifier"`
			RefreshToken string `json:"refresh_token"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
			writeOAuthError(w, http.StatusBadRequest, "invalid_request", "Invalid JSON body")
			return
		}
		grantType, code, redirectURI, clientID, codeVerifier, refreshToken =
			body.GrantType, body.Code, body.RedirectURI, body.ClientID, body.CodeVerifier, body.RefreshToken
	} else {
		if err := r.ParseForm(); err != nil {
			writeOAuthError(w, http.StatusBadRequest, "invalid_request", "Invalid form body")
			return
		}
		grantType = r.FormValue("grant_type")
		code = r.FormValue("code")
		redirectURI = r.FormValue("redirect_uri")
		clientID = r.FormValue("client_id")
		codeVerifier = r.FormValue("code_verifier")
		refreshToken = r.FormValue("refresh_token")
	}

	switch strings.TrimSpace(grantType) {
	case "authorization_code":
		authCode, err := s.store.ConsumeOAuthCode(r.Context(), code, strings.TrimSpace(clientID), strings.TrimSpace(redirectURI))
		if err != nil {
			writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "Authorization code is invalid, expired, or already used")
			return
		}
		if !verifyPKCES256(codeVerifier, authCode.CodeChallenge) {
			writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "PKCE code_verifier verification failed")
			return
		}
		clientName := "Connected AI Agent"
		if c, err := s.store.GetOAuthClient(r.Context(), authCode.ClientID); err == nil {
			clientName = c.ClientName
		}
		tok, accessTok, refreshTok, err := s.store.CreateOAuthTokenPair(
			r.Context(), authCode.UserID, authCode.ClientID, clientName, authCode.Scope, oauthAccessTTL,
		)
		if err != nil {
			writeOAuthError(w, http.StatusInternalServerError, "server_error", "Failed to issue tokens")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"access_token":  accessTok,
			"token_type":    "Bearer",
			"expires_in":    int(oauthAccessTTL.Seconds()),
			"refresh_token": refreshTok,
			"scope":         tok.Scope,
		})

	case "refresh_token":
		tok, newAccess, newRefresh, err := s.store.RefreshOAuthToken(
			r.Context(), strings.TrimSpace(clientID), refreshToken, oauthAccessTTL,
		)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrInvalidInput) {
				writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "Refresh token is invalid or revoked")
				return
			}
			writeOAuthError(w, http.StatusInternalServerError, "server_error", "Failed to refresh token")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"access_token":  newAccess,
			"token_type":    "Bearer",
			"expires_in":    int(oauthAccessTTL.Seconds()),
			"refresh_token": newRefresh,
			"scope":         tok.Scope,
		})

	default:
		writeOAuthError(w, http.StatusBadRequest, "unsupported_grant_type", "Supported grant types: authorization_code, refresh_token")
	}
}

func verifyPKCES256(verifier, expectedChallenge string) bool {
	if verifier == "" || expectedChallenge == "" {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	computed := base64.RawURLEncoding.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(computed), []byte(expectedChallenge)) == 1
}

func redirectOAuthErr(w http.ResponseWriter, r *http.Request, redirectURI, state, errCode, desc string) {
	u, err := url.Parse(redirectURI)
	if err != nil {
		writeOAuthError(w, http.StatusBadRequest, errCode, desc)
		return
	}
	q := u.Query()
	q.Set("error", errCode)
	q.Set("error_description", desc)
	if state != "" {
		q.Set("state", state)
	}
	u.RawQuery = q.Encode()
	http.Redirect(w, r, u.String(), http.StatusFound)
}

func writeOAuthError(w http.ResponseWriter, status int, code, desc string) {
	writeJSON(w, status, map[string]string{
		"error":             code,
		"error_description": desc,
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
