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
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strconv"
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

// FetchDaySummary fetches sleep, daily resting heart rate, HRV, and menstrual period status for localDate (YYYY-MM-DD).
// Individual scope/endpoint errors (403/404) are recorded in Warnings so partial data still returns.
// A 401 from any endpoint returns ErrTokenExpired.
func (c *Client) FetchDaySummary(ctx context.Context, accessToken, localDate string) (*DaySummary, error) {
	localDate = strings.TrimSpace(localDate)
	target, err := time.Parse("2006-01-02", localDate)
	if err != nil {
		target = time.Now().UTC().Truncate(24 * time.Hour)
		localDate = target.Format("2006-01-02")
	}
	dayMinus1 := target.AddDate(0, 0, -1).Format("2006-01-02")
	dayMinus2 := target.AddDate(0, 0, -2).Format("2006-01-02")
	dayPlus1 := target.AddDate(0, 0, 1).Format("2006-01-02")
	dayMinus14 := target.AddDate(0, 0, -14).Format("2006-01-02")

	summary := &DaySummary{Date: localDate}

	// 1. Sleep
	sleepFilter := fmt.Sprintf(`sleep.interval.start_time >= "%sT00:00:00Z" AND sleep.interval.start_time <= "%sT23:59:59Z"`, dayMinus2, dayPlus1)
	sleepPoints, _, err := c.listWithFilterFallback(ctx, accessToken, "sleep", 20, sleepFilter)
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

	// 2. Daily Resting Heart Rate (Google Health v4 uses daily-resting-heart-rate)
	rhrFilter := fmt.Sprintf(`daily_resting_heart_rate.date >= "%s" AND daily_resting_heart_rate.date <= "%s"`, dayMinus2, localDate)
	rhrKeys := []string{"beatsPerMinute", "restingHeartRateBeatsPerMinute", "bpm", "restingHeartRate", "value"}
	rhrPoints, _, err := c.listWithFilterFallback(ctx, accessToken, "daily-resting-heart-rate", 10, rhrFilter)
	if errors.Is(err, ErrTokenExpired) {
		return nil, ErrTokenExpired
	}
	if err != nil {
		summary.Warnings = append(summary.Warnings, "Resting HR unavailable: "+err.Error())
	} else if v, ok := extractNumericForDate(rhrPoints, localDate, rhrKeys); ok && v >= 25 && v <= 240 {
		r := int(math.Round(v))
		summary.RestingHR = &r
	}

	// 3. Daily HRV (with intraday heart-rate-variability fallback)
	hrvFilter := fmt.Sprintf(`daily_heart_rate_variability.date >= "%s" AND daily_heart_rate_variability.date <= "%s"`, dayMinus2, localDate)
	hrvKeys := []string{
		"averageHeartRateVariabilityMilliseconds",
		"deepSleepRootMeanSquareOfSuccessiveDifferencesMilliseconds",
		"dailyRmssd", "rmssd", "milliseconds", "hrvMs", "value",
	}
	hrvPoints, _, err := c.listWithFilterFallback(ctx, accessToken, "daily-heart-rate-variability", 10, hrvFilter)
	if errors.Is(err, ErrTokenExpired) {
		return nil, ErrTokenExpired
	}
	var hrvFound bool
	if err == nil {
		if v, ok := extractNumericForDate(hrvPoints, localDate, hrvKeys); ok && v >= 0 && v <= 500 {
			rounded := math.Round(v*10) / 10
			summary.HRVMs = &rounded
			hrvFound = true
		}
	}
	if !hrvFound {
		intradayFilter := fmt.Sprintf(`heart_rate_variability.sample_time.physical_time >= "%sT00:00:00Z"`, dayMinus1)
		intradayPoints, _, iErr := c.listWithFilterFallback(ctx, accessToken, "heart-rate-variability", 20, intradayFilter)
		if errors.Is(iErr, ErrTokenExpired) {
			return nil, ErrTokenExpired
		}
		if iErr == nil {
			if v, ok := extractNumericForDate(intradayPoints, localDate, hrvKeys); ok && v >= 0 && v <= 500 {
				rounded := math.Round(v*10) / 10
				summary.HRVMs = &rounded
				hrvFound = true
			}
		} else if err != nil {
			summary.Warnings = append(summary.Warnings, "HRV unavailable: "+err.Error())
		}
	}

	// 4. Menstrual period (best-effort; Google Health v4 may expose menstrual-period as write-only / unsupported for reads)
	periodFilter := fmt.Sprintf(`menstrual_period.interval.start_time >= "%sT00:00:00Z"`, dayMinus14)
	periodPoints, pStatus, pErr := c.listWithFilterFallback(ctx, accessToken, "menstrual-period", 10, periodFilter)
	if errors.Is(pErr, ErrTokenExpired) {
		return nil, ErrTokenExpired
	}
	if pErr != nil {
		if pStatus == http.StatusBadRequest || pStatus == http.StatusForbidden || pStatus == http.StatusNotFound {
			slog.Info("google health menstrual-period read unavailable", "status", pStatus, "err", pErr)
		} else {
			summary.Warnings = append(summary.Warnings, "Cycle data unavailable: "+pErr.Error())
		}
	} else if isPeriodActive(periodPoints, localDate) {
		summary.OnPeriod = true
		summary.CyclePhase = "Period"
	}

	return summary, nil
}

func (c *Client) listWithFilterFallback(ctx context.Context, accessToken, dataType string, pageSize int, filter string) ([]map[string]any, int, error) {
	pts, status, err := c.listDataPoints(ctx, accessToken, dataType, pageSize, filter)
	if err != nil && filter != "" && status == http.StatusBadRequest {
		return c.listDataPoints(ctx, accessToken, dataType, pageSize, "")
	}
	return pts, status, err
}

func (c *Client) listDataPoints(ctx context.Context, accessToken, dataType string, pageSize int, filter string) ([]map[string]any, int, error) {
	u := fmt.Sprintf("%s/users/me/dataTypes/%s/dataPoints?pageSize=%d", c.baseURL, dataType, pageSize)
	if filter != "" {
		u += "&filter=" + url.QueryEscape(filter)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized {
		return nil, resp.StatusCode, ErrTokenExpired
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		detail := parseGoogleErrorMessage(body)
		slog.Info("google health api non-200", "data_type", dataType, "status", resp.StatusCode, "detail", detail)
		if detail != "" {
			return nil, resp.StatusCode, fmt.Errorf("HTTP %d (%s)", resp.StatusCode, detail)
		}
		return nil, resp.StatusCode, fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	var raw struct {
		DataPoints []map[string]any `json:"dataPoints"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, resp.StatusCode, err
	}
	return raw.DataPoints, resp.StatusCode, nil
}

func parseGoogleErrorMessage(body []byte) string {
	var parsed struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &parsed); err == nil && strings.TrimSpace(parsed.Error.Message) != "" {
		msg := strings.TrimSpace(parsed.Error.Message)
		if len(msg) > 120 {
			msg = msg[:120] + "…"
		}
		return msg
	}
	return ""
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
	var fallbackDate time.Time
	hasFallback := false

	for _, dp := range points {
		val, ok := findFloatDeep(dp, keys)
		if !ok {
			continue
		}
		dpDateStr := extractPointDate(dp)
		if dpDateStr == localDate {
			return val, true
		}
		if dpDateStr != "" {
			if parsed, err := time.Parse("2006-01-02", dpDateStr); err == nil {
				daysDiff := target.Sub(parsed).Hours() / 24
				if daysDiff >= 0 && daysDiff <= 2 && (!hasFallback || parsed.After(fallbackDate)) {
					fallback = val
					fallbackDate = parsed
					hasFallback = true
				}
			}
		}
	}
	return fallback, hasFallback
}

func extractPointDate(m map[string]any) string {
	// Check explicit "date" field first (either string "YYYY-MM-DD" or google.type.Date object).
	if raw, ok := m["date"]; ok {
		if s, ok := raw.(string); ok {
			if p := datePrefix(strings.TrimSpace(s)); len(p) == 10 {
				return p
			}
		}
		if obj, ok := raw.(map[string]any); ok {
			if y, ok1 := parseJSONNumber(obj["year"]); ok1 {
				if mo, ok2 := parseJSONNumber(obj["month"]); ok2 {
					if d, ok3 := parseJSONNumber(obj["day"]); ok3 {
						return fmt.Sprintf("%04d-%02d-%02d", int(y), int(mo), int(d))
					}
				}
			}
		}
	}
	for _, k := range []string{"endTime", "startTime", "sampleTime", "physicalTime", "timestamp", "time"} {
		if s := strAt(m, k); s != "" {
			if p := datePrefix(s); len(p) == 10 && strings.Contains(p, "-") {
				return p
			}
		}
	}
	for _, v := range m {
		if sub, ok := v.(map[string]any); ok {
			if s := extractPointDate(sub); s != "" {
				return s
			}
		}
	}
	return ""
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
			if f, ok := parseJSONNumber(raw); ok {
				return f, true
			}
		}
	}
	return 0, false
}

func parseJSONNumber(raw any) (float64, bool) {
	switch v := raw.(type) {
	case float64:
		return v, true
	case string:
		s := strings.TrimSpace(v)
		if s == "" {
			return 0, false
		}
		if f, err := strconv.ParseFloat(s, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			return f, true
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
