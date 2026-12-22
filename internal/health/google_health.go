package health

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"

	"golang.org/x/oauth2"
)

const (
	DefaultBaseURL    = "https://health.googleapis.com/v4"
	ScopeSleep        = "https://www.googleapis.com/auth/googlehealth.sleep.readonly"
	ScopeMetrics      = "https://www.googleapis.com/auth/googlehealth.health_metrics_and_measurements.readonly"
	ScopeReproductive = "https://www.googleapis.com/auth/googlehealth.reproductive_health.readonly"
)

// DefaultScopes lists the read-only Google Health scopes requested during incremental connect.
var DefaultScopes = []string{ScopeSleep, ScopeMetrics, ScopeReproductive}

// ErrTokenExpired indicates the Google Health access token was rejected with 401.
var ErrTokenExpired = errors.New("google health access token expired or revoked")

// DaySummary holds normalized health metrics fetched for a single local calendar date.
type DaySummary struct {
	Date         string   `json:"date"`
	SleepHours   *float64 `json:"sleep_hours"`
	SleepQuality *int     `json:"sleep_quality"`
	RestingHR    *int     `json:"resting_hr"`
	HRVMs        *float64 `json:"hrv_ms"`
	CyclePhase   string   `json:"cycle_phase"`
	OnPeriod     bool     `json:"on_period"`
	Warnings     []string `json:"warnings,omitempty"`
}

// Client queries the Google Health REST API (v4) for sleep, heart metrics, and cycle data.
type Client struct {
	baseURL    string
	httpClient *http.Client
}

// NewClient creates a Google Health API client with a 5-second timeout.
func NewClient(baseURL string) *Client {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	return &Client{
		baseURL:    baseURL,
		httpClient: &http.Client{Timeout: 5 * time.Second},
	}
}

func deriveTokenKey(sessionSecret []byte) []byte {
	mac := hmac.New(sha256.New, sessionSecret)
	mac.Write([]byte("dermlog-health-token-aes256gcm-v1"))
	return mac.Sum(nil)
}

// EncryptTokens encrypts an OAuth2 token payload using AES-256-GCM bound to userID via AAD.
func EncryptTokens(sessionSecret []byte, userID string, tok *oauth2.Token) (string, error) {
	if tok == nil {
		return "", errors.New("token is nil")
	}
	raw, err := json.Marshal(tok)
	if err != nil {
		return "", fmt.Errorf("marshal token: %w", err)
	}
	block, err := aes.NewCipher(deriveTokenKey(sessionSecret))
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, raw, []byte(userID))
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// DecryptTokens decrypts an OAuth2 token previously sealed with EncryptTokens for userID.
func DecryptTokens(sessionSecret []byte, userID, ciphertext string) (*oauth2.Token, error) {
	sealed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(ciphertext))
	if err != nil {
		return nil, fmt.Errorf("decode token: %w", err)
	}
	block, err := aes.NewCipher(deriveTokenKey(sessionSecret))
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	ns := gcm.NonceSize()
	if len(sealed) < ns {
		return nil, errors.New("ciphertext too short")
	}
	raw, err := gcm.Open(nil, sealed[:ns], sealed[ns:], []byte(userID))
	if err != nil {
		return nil, fmt.Errorf("decrypt token: %w", err)
	}
	var tok oauth2.Token
	if err := json.Unmarshal(raw, &tok); err != nil {
		return nil, fmt.Errorf("unmarshal token: %w", err)
	}
	return &tok, nil
}

// FetchDaySummary fetches sleep, resting heart rate, HRV, and menstrual period status for localDate (YYYY-MM-DD).
// Individual scope/endpoint errors (403/404) are recorded in Warnings so partial data still returns.
// A 401 from any endpoint returns ErrTokenExpired.
func (c *Client) FetchDaySummary(ctx context.Context, accessToken, localDate string) (*DaySummary, error) {
	localDate = strings.TrimSpace(localDate)
	if _, err := time.Parse("2006-01-02", localDate); err != nil {
		localDate = time.Now().UTC().Format("2006-01-02")
	}
	summary := &DaySummary{Date: localDate}

	// 1. Sleep
	sleepPoints, err := c.listDataPoints(ctx, accessToken, "sleep", 20)
	if errors.Is(err, ErrTokenExpired) {
		return nil, ErrTokenExpired
	}
	if err != nil {
		summary.Warnings = append(summary.Warnings, "Sleep unavailable: "+err.Error())
	} else {
		hrs, qual := extractSleepForDate(sleepPoints, localDate)
		summary.SleepHours = hrs
		summary.SleepQuality = qual
	}

	// 2. Resting Heart Rate
	rhrPoints, err := c.listDataPoints(ctx, accessToken, "resting-heart-rate", 10)
	if errors.Is(err, ErrTokenExpired) {
		return nil, ErrTokenExpired
	}
	if err != nil {
		summary.Warnings = append(summary.Warnings, "Resting HR unavailable: "+err.Error())
	} else if v, ok := extractNumericForDate(rhrPoints, localDate, []string{"beatsPerMinute", "bpm", "restingHeartRate", "value"}); ok && v >= 25 && v <= 240 {
		r := int(math.Round(v))
		summary.RestingHR = &r
	}

	// 3. HRV
	hrvPoints, err := c.listDataPoints(ctx, accessToken, "heart-rate-variability", 10)
	if errors.Is(err, ErrTokenExpired) {
		return nil, ErrTokenExpired
	}
	if err != nil {
		summary.Warnings = append(summary.Warnings, "HRV unavailable: "+err.Error())
	} else if v, ok := extractNumericForDate(hrvPoints, localDate, []string{"dailyRmssd", "rmssd", "milliseconds", "hrvMs", "value"}); ok && v >= 0 && v <= 500 {
		rounded := math.Round(v*10) / 10
		summary.HRVMs = &rounded
	}

	// 4. Menstrual period
	periodPoints, err := c.listDataPoints(ctx, accessToken, "menstrual-period", 10)
	if errors.Is(err, ErrTokenExpired) {
		return nil, ErrTokenExpired
	}
	if err != nil {
		summary.Warnings = append(summary.Warnings, "Cycle data unavailable: "+err.Error())
	} else if isPeriodActive(periodPoints, localDate) {
		summary.OnPeriod = true
		summary.CyclePhase = "Period"
	}

	return summary, nil
}

func (c *Client) listDataPoints(ctx context.Context, accessToken, dataType string, pageSize int) ([]map[string]any, error) {
	u := fmt.Sprintf("%s/users/me/dataTypes/%s/dataPoints?pageSize=%d", c.baseURL, dataType, pageSize)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized {
		return nil, ErrTokenExpired
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	var raw struct {
		DataPoints []map[string]any `json:"dataPoints"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, err
	}
	return raw.DataPoints, nil
}

func extractSleepForDate(points []map[string]any, localDate string) (*float64, *int) {
	var totalAsleepMin float64
	var totalAwakeMin float64
	matched := false

	for _, dp := range points {
		sleepObj, _ := dp["sleep"].(map[string]any)
		interval, _ := sleepObj["interval"].(map[string]any)
		startStr := firstNonEmpty(strAt(interval, "startTime"), strAt(dp, "startTime"))
		endStr := firstNonEmpty(strAt(interval, "endTime"), strAt(dp, "endTime"))

		endDate := datePrefix(endStr)
		startDate := datePrefix(startStr)
		if endDate != localDate && startDate != localDate {
			continue
		}
		matched = true

		summary, _ := sleepObj["summary"].(map[string]any)
		if mins, ok := firstFloat(summary, "minutesAsleep", "minutes_asleep"); ok && mins > 0 {
			totalAsleepMin += mins
			if aw, ok := firstFloat(summary, "minutesAwake", "minutes_awake"); ok && aw >= 0 {
				totalAwakeMin += aw
			}
		} else if startStr != "" && endStr != "" {
			st, err1 := time.Parse(time.RFC3339, startStr)
			et, err2 := time.Parse(time.RFC3339, endStr)
			if err1 == nil && err2 == nil && et.After(st) {
				totalAsleepMin += et.Sub(st).Minutes()
			}
		}
	}

	if !matched || totalAsleepMin <= 0 {
		return nil, nil
	}
	hours := math.Round((totalAsleepMin/60.0)*2) / 2
	if hours > 24 {
		hours = 24
	}
	qual := sleepQualityScore(hours, totalAsleepMin, totalAwakeMin)
	return &hours, &qual
}

func sleepQualityScore(hours, asleepMin, awakeMin float64) int {
	score := 1
	switch {
	case hours >= 7.5:
		score = 5
	case hours >= 6.5:
		score = 4
	case hours >= 5.5:
		score = 3
	case hours >= 4.5:
		score = 2
	default:
		score = 1
	}
	if total := asleepMin + awakeMin; total > 0 && awakeMin > 0 {
		eff := asleepMin / total
		if eff < 0.85 && score > 1 {
			score--
		}
	}
	return score
}

func extractNumericForDate(points []map[string]any, localDate string, keys []string) (float64, bool) {
	target, _ := time.Parse("2006-01-02", localDate)
	var fallback float64
	hasFallback := false

	for _, dp := range points {
		ts := findTimestamp(dp)
		dpDate := datePrefix(ts)
		val, ok := findFloatDeep(dp, keys)
		if !ok {
			continue
		}
		if dpDate == localDate {
			return val, true
		}
		if !hasFallback && ts != "" {
			if parsed, err := time.Parse(time.RFC3339, ts); err == nil {
				diff := math.Abs(parsed.Sub(target.Add(12 * time.Hour)).Hours())
				if diff <= 36 {
					fallback = val
					hasFallback = true
				}
			}
		}
	}
	return fallback, hasFallback
}

func isPeriodActive(points []map[string]any, localDate string) bool {
	target, err := time.Parse("2006-01-02", localDate)
	if err != nil {
		return false
	}
	for _, dp := range points {
		var interval map[string]any
		for _, k := range []string{"menstrualPeriod", "menstrual_period", "period"} {
			if m, ok := dp[k].(map[string]any); ok {
				if iv, ok := m["interval"].(map[string]any); ok {
					interval = iv
					break
				}
				interval = m
				break
			}
		}
		if interval == nil {
			interval, _ = dp["interval"].(map[string]any)
		}
		startStr := firstNonEmpty(strAt(interval, "startTime"), strAt(dp, "startTime"))
		endStr := firstNonEmpty(strAt(interval, "endTime"), strAt(dp, "endTime"))
		startDateStr := datePrefix(startStr)
		if startDateStr == "" {
			continue
		}
		startDate, err := time.Parse("2006-01-02", startDateStr)
		if err != nil {
			continue
		}
		endDateStr := datePrefix(endStr)
		if endDateStr != "" {
			if endDate, err := time.Parse("2006-01-02", endDateStr); err == nil {
				if !target.Before(startDate) && !target.After(endDate) {
					return true
				}
				continue
			}
		}
		days := target.Sub(startDate).Hours() / 24
		if days >= 0 && days <= 5 {
			return true
		}
	}
	return false
}

func findTimestamp(m map[string]any) string {
	for _, k := range []string{"endTime", "startTime", "sampleTime", "timestamp", "time"} {
		if s := strAt(m, k); s != "" {
			return s
		}
	}
	for _, v := range m {
		if sub, ok := v.(map[string]any); ok {
			if s := findTimestamp(sub); s != "" {
				return s
			}
		}
	}
	return ""
}

func findFloatDeep(m map[string]any, keys []string) (float64, bool) {
	if v, ok := firstFloat(m, keys...); ok {
		return v, true
	}
	for _, v := range m {
		if sub, ok := v.(map[string]any); ok {
			if fv, ok := findFloatDeep(sub, keys); ok {
				return fv, true
			}
		}
	}
	return 0, false
}

func firstFloat(m map[string]any, keys ...string) (float64, bool) {
	if m == nil {
		return 0, false
	}
	for _, k := range keys {
		if raw, ok := m[k]; ok {
			if f, ok := raw.(float64); ok {
				return f, true
			}
		}
	}
	return 0, false
}

func strAt(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	s, _ := m[key].(string)
	return strings.TrimSpace(s)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func datePrefix(rfc3339 string) string {
	if len(rfc3339) >= 10 {
		return rfc3339[:10]
	}
	return ""
}
