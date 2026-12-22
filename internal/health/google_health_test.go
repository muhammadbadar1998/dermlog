package health_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"dermlog/internal/health"
)

func TestTokenEncryptionRoundTripAndAAD(t *testing.T) {
	secret := bytes.Repeat([]byte("s"), 32)
	orig := &oauth2.Token{
		AccessToken:  "ya29.test-access",
		RefreshToken: "1//test-refresh",
		TokenType:    "Bearer",
		Expiry:       time.Now().UTC().Add(time.Hour).Truncate(time.Second),
	}

	enc, err := health.EncryptTokens(secret, "user-1", orig)
	if err != nil {
		t.Fatalf("EncryptTokens: %v", err)
	}
	if strings.Contains(enc, "ya29.test-access") {
		t.Fatal("ciphertext must not contain plaintext token")
	}

	dec, err := health.DecryptTokens(secret, "user-1", enc)
	if err != nil {
		t.Fatalf("DecryptTokens: %v", err)
	}
	if dec.AccessToken != orig.AccessToken || dec.RefreshToken != orig.RefreshToken {
		t.Fatalf("mismatch after decrypt: %+v", dec)
	}

	if _, err := health.DecryptTokens(secret, "user-2", enc); err == nil {
		t.Fatal("expected AAD mismatch error when decrypting under a different userID")
	}
}

func TestFetchDaySummaryAndPartialScope(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok-ok" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "/dataTypes/sleep/dataPoints"):
			_, _ = w.Write([]byte(`{"dataPoints":[{"sleep":{"interval":{"startTime":"2026-12-21T23:00:00Z","endTime":"2026-12-22T07:00:00Z"},"summary":{"minutesAsleep":445,"minutesAwake":35}}}]}`))
		case strings.Contains(r.URL.Path, "/dataTypes/daily-resting-heart-rate/dataPoints"):
			_, _ = w.Write([]byte(`{"dataPoints":[{"dailyRestingHeartRate":{"date":{"year":2026,"month":12,"day":22},"beatsPerMinute":"58"}}]}`))
		case strings.Contains(r.URL.Path, "/dataTypes/daily-heart-rate-variability/dataPoints"):
			_, _ = w.Write([]byte(`{"dataPoints":[{"dailyHeartRateVariability":{"date":{"year":2026,"month":12,"day":22},"averageHeartRateVariabilityMilliseconds":62.44}}]}`))
		case strings.Contains(r.URL.Path, "/dataTypes/menstrual-period/dataPoints"):
			_, _ = w.Write([]byte(`{"dataPoints":[{"menstrualPeriod":{"interval":{"startTime":"2026-12-20T00:00:00Z","endTime":"2026-12-24T23:59:59Z"}}}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := health.NewClient(srv.URL)
	sum, err := c.FetchDaySummary(context.Background(), "tok-ok", "2026-12-22")
	if err != nil {
		t.Fatalf("FetchDaySummary: %v", err)
	}
	if sum.SleepHours == nil || *sum.SleepHours != 7.5 {
		t.Fatalf("expected 7.5h sleep, got %+v", sum.SleepHours)
	}
	if sum.SleepQuality == nil || *sum.SleepQuality != 5 {
		t.Fatalf("expected sleep quality 5, got %+v", sum.SleepQuality)
	}
	if sum.RestingHR == nil || *sum.RestingHR != 58 {
		t.Fatalf("expected RHR 58, got %+v", sum.RestingHR)
	}
	if sum.HRVMs == nil || *sum.HRVMs != 62.4 {
		t.Fatalf("expected HRV 62.4, got %+v", sum.HRVMs)
	}
	if !sum.OnPeriod || sum.CyclePhase != "Period" {
		t.Fatalf("expected OnPeriod=true CyclePhase=Period, got %+v", sum)
	}
	if len(sum.Warnings) != 0 {
		t.Fatalf("expected no warnings, got %+v", sum.Warnings)
	}

	// Partial 403 + menstrual-period 400 should still return sleep cleanly,
	// with warnings for RHR & HRV only (no noisy warning for menstrual-period 400).
	partialSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/dataTypes/sleep/dataPoints") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"dataPoints":[{"sleep":{"interval":{"startTime":"2026-12-22T00:00:00Z","endTime":"2026-12-22T06:00:00Z"}}}]}`))
			return
		}
		if strings.Contains(r.URL.Path, "/dataTypes/menstrual-period/dataPoints") {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"Data type not readable"}}`))
			return
		}
		http.Error(w, "forbidden", http.StatusForbidden)
	}))
	defer partialSrv.Close()

	pc := health.NewClient(partialSrv.URL)
	psum, err := pc.FetchDaySummary(context.Background(), "tok-ok", "2026-12-22")
	if err != nil {
		t.Fatalf("partial FetchDaySummary failed: %v", err)
	}
	if psum.SleepHours == nil || *psum.SleepHours != 6 {
		t.Fatalf("expected 6h sleep fallback, got %+v", psum.SleepHours)
	}
	if len(psum.Warnings) != 2 {
		t.Fatalf("expected 2 warnings (RHR & HRV only, not menstrual-period 400), got %+v", psum.Warnings)
	}

	// 401 should return ErrTokenExpired.
	if _, err := c.FetchDaySummary(context.Background(), "tok-bad", "2026-12-22"); err != health.ErrTokenExpired {
		t.Fatalf("expected ErrTokenExpired, got %v", err)
	}
}
