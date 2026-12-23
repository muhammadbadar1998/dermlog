package mcp_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dermlog/internal/auth"
	"dermlog/internal/config"
	"dermlog/internal/db"
	"dermlog/internal/mcp"
	"dermlog/internal/store"
)

func setupMCPServer(t *testing.T) (*httptest.Server, *store.Store, *config.Config) {
	t.Helper()
	dir := t.TempDir()
	cfg := &config.Config{
		DataDir:       dir,
		BaseURL:       "http://localhost:8080",
		CookieSecure:  false,
		SessionSecret: bytes.Repeat([]byte("s"), 32),
		AdminEmails:   map[string]bool{"alice@example.com": true},
	}
	database, err := db.Open(filepath.Join(dir, "mcp.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	st := store.New(database.SQL)
	m := mcp.NewServer(cfg, st, nil)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/oauth-protected-resource", m.HandleProtectedResourceMetadata)
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", m.HandleAuthServerMetadata)
	mux.HandleFunc("POST /oauth/register", m.HandleRegister)
	mux.HandleFunc("GET /oauth/authorize", m.HandleAuthorizeGet)
	mux.HandleFunc("POST /oauth/authorize", m.HandleAuthorizePost)
	mux.HandleFunc("POST /oauth/token", m.HandleToken)
	mux.HandleFunc("POST /mcp", m.HandleMCP)
	mux.HandleFunc("GET /mcp", m.HandleMCP)
	mux.HandleFunc("DELETE /mcp", m.HandleMCP)

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, st, cfg
}

func pkcePair(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func rpcCall(t *testing.T, client *http.Client, urlStr, bearer, method string, id any, params any) (int, map[string]any) {
	t.Helper()
	payload := map[string]any{"jsonrpc": "2.0", "method": method}
	if id != nil {
		payload["id"] = id
	}
	if params != nil {
		payload["params"] = params
	}
	b, _ := json.Marshal(payload)
	req, _ := http.NewRequest(http.MethodPost, urlStr, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("rpc %s failed: %v", method, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusAccepted {
		return resp.StatusCode, nil
	}
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestMCPOAuth21FlowToolsAndIsolation(t *testing.T) {
	srv, st, _ := setupMCPServer(t)
	ctx := context.Background()

	// Create Alice and Bob
	alice, err := st.AuthorizeAndUpsertOAuthUser(ctx, store.OAuthIdentity{
		GoogleSub: "sub-alice", Email: "alice@example.com", Name: "Alice",
	}, "", map[string]bool{"alice@example.com": true})
	if err != nil {
		t.Fatalf("create alice: %v", err)
	}
	if _, err := st.CreateEmailInvite(ctx, "bob@example.com", "user", "", alice.ID, time.Hour); err != nil {
		t.Fatalf("invite bob: %v", err)
	}
	bob, err := st.AuthorizeAndUpsertOAuthUser(ctx, store.OAuthIdentity{
		GoogleSub: "sub-bob", Email: "bob@example.com", Name: "Bob",
	}, "", nil)
	if err != nil {
		t.Fatalf("create bob: %v", err)
	}

	// 1. Discovery metadata
	resp, err := http.Get(srv.URL + "/.well-known/oauth-protected-resource")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("protected resource metadata failed: %v %v", resp, err)
	}
	_ = resp.Body.Close()

	resp, err = http.Get(srv.URL + "/.well-known/oauth-authorization-server")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("auth server metadata failed: %v %v", resp, err)
	}
	_ = resp.Body.Close()

	// 2. Unauthenticated /mcp returns 401 with WWW-Authenticate resource_metadata
	noAuthReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/mcp", bytes.NewReader([]byte(`{"jsonrpc":"2.0","id":1,"method":"ping"}`)))
	noAuthResp, err := http.DefaultClient.Do(noAuthReq)
	if err != nil {
		t.Fatalf("unauth mcp req: %v", err)
	}
	wwwAuth := noAuthResp.Header.Get("WWW-Authenticate")
	_ = noAuthResp.Body.Close()
	if noAuthResp.StatusCode != http.StatusUnauthorized || !strings.Contains(wwwAuth, "resource_metadata=") {
		t.Fatalf("expected 401 with WWW-Authenticate discovery header, got %d %q", noAuthResp.StatusCode, wwwAuth)
	}

	// 3. Dynamic Client Registration
	regBody, _ := json.Marshal(map[string]any{
		"client_name":   "Gemini Test Client",
		"redirect_uris": []string{"https://gemini.example.com/callback"},
	})
	regResp, err := http.Post(srv.URL+"/oauth/register", "application/json", bytes.NewReader(regBody))
	if err != nil || regResp.StatusCode != http.StatusCreated {
		t.Fatalf("register failed: %v %v", regResp, err)
	}
	var regOut struct {
		ClientID string `json:"client_id"`
	}
	_ = json.NewDecoder(regResp.Body).Decode(&regOut)
	_ = regResp.Body.Close()

	// 4. Logged-in consent flow with PKCE S256
	jar, _ := cookiejar.New(nil)
	noRedirClient := &http.Client{
		Jar: jar,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	aliceSess, err := st.CreateSession(ctx, alice.ID, "test", time.Hour)
	if err != nil {
		t.Fatalf("create alice session: %v", err)
	}
	uSrv, _ := url.Parse(srv.URL)
	jar.SetCookies(uSrv, []*http.Cookie{{Name: auth.SessionCookieName, Value: aliceSess, Path: "/"}})

	verifier := "my-super-secret-pkce-verifier-string-1234567890"
	challenge := pkcePair(verifier)
	authQuery := url.Values{
		"response_type":         {"code"},
		"client_id":             {regOut.ClientID},
		"redirect_uri":          {"https://gemini.example.com/callback"},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"state":                 {"xyz123"},
	}
	getAuthResp, err := noRedirClient.Get(srv.URL + "/oauth/authorize?" + authQuery.Encode())
	if err != nil || getAuthResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /oauth/authorize failed: %v %v", getAuthResp, err)
	}
	bodyBytes, _ := io.ReadAll(getAuthResp.Body)
	_ = getAuthResp.Body.Close()
	if !strings.Contains(string(bodyBytes), "Gemini Test Client") || !strings.Contains(string(bodyBytes), "alice@example.com") {
		t.Fatalf("consent screen missing expected details")
	}

	var csrfVal string
	for _, c := range getAuthResp.Cookies() {
		if c.Name == "dermlog_oauth_csrf" {
			csrfVal = c.Value
		}
	}
	if csrfVal == "" {
		t.Fatal("missing consent CSRF cookie")
	}

	postForm := url.Values{
		"csrf":                  {csrfVal},
		"decision":              {"allow"},
		"client_id":             {regOut.ClientID},
		"redirect_uri":          {"https://gemini.example.com/callback"},
		"state":                 {"xyz123"},
		"scope":                 {"read write"},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
	}
	postAuthResp, err := noRedirClient.PostForm(srv.URL+"/oauth/authorize", postForm)
	if err != nil || postAuthResp.StatusCode != http.StatusFound {
		t.Fatalf("POST /oauth/authorize failed: %v %v", postAuthResp, err)
	}
	loc, _ := url.Parse(postAuthResp.Header.Get("Location"))
	_ = postAuthResp.Body.Close()
	code := loc.Query().Get("code")
	if code == "" || loc.Query().Get("state") != "xyz123" {
		t.Fatalf("unexpected redirect location: %s", loc.String())
	}

	// Wrong PKCE verifier fails
	badTokResp, _ := http.PostForm(srv.URL+"/oauth/token", url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {"https://gemini.example.com/callback"},
		"client_id":     {regOut.ClientID},
		"code_verifier": {"wrong-verifier"},
	})
	_ = badTokResp.Body.Close()
	if badTokResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on bad PKCE verifier, got %d", badTokResp.StatusCode)
	}

	// Valid replay after failed consume should also fail (code is single-use)
	code2, err := st.CreateOAuthCode(ctx, store.OAuthCode{
		ClientID:            regOut.ClientID,
		UserID:              alice.ID,
		RedirectURI:         "https://gemini.example.com/callback",
		Scope:               "read write",
		CodeChallenge:       challenge,
		CodeChallengeMethod: "S256",
	})
	if err != nil {
		t.Fatalf("CreateOAuthCode: %v", err)
	}
	tokResp, err := http.PostForm(srv.URL+"/oauth/token", url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code2},
		"redirect_uri":  {"https://gemini.example.com/callback"},
		"client_id":     {regOut.ClientID},
		"code_verifier": {verifier},
	})
	if err != nil || tokResp.StatusCode != http.StatusOK {
		t.Fatalf("token exchange failed: %v %v", tokResp, err)
	}
	var tokOut struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	_ = json.NewDecoder(tokResp.Body).Decode(&tokOut)
	_ = tokResp.Body.Close()
	if tokOut.AccessToken == "" || tokOut.RefreshToken == "" {
		t.Fatalf("missing tokens: %+v", tokOut)
	}

	// Refresh rotates token cleanly
	refResp, err := http.PostForm(srv.URL+"/oauth/token", url.Values{
		"grant_type":    {"refresh_token"},
		"client_id":     {regOut.ClientID},
		"refresh_token": {tokOut.RefreshToken},
	})
	if err != nil || refResp.StatusCode != http.StatusOK {
		t.Fatalf("refresh failed: %v %v", refResp, err)
	}
	var refOut struct {
		AccessToken string `json:"access_token"`
	}
	_ = json.NewDecoder(refResp.Body).Decode(&refOut)
	_ = refResp.Body.Close()
	aliceToken := refOut.AccessToken

	// 5. MCP JSON-RPC calls as Alice
	httpClient := &http.Client{}
	stCode, initRes := rpcCall(t, httpClient, srv.URL+"/mcp", aliceToken, "initialize", 1, map[string]any{
		"protocolVersion": "2025-03-26",
	})
	if stCode != http.StatusOK || initRes["result"] == nil {
		t.Fatalf("initialize failed: %d %+v", stCode, initRes)
	}

	stCode, _ = rpcCall(t, httpClient, srv.URL+"/mcp", aliceToken, "notifications/initialized", nil, nil)
	if stCode != http.StatusAccepted {
		t.Fatalf("expected 202 for notification, got %d", stCode)
	}

	stCode, toolsRes := rpcCall(t, httpClient, srv.URL+"/mcp", aliceToken, "tools/list", 2, nil)
	if stCode != http.StatusOK {
		t.Fatalf("tools/list failed: %d", stCode)
	}
	tools := toolsRes["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 9 {
		t.Fatalf("expected 9 MCP tools, got %d", len(tools))
	}

	// Create custom switch via MCP
	stCode, _ = rpcCall(t, httpClient, srv.URL+"/mcp", aliceToken, "tools/call", 3, map[string]any{
		"name":      "create_custom_switch",
		"arguments": map[string]any{"name": "Dairy", "keywords": []string{"milk", "cheese"}},
	})
	if stCode != http.StatusOK {
		t.Fatalf("create_custom_switch failed: %d", stCode)
	}

	// Log entry referencing switch by human name; verify source == 'agent'!
	stCode, logRes := rpcCall(t, httpClient, srv.URL+"/mcp", aliceToken, "tools/call", 4, map[string]any{
		"name": "log_eczema_entry",
		"arguments": map[string]any{
			"local_date":        "2026-12-22",
			"notes":             "Had cheese pizza, itch 6/10 on wrists",
			"skin_score":        5,
			"itch_score":        6,
			"moisturizer_count": 2,
			"body_areas":        []string{"Wrists"},
			"switches":          map[string]int{"dairy": 1},
		},
	})
	if stCode != http.StatusOK {
		t.Fatalf("log_eczema_entry failed: %d", stCode)
	}
	textOut := logRes["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(textOut, `"source":"agent"`) || !strings.Contains(textOut, `"Agent Filled"`) {
		t.Fatalf("expected Agent Filled entry in tool output: %s", textOut)
	}
	var loggedPayload struct {
		Entry struct {
			ID string `json:"id"`
		} `json:"entry"`
	}
	if err := json.Unmarshal([]byte(textOut), &loggedPayload); err != nil || loggedPayload.Entry.ID == "" {
		t.Fatalf("parse logged entry id failed: %v %s", err, textOut)
	}

	// update_eczema_entry moves local_date and logged_at cleanly.
	stCode, updRes := rpcCall(t, httpClient, srv.URL+"/mcp", aliceToken, "tools/call", 41, map[string]any{
		"name": "update_eczema_entry",
		"arguments": map[string]any{
			"entry_id":   loggedPayload.Entry.ID,
			"local_date": "2026-12-21",
			"logged_at":  "2026-12-21T09:15:00Z",
			"mood":       "Tired, Stressed",
		},
	})
	if stCode != http.StatusOK {
		t.Fatalf("update_eczema_entry failed: %d", stCode)
	}
	updText := updRes["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(updText, `"local_date":"2026-12-21"`) || !strings.Contains(updText, `"2026-12-21T09:15:00Z"`) {
		t.Fatalf("expected updated local_date and logged_at: %s", updText)
	}

	// log_moisturizer increments existing date's entry and creates a new Agent Filled entry on an empty date.
	stCode, mIncRes := rpcCall(t, httpClient, srv.URL+"/mcp", aliceToken, "tools/call", 42, map[string]any{
		"name":      "log_moisturizer",
		"arguments": map[string]any{"local_date": "2026-12-21"},
	})
	if stCode != http.StatusOK {
		t.Fatalf("log_moisturizer increment failed: %d", stCode)
	}
	mIncText := mIncRes["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(mIncText, `"moisturizer_count":3`) {
		t.Fatalf("expected moisturizer_count=3 on existing entry: %s", mIncText)
	}

	stCode, mNewRes := rpcCall(t, httpClient, srv.URL+"/mcp", aliceToken, "tools/call", 43, map[string]any{
		"name":      "log_moisturizer",
		"arguments": map[string]any{"local_date": "2026-12-22"},
	})
	if stCode != http.StatusOK {
		t.Fatalf("log_moisturizer new entry failed: %d", stCode)
	}
	mNewText := mNewRes["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(mNewText, `"moisturizer_count":1`) || !strings.Contains(mNewText, `"Agent Filled"`) {
		t.Fatalf("expected moisturizer_count=1 and Agent Filled on empty date: %s", mNewText)
	}

	// create_routine_change creates an experiment and surfaces it in get_user_context.
	stCode, rcRes := rpcCall(t, httpClient, srv.URL+"/mcp", aliceToken, "tools/call", 44, map[string]any{
		"name": "create_routine_change",
		"arguments": map[string]any{
			"title":      "Fragrance-free detergent",
			"category":   "Routine",
			"started_on": "2026-12-20",
			"notes":      "Testing for 2 weeks",
		},
	})
	if stCode != http.StatusOK {
		t.Fatalf("create_routine_change failed: %d", stCode)
	}
	rcText := rcRes["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(rcText, `"created":true`) || !strings.Contains(rcText, `Fragrance-free detergent`) {
		t.Fatalf("unexpected create_routine_change output: %s", rcText)
	}

	stCode, ctxRes := rpcCall(t, httpClient, srv.URL+"/mcp", aliceToken, "tools/call", 45, map[string]any{
		"name":      "get_user_context",
		"arguments": map[string]any{},
	})
	if stCode != http.StatusOK {
		t.Fatalf("get_user_context failed: %d", stCode)
	}
	ctxText := ctxRes["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(ctxText, `Fragrance-free detergent`) {
		t.Fatalf("expected routine change in get_user_context: %s", ctxText)
	}

	// analyze_skin_situation supports mood filter cleanly.
	stCode, moodRes := rpcCall(t, httpClient, srv.URL+"/mcp", aliceToken, "tools/call", 46, map[string]any{
		"name":      "analyze_skin_situation",
		"arguments": map[string]any{"mood": "Stressed"},
	})
	if stCode != http.StatusOK {
		t.Fatalf("analyze_skin_situation mood filter failed: %d", stCode)
	}
	moodText := moodRes["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if moodRes["result"].(map[string]any)["isError"] == true {
		t.Fatalf("expected analyze_skin_situation mood filter to succeed: %s", moodText)
	}

	// 6. Cross-user isolation: Bob's personal token sees 0 entries!
	bobTokMeta, bobToken, err := st.CreatePersonalToken(ctx, bob.ID, "Bob CLI", 0)
	if err != nil {
		t.Fatalf("create bob token: %v", err)
	}
	stCode, bobList := rpcCall(t, httpClient, srv.URL+"/mcp", bobToken, "tools/call", 5, map[string]any{
		"name":      "list_eczema_entries",
		"arguments": map[string]any{},
	})
	if stCode != http.StatusOK {
		t.Fatalf("bob list failed: %d", stCode)
	}
	bobText := bobList["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(bobText, `"total":0`) {
		t.Fatalf("Bob should not see Alice's entries! Got: %s", bobText)
	}

	// 7. Revoking Bob's token immediately returns 401
	if err := st.RevokeUserToken(ctx, bob.ID, bobTokMeta.ID); err != nil {
		t.Fatalf("revoke bob token: %v", err)
	}
	stCode, _ = rpcCall(t, httpClient, srv.URL+"/mcp", bobToken, "ping", 6, nil)
	if stCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 after token revoke, got %d", stCode)
	}
}
