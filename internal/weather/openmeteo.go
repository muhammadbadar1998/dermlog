package weather

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	DefaultForecastBase = "https://api.open-meteo.com/v1"
	DefaultGeoBase      = "https://geocoding-api.open-meteo.com/v1"
	DefaultReverseBase  = "https://api.bigdatacloud.net/data/reverse-geocode-client"
)

// Location represents a geocoded city returned by Open-Meteo.
type Location struct {
	Name      string  `json:"name"`
	Admin1    string  `json:"admin1,omitempty"`
	Country   string  `json:"country,omitempty"`
	Label     string  `json:"label"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

// Snapshot holds current weather conditions attached to a log entry.
type Snapshot struct {
	TempC    float64 `json:"temp_c"`
	Humidity int     `json:"humidity"`
	Summary  string  `json:"summary"`
}

// Client queries Open-Meteo (free, no API key required) for city search and weather,
// plus BigDataCloud's free client reverse-geocoding endpoint for browser geolocation.
type Client struct {
	forecastBase string
	geoBase      string
	reverseBase  string
	httpClient   *http.Client
}

// NewClient constructs a weather Client with a short 3-second timeout so
// logging never stalls if Open-Meteo is slow or unreachable.
func NewClient(forecastBase, geoBase string) *Client {
	forecastBase = strings.TrimRight(strings.TrimSpace(forecastBase), "/")
	if forecastBase == "" {
		forecastBase = DefaultForecastBase
	}
	geoBase = strings.TrimRight(strings.TrimSpace(geoBase), "/")
	if geoBase == "" {
		geoBase = DefaultGeoBase
	}
	return &Client{
		forecastBase: forecastBase,
		geoBase:      geoBase,
		reverseBase:  DefaultReverseBase,
		httpClient:   &http.Client{Timeout: 3 * time.Second},
	}
}

// SetReverseBase overrides the reverse-geocoding endpoint (useful in tests).
func (c *Client) SetReverseBase(base string) {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		c.reverseBase = DefaultReverseBase
		return
	}
	c.reverseBase = base
}

// SearchCities returns up to 5 city matches for query.
func (c *Client) SearchCities(ctx context.Context, query string) ([]Location, error) {
	query = strings.TrimSpace(query)
	if len(query) < 2 {
		return []Location{}, nil
	}
	u := fmt.Sprintf("%s/search?name=%s&count=5&language=en&format=json", c.geoBase, url.QueryEscape(query))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("geocoding api returned %d", resp.StatusCode)
	}

	var raw struct {
		Results []struct {
			Name      string  `json:"name"`
			Admin1    string  `json:"admin1"`
			Country   string  `json:"country"`
			Latitude  float64 `json:"latitude"`
			Longitude float64 `json:"longitude"`
		} `json:"results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, err
	}

	out := make([]Location, 0, len(raw.Results))
	for _, r := range raw.Results {
		parts := []string{r.Name}
		if r.Admin1 != "" && r.Admin1 != r.Name {
			parts = append(parts, r.Admin1)
		}
		if r.Country != "" {
			parts = append(parts, r.Country)
		}
		out = append(out, Location{
			Name:      r.Name,
			Admin1:    r.Admin1,
			Country:   r.Country,
			Label:     strings.Join(parts, ", "),
			Latitude:  r.Latitude,
			Longitude: r.Longitude,
		})
	}
	return out, nil
}

// FetchCurrent retrieves current temperature (°C), relative humidity (%), and summary.
func (c *Client) FetchCurrent(ctx context.Context, lat, lon float64) (*Snapshot, error) {
	u := fmt.Sprintf("%s/forecast?latitude=%.4f&longitude=%.4f&current=temperature_2m,relative_humidity_2m,weather_code&timezone=UTC",
		c.forecastBase, lat, lon)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("forecast api returned %d", resp.StatusCode)
	}

	var raw struct {
		Current struct {
			TempC    float64 `json:"temperature_2m"`
			Humidity float64 `json:"relative_humidity_2m"`
			Code     int     `json:"weather_code"`
		} `json:"current"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, err
	}

	hum := int(raw.Current.Humidity + 0.5)
	if hum < 0 {
		hum = 0
	} else if hum > 100 {
		hum = 100
	}
	return &Snapshot{
		TempC:    raw.Current.TempC,
		Humidity: hum,
		Summary:  wmoSummary(raw.Current.Code),
	}, nil
}

// ReverseGeocode turns approximate coordinates into a human-readable city/region label.
// On network/API errors or an empty label, it falls back to formatted coordinates.
func (c *Client) ReverseGeocode(ctx context.Context, lat, lon float64) (string, error) {
	fallback := fmt.Sprintf("%.2f, %.2f", lat, lon)
	base := c.reverseBase
	if base == "" {
		base = DefaultReverseBase
	}
	u := fmt.Sprintf("%s?latitude=%.4f&longitude=%.4f&localityLanguage=en", base, lat, lon)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return fallback, err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fallback, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fallback, fmt.Errorf("reverse geocode api returned %d", resp.StatusCode)
	}

	var raw struct {
		City                 string `json:"city"`
		Locality             string `json:"locality"`
		PrincipalSubdivision string `json:"principalSubdivision"`
		CountryName          string `json:"countryName"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return fallback, err
	}

	primary := strings.TrimSpace(raw.City)
	if primary == "" {
		primary = strings.TrimSpace(raw.Locality)
	}
	parts := make([]string, 0, 3)
	seen := make(map[string]bool, 3)
	for _, p := range []string{primary, strings.TrimSpace(raw.PrincipalSubdivision), strings.TrimSpace(raw.CountryName)} {
		if p == "" {
			continue
		}
		key := strings.ToLower(p)
		if seen[key] {
			continue
		}
		seen[key] = true
		parts = append(parts, p)
	}
	if len(parts) == 0 {
		return fallback, nil
	}
	return strings.Join(parts, ", "), nil
}

func wmoSummary(code int) string {
	switch {
	case code == 0:
		return "Clear"
	case code == 1 || code == 2:
		return "Partly cloudy"
	case code == 3:
		return "Cloudy"
	case code == 45 || code == 48:
		return "Fog"
	case code >= 51 && code <= 57:
		return "Drizzle"
	case code >= 61 && code <= 67:
		return "Rain"
	case code >= 71 && code <= 77:
		return "Snow"
	case code >= 80 && code <= 82:
		return "Showers"
	case code >= 85 && code <= 86:
		return "Snow showers"
	case code >= 95:
		return "Thunderstorm"
	default:
		return "Conditions logged"
	}
}
