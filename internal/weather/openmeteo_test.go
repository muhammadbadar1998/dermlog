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
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasPrefix(r.URL.Path, "/search") {
			_, _ = w.Write([]byte(`{"results":[{"name":"Toronto","admin1":"Ontario","country":"Canada","latitude":43.7,"longitude":-79.42}]}`))
			return
		}
		if strings.HasPrefix(r.URL.Path, "/forecast") {
			_, _ = w.Write([]byte(`{"current":{"temperature_2m":12.4,"relative_humidity_2m":34.6,"weather_code":2}}`))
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
