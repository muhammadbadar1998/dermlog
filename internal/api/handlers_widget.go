package api

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"time"

	"dermlog/internal/auth"
	"dermlog/internal/store"
)

func widgetLocalDate(raw string) string {
	raw = strings.TrimSpace(raw)
	if len(raw) == 10 {
		if _, err := time.Parse("2006-01-02", raw); err == nil {
			return raw
		}
	}
	return time.Now().UTC().Format("2006-01-02")
}

func widgetSkinLabel(score *int) string {
	if score == nil {
		return ""
	}
	switch {
	case *score <= 1:
		return "Clear"
	case *score <= 3:
		return "Mild"
	case *score <= 6:
		return "Moderate"
	case *score <= 8:
		return "Flare"
	default:
		return "Severe Flare"
	}
}

func widgetWeatherFlag(humidity, aqi *int, pollenLevel string) string {
	if humidity != nil && *humidity < 35 {
		return "Dry air"
	}
	if aqi != nil && *aqi > 100 {
		return "Poor AQI"
	}
	if pollenLevel != "" {
		low := strings.ToLower(pollenLevel)
		if low == "high" || low == "very high" {
			return pollenLevel + " pollen"
		}
	}
	if humidity != nil && *humidity >= 80 {
		return "Humid"
	}
	return ""
}

func (s *Server) widgetAppURL(r *http.Request) string {
	if s.cfg != nil && strings.TrimSpace(s.cfg.BaseURL) != "" {
		return strings.TrimRight(s.cfg.BaseURL, "/")
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func (s *Server) attachLiveWeather(r *http.Request, u *store.User, in *store.EntryInput, localDate string) {
	if s.weather == nil || !isCurrentLogDate(localDate) || in.WeatherTempC != nil || in.WeatherHumidity != nil || u.WeatherLat == nil || u.WeatherLon == nil {
		return
	}
	snap, err := s.weather.FetchCurrent(r.Context(), *u.WeatherLat, *u.WeatherLon)
	if err != nil {
		slog.Warn("widget weather fetch skipped", "user_id", u.ID, "err", err)
		return
	}
	if snap == nil {
		return
	}
	t := snap.TempC
	h := snap.Humidity
	in.WeatherTempC = &t
	in.WeatherHumidity = &h
	in.WeatherSummary = snap.Summary
	if snap.AQI != nil {
		aqi := *snap.AQI
		in.WeatherAQI = &aqi
	}
	in.WeatherPollenLevel = snap.PollenLevel
	if snap.PollenMax != nil {
		pm := *snap.PollenMax
		in.WeatherPollenMax = &pm
	}
}

func (s *Server) handleWidgetToday(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	date := widgetLocalDate(r.URL.Query().Get("local_date"))

	entries, _, err := s.store.ListEntries(r.Context(), u.ID, store.EntryFilter{
		FromDate: date,
		ToDate:   date,
		Limit:    20,
	})
	if err != nil {
		handleStoreErr(w, err, "widget list today entries")
		return
	}
	sum14, err := s.store.GetPeriodSummary(r.Context(), u.ID, 14)
	if err != nil {
		handleStoreErr(w, err, "widget period summary")
		return
	}

	var skinScore, itchScore *int
	var latestID, latestLoggedAt string
	moistCount := 0
	wokeUpItching := false

	for i, e := range entries {
		if i == 0 {
			latestID = e.ID
			latestLoggedAt = e.LoggedAt
		}
		if skinScore == nil && e.SkinScore != nil {
			v := *e.SkinScore
			skinScore = &v
		}
		if itchScore == nil && e.ItchScore != nil {
			v := *e.ItchScore
			itchScore = &v
		}
		moistCount += e.MoisturizerCount
		if e.WokeUpItching != nil && *e.WokeUpItching {
			wokeUpItching = true
		}
	}

	resp := map[string]any{
		"date":              date,
		"logged_today":      len(entries) > 0,
		"today_entry_id":    latestID,
		"today_entry_count": len(entries),
		"skin_score":        skinScore,
		"skin_label":        widgetSkinLabel(skinScore),
		"itch_score":        itchScore,
		"moisturizer_count": moistCount,
		"woke_up_itching":   wokeUpItching,
		"latest_logged_at":  latestLoggedAt,
		"avg_skin_14d":      sum14.AvgSkinScore,
		"logged_days_14d":   sum14.LoggedDays,
		"weather_city":      u.WeatherCity,
		"app_url":           s.widgetAppURL(r),
	}

	var weatherFlag string
	var humidityPtr *int
	if s.weather != nil && u.WeatherLat != nil && u.WeatherLon != nil {
		if snap, err := s.weather.FetchCurrent(r.Context(), *u.WeatherLat, *u.WeatherLon); err == nil && snap != nil {
			tempRounded := int(math.Round(snap.TempC))
			h := snap.Humidity
			humidityPtr = &h
			weatherFlag = widgetWeatherFlag(&h, snap.AQI, snap.PollenLevel)
			resp["weather_temp_c"] = tempRounded
			resp["weather_humidity"] = h
			resp["weather_summary"] = snap.Summary
			resp["weather_aqi"] = snap.AQI
			resp["weather_pollen_level"] = snap.PollenLevel
			resp["weather_flag"] = weatherFlag
		}
	}

	parts := make([]string, 0, 4)
	if len(entries) == 0 {
		parts = append(parts, "Not logged yet today")
		if humidityPtr != nil {
			parts = append(parts, fmt.Sprintf("%d%% RH", *humidityPtr))
		}
	} else {
		if skinScore != nil {
			parts = append(parts, fmt.Sprintf("Skin %d/10", *skinScore))
		}
		if moistCount > 0 {
			parts = append(parts, fmt.Sprintf("Moist %d×", moistCount))
		}
		if len(parts) == 0 {
			parts = append(parts, "Logged today")
		}
	}
	if weatherFlag != "" {
		parts = append(parts, weatherFlag)
	}
	resp["status_line"] = strings.Join(parts, " · ")

	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleWidgetQuick(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	var body struct {
		Action           string `json:"action"`
		Delta            int    `json:"delta"`
		LocalDate        string `json:"local_date"`
		SkinScore        *int   `json:"skin_score"`
		ItchScore        *int   `json:"itch_score"`
		WokeUpItching    *bool  `json:"woke_up_itching"`
		MoisturizerCount int    `json:"moisturizer_count"`
		Notes            string `json:"notes"`
	}
	if r.Body != nil {
		if err := decodeJSON(w, r, 64<<10, &body); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "Invalid JSON payload")
			return
		}
	}

	date := widgetLocalDate(body.LocalDate)
	action := strings.ToLower(strings.TrimSpace(body.Action))

	switch action {
	case "moisturize":
		delta := body.Delta
		if delta == 0 {
			delta = 1
		}
		if delta < -1 || delta > 1 {
			writeError(w, http.StatusBadRequest, "delta must be -1 or 1")
			return
		}
		existing, _, err := s.store.ListEntries(r.Context(), u.ID, store.EntryFilter{
			FromDate: date,
			ToDate:   date,
			Limit:    1,
		})
		if err != nil {
			handleStoreErr(w, err, "widget find today entry")
			return
		}
		if len(existing) > 0 {
			updated, err := s.store.IncrementEntryMoisturizer(r.Context(), u.ID, existing[0].ID, delta)
			if err != nil {
				handleStoreErr(w, err, "widget increment moisturizer")
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":                true,
				"action":            "moisturize",
				"moisturizer_count": updated.MoisturizerCount,
				"message":           fmt.Sprintf("Moisturized %d× today", updated.MoisturizerCount),
				"entry":             updated,
			})
			return
		}
		if delta < 0 {
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":                true,
				"action":            "moisturize",
				"moisturizer_count": 0,
				"message":           "Moisturized 0× today",
			})
			return
		}
		in := store.EntryInput{
			LocalDate:        date,
			MoisturizerCount: 1,
			Source:           "manual",
		}
		s.attachLiveWeather(r, u, &in, date)
		created, err := s.store.CreateEntry(r.Context(), u.ID, in)
		if err != nil {
			handleStoreErr(w, err, "widget create moisturizer entry")
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{
			"ok":                true,
			"action":            "moisturize",
			"moisturizer_count": created.MoisturizerCount,
			"message":           fmt.Sprintf("Moisturized %d× today", created.MoisturizerCount),
			"entry":             created,
		})

	case "calm_day":
		latest, _, err := s.store.ListEntries(r.Context(), u.ID, store.EntryFilter{Limit: 1})
		if err != nil {
			handleStoreErr(w, err, "widget fetch latest entry")
			return
		}
		skin := 2
		itch := 1
		in := store.EntryInput{
			LocalDate:        date,
			Notes:            "Calm day, same routine as usual.",
			SkinScore:        &skin,
			ItchScore:        &itch,
			MoisturizerCount: 2,
			Source:           "manual",
		}
		if len(latest) > 0 {
			if latest[0].MoisturizerCount > 0 {
				in.MoisturizerCount = latest[0].MoisturizerCount
			}
			in.MoisturizerNotes = latest[0].MoisturizerNotes
			in.Medications = latest[0].Medications
			in.Switches = latest[0].Switches
		}
		s.attachLiveWeather(r, u, &in, date)
		created, err := s.store.CreateEntry(r.Context(), u.ID, in)
		if err != nil {
			handleStoreErr(w, err, "widget create calm day entry")
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{
			"ok":      true,
			"action":  "calm_day",
			"message": "Logged calm day!",
			"entry":   created,
		})

	case "skin", "log", "":
		if body.SkinScore == nil && body.ItchScore == nil && body.WokeUpItching == nil &&
			body.MoisturizerCount <= 0 && strings.TrimSpace(body.Notes) == "" {
			writeError(w, http.StatusBadRequest, "Provide at least one field (skin_score, itch_score, woke_up_itching, moisturizer_count, or notes)")
			return
		}
		in := store.EntryInput{
			LocalDate:        date,
			SkinScore:        body.SkinScore,
			ItchScore:        body.ItchScore,
			WokeUpItching:    body.WokeUpItching,
			MoisturizerCount: body.MoisturizerCount,
			Notes:            body.Notes,
			Source:           "manual",
		}
		s.attachLiveWeather(r, u, &in, date)
		created, err := s.store.CreateEntry(r.Context(), u.ID, in)
		if err != nil {
			handleStoreErr(w, err, "widget create log entry")
			return
		}
		msg := "Entry saved"
		if created.SkinScore != nil {
			msg = fmt.Sprintf("Logged skin %d/10", *created.SkinScore)
		}
		writeJSON(w, http.StatusCreated, map[string]any{
			"ok":      true,
			"action":  "log",
			"message": msg,
			"entry":   created,
		})

	default:
		writeError(w, http.StatusBadRequest, "Unsupported action (use moisturize, calm_day, skin, or log)")
	}
}
