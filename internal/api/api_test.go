package api_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"dermlog/internal/api"
	"dermlog/internal/auth"
	"dermlog/internal/config"
	"dermlog/internal/db"
	"dermlog/internal/photos"
	"dermlog/internal/store"
	"dermlog/internal/web"
)

func newTestServer(t *testing.T) (*httptest.Server, *http.Client) {
	t.Helper()
	dir := t.TempDir()
	cfg := &config.Config{
		Port:           0,
		DataDir:        dir,
		UploadsDir:     filepath.Join(dir, "uploads"),
		DBPath:         filepath.Join(dir, "api.db"),
		BaseURL:        "http://localhost:8080",
		CookieSecure:   false,
		SessionSecret:      bytes.Repeat([]byte("a"), 32),
		PhotoEncryptionKey: bytes.Repeat([]byte("k"), 32),
		AdminEmails:        map[string]bool{"admin@localhost.test": true},
		FirstAdminEmail:    "admin@localhost.test",
		DevAuthEnabled:     true,
	}

	database, err := db.Open(cfg.DBPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	st := store.New(database.SQL)
	ps, err := photos.NewStorage(cfg.UploadsDir, cfg.PhotoEncryptionKey)
	if err != nil {
		t.Fatalf("photo storage: %v", err)
	}
	webFS, err := web.Assets("")
	if err != nil {
		t.Fatalf("web assets: %v", err)
	}

	handler := api.NewServer(cfg, database, st, ps, auth.NewOAuthService(cfg), nil, nil, webFS)
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	return srv, client
}

func doJSON(t *testing.T, client *http.Client, method, url string, body any, csrf bool) *http.Response {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, r)
	if err != nil {
		t.Fatalf("new req: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if csrf {
		req.Header.Set("X-Requested-With", "fetch")
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s failed: %v", method, url, err)
	}
	return resp
}

func TestAPIEndToEnd(t *testing.T) {
	srv, client := newTestServer(t)

	// Health check + Permissions-Policy header allows geolocation=(self)
	resp, err := client.Get(srv.URL + "/healthz")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("healthz failed: resp=%v err=%v", resp, err)
	}
	if pp := resp.Header.Get("Permissions-Policy"); !strings.Contains(pp, "geolocation=(self)") {
		t.Fatalf("expected Permissions-Policy to allow geolocation=(self), got %q", pp)
	}
	_ = resp.Body.Close()

	// Unauthenticated /api/me -> 401
	resp, err = client.Get(srv.URL + "/api/me")
	if err != nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on /api/me, got %v err=%v", resp, err)
	}
	_ = resp.Body.Close()

	// Mutating request without CSRF header -> 403
	resp = doJSON(t, client, http.MethodPost, srv.URL+"/auth/dev/login", map[string]string{
		"email": "admin@localhost.test",
	}, false)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 without CSRF header, got %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	// Uninvited user rejected by dev login
	resp = doJSON(t, client, http.MethodPost, srv.URL+"/auth/dev/login", map[string]string{
		"email": "nope@example.com",
	}, true)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for uninvited email, got %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	// Admin login succeeds
	resp = doJSON(t, client, http.MethodPost, srv.URL+"/auth/dev/login", map[string]string{
		"email": "admin@localhost.test",
		"name":  "Admin",
	}, true)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on admin dev login, got %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	// Create switch
	resp = doJSON(t, client, http.MethodPost, srv.URL+"/api/switches", map[string]any{
		"name":     "Humidifier",
		"category": "Environment",
		"keywords": []string{"humidifier"},
	}, true)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 create switch, got %d", resp.StatusCode)
	}
	var swOut struct {
		Switch store.Switch `json:"switch"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&swOut)
	_ = resp.Body.Close()

	// Create entry (reversed scale: 2=clear/great)
	skin := 2
	itch := 2
	resp = doJSON(t, client, http.MethodPost, srv.URL+"/api/entries", map[string]any{
		"local_date":        "2026-12-20",
		"logged_at":         "2026-12-20T20:00:00Z",
		"notes":             "Ran humidifier overnight, hands felt great!",
		"skin_score":        skin,
		"itch_score":        itch,
		"moisturizer_count": 3,
		"body_areas":        []string{"Hands"},
		"switches":          map[string]int{swOut.Switch.ID: 1},
	}, true)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 create entry, got %d", resp.StatusCode)
	}
	var entOut struct {
		Entry store.Entry `json:"entry"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&entOut)
	_ = resp.Body.Close()

	// Upload PNG photo
	tinyPNG, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	fw, err := mw.CreateFormFile("photo", "check.png")
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	_, _ = fw.Write(tinyPNG)
	_ = mw.Close()

	upReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/entries/"+entOut.Entry.ID+"/photos", &mpBuf)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upReq.Header.Set("X-Requested-With", "fetch")
	upResp, err := client.Do(upReq)
	if err != nil || upResp.StatusCode != http.StatusCreated {
		t.Fatalf("photo upload failed: resp=%v err=%v", upResp, err)
	}
	var phOut struct {
		Photo store.Photo `json:"photo"`
	}
	_ = json.NewDecoder(upResp.Body).Decode(&phOut)
	_ = upResp.Body.Close()

	// Fetch photo back and verify it decrypts to a valid PNG
	phResp, err := client.Get(srv.URL + phOut.Photo.URL)
	if err != nil || phResp.StatusCode != http.StatusOK {
		t.Fatalf("get photo failed: %v %v", phResp, err)
	}
	phBytes, _ := io.ReadAll(phResp.Body)
	_ = phResp.Body.Close()
	if !bytes.HasPrefix(phBytes, []byte("\x89PNG")) {
		t.Fatalf("expected valid decrypted PNG bytes")
	}

	// List photos & update body area tag
	resp, err = client.Get(srv.URL + "/api/photos")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("list photos failed: %v %v", resp, err)
	}
	_ = resp.Body.Close()

	resp = doJSON(t, client, http.MethodPatch, srv.URL+"/api/photos/"+phOut.Photo.ID, map[string]string{
		"body_area": "Hands",
		"caption":   "Day 1 baseline",
	}, true)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch photo failed: %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	// Save weather location preference, then update theme independently without clearing city
	lat, lon := 43.7, -79.42
	resp = doJSON(t, client, http.MethodPut, srv.URL+"/api/me/preferences", map[string]any{
		"weather_city": "Toronto, Ontario, Canada",
		"weather_lat":  lat,
		"weather_lon":  lon,
	}, true)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update preferences failed: %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	resp = doJSON(t, client, http.MethodPut, srv.URL+"/api/me/preferences", map[string]any{
		"theme": "dark",
	}, true)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update theme failed: %d", resp.StatusCode)
	}
	var prefOut struct {
		User store.User `json:"user"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&prefOut)
	_ = resp.Body.Close()
	if prefOut.User.Theme != "dark" || prefOut.User.WeatherCity != "Toronto, Ontario, Canada" {
		t.Fatalf("expected theme=dark and preserved weather_city, got %+v", prefOut.User)
	}

	// Period summary endpoint
	resp, err = client.Get(srv.URL + "/api/entries/summary?days=14")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("get summary failed: %v %v", resp, err)
	}
	_ = resp.Body.Close()

	// Increment moisturizer endpoint (+1 and -1)
	resp = doJSON(t, client, http.MethodPost, srv.URL+"/api/entries/"+entOut.Entry.ID+"/moisturize", map[string]any{"delta": 1}, true)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("increment moisturizer failed: %d", resp.StatusCode)
	}
	var moistOut struct {
		Entry store.Entry `json:"entry"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&moistOut)
	_ = resp.Body.Close()
	if moistOut.Entry.MoisturizerCount != 4 {
		t.Fatalf("expected moisturizer_count=4 after +1, got %d", moistOut.Entry.MoisturizerCount)
	}
	resp = doJSON(t, client, http.MethodPost, srv.URL+"/api/entries/"+entOut.Entry.ID+"/moisturize", map[string]any{"delta": -1}, true)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("decrement moisturizer failed: %d", resp.StatusCode)
	}
	_ = json.NewDecoder(resp.Body).Decode(&moistOut)
	_ = resp.Body.Close()
	if moistOut.Entry.MoisturizerCount != 3 {
		t.Fatalf("expected moisturizer_count=3 after -1, got %d", moistOut.Entry.MoisturizerCount)
	}

	// Analyze situation
	resp = doJSON(t, client, http.MethodPost, srv.URL+"/api/insights/analyze", map[string]any{
		"switch_filters": map[string]string{swOut.Switch.ID: "on"},
		"lag_days":       0,
	}, true)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("analyze failed: %d", resp.StatusCode)
	}
	var anOut store.AnalyzeResult
	_ = json.NewDecoder(resp.Body).Decode(&anOut)
	_ = resp.Body.Close()
	if anOut.Matched.Days != 1 || anOut.Matched.AvgSkinScore == nil || *anOut.Matched.AvgSkinScore != 2 {
		t.Fatalf("unexpected analyze result: %+v", anOut)
	}

	// Export CSV
	csvResp, err := client.Get(srv.URL + "/api/export?format=csv")
	if err != nil || csvResp.StatusCode != http.StatusOK {
		t.Fatalf("export csv failed: %v %v", csvResp, err)
	}
	csvBody, _ := io.ReadAll(csvResp.Body)
	_ = csvResp.Body.Close()
	if !strings.Contains(string(csvBody), "switch:Humidifier") {
		t.Fatalf("csv missing dynamic switch column: %s", string(csvBody))
	}

	// Admin creates one-time invite link
	resp = doJSON(t, client, http.MethodPost, srv.URL+"/api/admin/invites", map[string]any{
		"type":         "link",
		"expires_days": 7,
	}, true)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create invite failed: %d", resp.StatusCode)
	}
	var invOut struct {
		InviteURL string `json:"invite_url"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&invOut)
	_ = resp.Body.Close()
	if !strings.Contains(invOut.InviteURL, "?invite=") {
		t.Fatalf("expected invite URL token, got %q", invOut.InviteURL)
	}

	// Personal Bearer tokens CRUD + MCP endpoint integration + revoke
	resp = doJSON(t, client, http.MethodPost, srv.URL+"/api/tokens", map[string]any{
		"name":         "My Gemini CLI",
		"expires_days": 30,
	}, true)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create token failed: %d", resp.StatusCode)
	}
	var tokOut struct {
		Token       store.APIToken `json:"token"`
		AccessToken string         `json:"access_token"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&tokOut)
	_ = resp.Body.Close()
	if !strings.HasPrefix(tokOut.AccessToken, "dlm_") {
		t.Fatalf("expected dlm_ prefix token, got %q", tokOut.AccessToken)
	}

	mcpReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/mcp", bytes.NewReader([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"log_eczema_entry","arguments":{"local_date":"2026-12-22","notes":"Logged via MCP","skin_score":7}}}`)))
	mcpReq.Header.Set("Content-Type", "application/json")
	mcpReq.Header.Set("Authorization", "Bearer "+tokOut.AccessToken)
	mcpResp, err := http.DefaultClient.Do(mcpReq)
	if err != nil || mcpResp.StatusCode != http.StatusOK {
		t.Fatalf("mcp log call failed: %v %v", mcpResp, err)
	}
	_ = mcpResp.Body.Close()

	resp, err = client.Get(srv.URL + "/api/entries?source=agent")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("list agent entries failed: %v %v", resp, err)
	}
	var agList struct {
		Total int `json:"total"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&agList)
	_ = resp.Body.Close()
	if agList.Total != 1 {
		t.Fatalf("expected 1 agent-filled entry, got %d", agList.Total)
	}

	delReq, _ := http.NewRequest(http.MethodDelete, srv.URL+"/api/tokens/"+tokOut.Token.ID, nil)
	delReq.Header.Set("X-Requested-With", "fetch")
	delResp, err := client.Do(delReq)
	if err != nil || delResp.StatusCode != http.StatusOK {
		t.Fatalf("revoke token failed: %v %v", delResp, err)
	}
	_ = delResp.Body.Close()

	// Weather reverse-geocode rounding and validation
	resp, err = client.Get(srv.URL + "/api/weather/reverse?lat=43.7123&lon=-79.4234")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("weather reverse failed: resp=%v err=%v", resp, err)
	}
	var revOut struct {
		Label     string  `json:"label"`
		Latitude  float64 `json:"latitude"`
		Longitude float64 `json:"longitude"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&revOut)
	_ = resp.Body.Close()
	if revOut.Latitude != 43.71 || revOut.Longitude != -79.42 || revOut.Label != "43.71, -79.42" {
		t.Fatalf("unexpected reverse geocode response: %+v", revOut)
	}
	for _, bad := range []string{"lat=999&lon=0", "lat=abc&lon=10", "lat=NaN&lon=10", "lat=10&lon=181"} {
		r, err := client.Get(srv.URL + "/api/weather/reverse?" + bad)
		if err != nil || r.StatusCode != http.StatusBadRequest {
			t.Fatalf("expected 400 for %s, got resp=%v err=%v", bad, r, err)
		}
		_ = r.Body.Close()
	}

	// Health status endpoint (unconnected by default)
	resp, err = client.Get(srv.URL + "/api/health/status")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("health status failed: resp=%v err=%v", resp, err)
	}
	var hsOut struct {
		Connected bool `json:"connected"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&hsOut)
	_ = resp.Body.Close()
	if hsOut.Connected {
		t.Fatalf("expected unconnected health status by default")
	}

	// Hide suggestion removes it from GET /api/entries/suggestions; invalid kind returns 400
	resp = doJSON(t, client, http.MethodPost, srv.URL+"/api/entries/suggestions/hide", map[string]string{
		"kind":  "body_area",
		"value": "Scalp",
	}, true)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("hide suggestion failed: %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	resp, err = client.Get(srv.URL + "/api/entries/suggestions")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("get suggestions failed: resp=%v err=%v", resp, err)
	}
	var sugOut store.Suggestions
	_ = json.NewDecoder(resp.Body).Decode(&sugOut)
	_ = resp.Body.Close()
	for _, a := range sugOut.BodyAreas {
		if strings.EqualFold(a, "Scalp") {
			t.Fatalf("expected Scalp to be hidden from suggestions, got %+v", sugOut.BodyAreas)
		}
	}

	resp = doJSON(t, client, http.MethodPost, srv.URL+"/api/entries/suggestions/hide", map[string]string{
		"kind":  "mood",
		"value": "Tired",
	}, true)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("hide mood suggestion failed: %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	resp, err = client.Get(srv.URL + "/api/entries/suggestions")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("get suggestions after mood hide failed: resp=%v err=%v", resp, err)
	}
	var sugMoodOut store.Suggestions
	_ = json.NewDecoder(resp.Body).Decode(&sugMoodOut)
	_ = resp.Body.Close()
	for _, m := range sugMoodOut.Moods {
		if strings.EqualFold(m, "Tired") {
			t.Fatalf("expected Tired to be hidden from mood suggestions, got %+v", sugMoodOut.Moods)
		}
	}

	resp = doJSON(t, client, http.MethodPost, srv.URL+"/api/entries/suggestions/hide", map[string]string{
		"kind":  "bogus",
		"value": "Nope",
	}, true)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid suggestion kind, got %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	resp = doJSON(t, client, http.MethodDelete, srv.URL+"/api/entries/suggestions/hide", map[string]any{
		"all": true,
	}, true)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("clear hidden suggestions failed: %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	resp, err = client.Get(srv.URL + "/api/entries/suggestions")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("get suggestions after clear failed: resp=%v err=%v", resp, err)
	}
	var sugRestored store.Suggestions
	_ = json.NewDecoder(resp.Body).Decode(&sugRestored)
	_ = resp.Body.Close()
	foundScalp := false
	for _, a := range sugRestored.BodyAreas {
		if strings.EqualFold(a, "Scalp") {
			foundScalp = true
		}
	}
	if !foundScalp {
		t.Fatalf("expected Scalp restored after clearing hidden suggestions, got %+v", sugRestored.BodyAreas)
	}

	// Static PWA files served
	for _, path := range []string{"/", "/manifest.webmanifest", "/sw.js", "/icons/icon-192.png", "/js/views/report.js"} {
		r, err := client.Get(srv.URL + path)
		if err != nil || r.StatusCode != http.StatusOK {
			t.Fatalf("GET %s failed: %v %v", path, r, err)
		}
		_ = r.Body.Close()
	}

	// Current weather endpoint (unconfigured by default)
	resp, err = client.Get(srv.URL + "/api/weather/current")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("weather current failed: resp=%v err=%v", resp, err)
	}
	var wcOut struct {
		Configured bool `json:"configured"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&wcOut)
	_ = resp.Body.Close()
	if wcOut.Configured {
		t.Fatalf("expected unconfigured weather by default")
	}

	// Entry with woke_up_itching and weather_aqi / pollen persists and appears in calendar
	resp = doJSON(t, client, http.MethodPost, srv.URL+"/api/entries", map[string]any{
		"local_date":           "2026-12-15",
		"logged_at":            "2026-12-15T09:00:00Z",
		"skin_score":           8,
		"itch_score":           7,
		"woke_up_itching":      true,
		"weather_temp_c":       11.0,
		"weather_humidity":     32,
		"weather_summary":      "Clear",
		"weather_aqi":          58,
		"weather_pollen_level": "Moderate",
		"medications":          []string{"Hydrocortisone"},
	}, true)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create entry with wakeup/aqi failed: %d", resp.StatusCode)
	}
	var createdW struct {
		Entry store.Entry `json:"entry"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&createdW)
	_ = resp.Body.Close()
	if createdW.Entry.WokeUpItching == nil || !*createdW.Entry.WokeUpItching || createdW.Entry.WeatherAQI == nil || *createdW.Entry.WeatherAQI != 58 {
		t.Fatalf("unexpected created entry wakeup/aqi: %+v", createdW.Entry)
	}

	resp, err = client.Get(srv.URL + "/api/entries/calendar?month=2026-12")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("get calendar failed: resp=%v err=%v", resp, err)
	}
	var calOut store.CalendarMonth
	_ = json.NewDecoder(resp.Body).Decode(&calOut)
	_ = resp.Body.Close()
	if calOut.Month != "2026-12" || calOut.LoggedDays < 1 || calOut.FlareEpisodes < 1 {
		t.Fatalf("unexpected calendar response: %+v", calOut)
	}

	// Experiments CRUD
	resp = doJSON(t, client, http.MethodPost, srv.URL+"/api/experiments", map[string]any{
		"title":      "Humidifier in bedroom",
		"category":   "Environment",
		"started_on": "2026-12-16",
		"notes":      "Target 50% humidity",
	}, true)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create experiment failed: %d", resp.StatusCode)
	}
	var expCreated struct {
		Experiment store.RoutineChange `json:"experiment"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&expCreated)
	_ = resp.Body.Close()
	if expCreated.Experiment.ID == "" || expCreated.Experiment.Title != "Humidifier in bedroom" {
		t.Fatalf("unexpected experiment created: %+v", expCreated.Experiment)
	}

	resp, err = client.Get(srv.URL + "/api/experiments")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("list experiments failed: resp=%v err=%v", resp, err)
	}
	var expList struct {
		Experiments []store.RoutineChange `json:"experiments"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&expList)
	_ = resp.Body.Close()
	if len(expList.Experiments) != 1 {
		t.Fatalf("expected 1 experiment, got %d", len(expList.Experiments))
	}

	resp = doJSON(t, client, http.MethodPut, srv.URL+"/api/experiments/"+expCreated.Experiment.ID, map[string]any{
		"title":      "Warm mist humidifier",
		"category":   "Environment",
		"started_on": "2026-12-16",
		"ended_on":   "2026-12-22",
	}, true)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update experiment failed: %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	delResp2 := doJSON(t, client, http.MethodDelete, srv.URL+"/api/experiments/"+expCreated.Experiment.ID, nil, true)
	if delResp2.StatusCode != http.StatusOK {
		t.Fatalf("delete experiment failed: %d", delResp2.StatusCode)
	}
	_ = delResp2.Body.Close()
}

func TestWidgetEndpointsWithBearerToken(t *testing.T) {
	srv, cookieClient := newTestServer(t)

	// Unauthenticated & invalid Bearer token return 401.
	plainClient := &http.Client{}
	resp, err := plainClient.Get(srv.URL + "/api/widget/today")
	if err != nil {
		t.Fatalf("get widget today unauth: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauthenticated, got %d", resp.StatusCode)
	}

	reqBad, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/widget/today", nil)
	reqBad.Header.Set("Authorization", "Bearer dl_invalid_token")
	resp, err = plainClient.Do(reqBad)
	if err != nil {
		t.Fatalf("get widget today bad token: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 invalid bearer token, got %d", resp.StatusCode)
	}

	// Sign in via cookie client to generate a Personal API Token.
	resp = doJSON(t, cookieClient, http.MethodPost, srv.URL+"/auth/dev/login", map[string]string{
		"email": "admin@localhost.test",
		"name":  "Admin",
	}, true)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("dev login failed: %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	resp = doJSON(t, cookieClient, http.MethodPost, srv.URL+"/api/tokens", map[string]any{
		"name":         "Mobile Widget",
		"expires_days": 0,
	}, true)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create token failed: %d", resp.StatusCode)
	}
	var tokOut struct {
		AccessToken string `json:"access_token"`
		Token       struct {
			ID string `json:"id"`
		} `json:"token"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&tokOut)
	_ = resp.Body.Close()
	if tokOut.AccessToken == "" || tokOut.Token.ID == "" {
		t.Fatalf("expected access_token and token.id, got %+v", tokOut)
	}

	bearerDo := func(method, url string, body any) *http.Response {
		var rdr io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		}
		req, err := http.NewRequest(method, url, rdr)
		if err != nil {
			t.Fatalf("new req: %v", err)
		}
		req.Header.Set("Authorization", "Bearer "+tokOut.AccessToken)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		out, err := plainClient.Do(req)
		if err != nil {
			t.Fatalf("do bearer %s %s: %v", method, url, err)
		}
		return out
	}

	// Empty today state (no cookies, no X-Requested-With).
	resp = bearerDo(http.MethodGet, srv.URL+"/api/widget/today?local_date=2026-12-22", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("widget today empty failed: %d", resp.StatusCode)
	}
	var today map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&today)
	_ = resp.Body.Close()
	if today["logged_today"] != false {
		t.Fatalf("expected logged_today=false, got %+v", today)
	}

	// First moisturize creates entry (count=1), second increments (count=2).
	resp = bearerDo(http.MethodPost, srv.URL+"/api/widget/quick", map[string]any{
		"action":     "moisturize",
		"local_date": "2026-12-22",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("first moisturize expected 201, got %d", resp.StatusCode)
	}
	var qOut map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&qOut)
	_ = resp.Body.Close()
	if qOut["moisturizer_count"] != float64(1) {
		t.Fatalf("expected moisturizer_count=1, got %+v", qOut)
	}

	resp = bearerDo(http.MethodPost, srv.URL+"/api/widget/quick", map[string]any{
		"action":     "moisturize",
		"local_date": "2026-12-22",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("second moisturize expected 200, got %d", resp.StatusCode)
	}
	_ = json.NewDecoder(resp.Body).Decode(&qOut)
	_ = resp.Body.Close()
	if qOut["moisturizer_count"] != float64(2) {
		t.Fatalf("expected moisturizer_count=2, got %+v", qOut)
	}

	// Quick skin score creates entry.
	resp = bearerDo(http.MethodPost, srv.URL+"/api/widget/quick", map[string]any{
		"action":     "skin",
		"local_date": "2026-12-22",
		"skin_score": 3,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("quick skin expected 201, got %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	// Calm day shortcut works.
	resp = bearerDo(http.MethodPost, srv.URL+"/api/widget/quick", map[string]any{
		"action":     "calm_day",
		"local_date": "2026-12-23",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("calm_day expected 201, got %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	// Check updated today snapshot & status_line.
	resp = bearerDo(http.MethodGet, srv.URL+"/api/widget/today?local_date=2026-12-22", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("widget today updated failed: %d", resp.StatusCode)
	}
	_ = json.NewDecoder(resp.Body).Decode(&today)
	_ = resp.Body.Close()
	if today["logged_today"] != true || today["moisturizer_count"] != float64(2) || today["skin_score"] != float64(3) {
		t.Fatalf("unexpected today payload: %+v", today)
	}
	if line, _ := today["status_line"].(string); !strings.Contains(line, "Skin 3/10") || !strings.Contains(line, "Moist 2×") {
		t.Fatalf("unexpected status_line: %q", line)
	}

	// Revoking token immediately blocks widget access.
	delResp := doJSON(t, cookieClient, http.MethodDelete, srv.URL+"/api/tokens/"+tokOut.Token.ID, nil, true)
	if delResp.StatusCode != http.StatusOK {
		t.Fatalf("revoke token failed: %d", delResp.StatusCode)
	}
	_ = delResp.Body.Close()

	resp = bearerDo(http.MethodGet, srv.URL+"/api/widget/today?local_date=2026-12-22", nil)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 after token revoke, got %d", resp.StatusCode)
	}
}
