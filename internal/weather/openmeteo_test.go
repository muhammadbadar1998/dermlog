package weather_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"dermlog/internal/weather"
)

func TestOpenMeteoSearchAndCurrent(t *testing.T) {
	forecastCalls := 0
	aqStatus := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasPrefix(r.URL.Path, "/search") {
			_, _ = w.Write([]byte(`{"results":[{"name":"Toronto","admin1":"Ontario","country":"Canada","latitude":43.7,"longitude":-79.42}]}`))
			return
		}
		if strings.HasPrefix(r.URL.Path, "/forecast") {
			forecastCalls++
			_, _ = w.Write([]byte(`{"current":{"temperature_2m":12.4,"relative_humidity_2m":34.6,"weather_code":2}}`))
			return
		}
		if strings.HasPrefix(r.URL.Path, "/air-quality") {
			if aqStatus != http.StatusOK {
				http.Error(w, "not found", aqStatus)
				return
			}
			_, _ = w.Write([]byte(`{"current":{"us_aqi":42.2,"pm2_5":9.36,"alder_pollen":null,"birch_pollen":62.4,"grass_pollen":12.1,"mugwort_pollen":null,"olive_pollen":null,"ragweed_pollen":4.0}}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	c := weather.NewClient(srv.URL, srv.URL)
	locs, err := c.SearchCities(context.Background(), "Toronto")
	if err != nil || len(locs) != 1 || locs[0].Label != "Toronto, Ontario, Canada" {
		t.Fatalf("unexpected search results: %+v err=%v", locs, err)
	}

	snap, err := c.FetchCurrent(context.Background(), 43.7, -79.42)
	if err != nil || snap == nil {
		t.Fatalf("FetchCurrent failed: %v", err)
	}
	if snap.TempC != 12.4 || snap.Humidity != 35 || snap.Summary != "Partly cloudy" {
		t.Fatalf("unexpected weather snapshot: %+v", snap)
	}
	if snap.AQI == nil || *snap.AQI != 42 {
		t.Fatalf("expected AQI 42, got %+v", snap.AQI)
	}
	if snap.PM25 == nil || *snap.PM25 != 9.4 {
		t.Fatalf("expected PM2.5 9.4, got %+v", snap.PM25)
	}
	if snap.PollenMax == nil || *snap.PollenMax != 62.4 || snap.PollenLevel != "High" {
		t.Fatalf("expected High pollen 62.4, got max=%+v level=%q", snap.PollenMax, snap.PollenLevel)
	}

	// Second call within TTL should hit cache.
	cached, err := c.FetchCurrent(context.Background(), 43.704, -79.421)
	if err != nil || cached == nil || forecastCalls != 1 {
		t.Fatalf("expected cache hit (forecastCalls=1), got calls=%d err=%v", forecastCalls, err)
	}

	// Graceful fallback when air-quality returns 404 for a different coordinate.
	aqStatus = http.StatusNotFound
	fallback, err := c.FetchCurrent(context.Background(), 40.71, -74.01)
	if err != nil || fallback == nil {
		t.Fatalf("expected weather to succeed even when AQ fails, got err=%v", err)
	}
	if fallback.AQI != nil || fallback.PollenLevel != "" || fallback.PollenMax != nil {
		t.Fatalf("expected empty AQ/pollen on 404, got %+v", fallback)
	}
}

func TestReverseGeocodeAndFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("latitude") == "0.0000" {
			http.Error(w, "boom", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("latitude") == "40.7100" {
			_, _ = w.Write([]byte(`{"city":"","locality":"Manhattan","principalSubdivision":"New York","countryName":"United States"}`))
			return
		}
		_, _ = w.Write([]byte(`{"city":"Toronto","locality":"Toronto","principalSubdivision":"Ontario","countryName":"Canada"}`))
	}))
	defer srv.Close()

	c := weather.NewClient(srv.URL, srv.URL)
	c.SetReverseBase(srv.URL)

	label, err := c.ReverseGeocode(context.Background(), 43.71, -79.42)
	if err != nil || label != "Toronto, Ontario, Canada" {
		t.Fatalf("unexpected reverse geocode label=%q err=%v", label, err)
	}

	label, err = c.ReverseGeocode(context.Background(), 40.71, -74.01)
	if err != nil || label != "Manhattan, New York, United States" {
		t.Fatalf("unexpected locality fallback label=%q err=%v", label, err)
	}

	label, err = c.ReverseGeocode(context.Background(), 0, 0)
	if err == nil || label != "0.00, 0.00" {
		t.Fatalf("expected error and coordinate fallback, got label=%q err=%v", label, err)
	}
}
