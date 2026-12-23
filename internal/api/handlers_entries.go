package api

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"dermlog/internal/auth"
	"dermlog/internal/store"
)

func isCurrentLogDate(localDate string) bool {
	localDate = strings.TrimSpace(localDate)
	if localDate == "" {
		return true
	}
	dt, err := time.Parse("2006-01-02", localDate)
	if err != nil {
		return false
	}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	diffDays := dt.Sub(today).Hours() / 24
	return diffDays >= -1.0 && diffDays <= 1.0
}

func (s *Server) handleListEntries(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	q := r.URL.Query()

	var swState *int
	switch strings.ToLower(strings.TrimSpace(q.Get("switch_state"))) {
	case "1", "on":
		v := 1
		swState = &v
	case "0", "off":
		v := 0
		swState = &v
	}

	limit := 100
	if v := parseOptionalInt(q.Get("limit")); v != nil {
		limit = *v
	}
	offset := 0
	if v := parseOptionalInt(q.Get("offset")); v != nil {
		offset = *v
	}

	filter := store.EntryFilter{
		Query:        q.Get("q"),
		FromDate:     q.Get("from"),
		ToDate:       q.Get("to"),
		SwitchID:     strings.TrimSpace(q.Get("switch_id")),
		SwitchState:  swState,
		BodyArea:     q.Get("body_area"),
		MinSkinScore: parseOptionalInt(q.Get("min_skin")),
		MaxSkinScore: parseOptionalInt(q.Get("max_skin")),
		Source:       q.Get("source"),
		Limit:        limit,
		Offset:       offset,
	}

	entries, total, err := s.store.ListEntries(r.Context(), u.ID, filter)
	if err != nil {
		handleStoreErr(w, err, "list entries")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"entries": entries,
		"total":   total,
		"limit":   limit,
		"offset":  offset,
	})
}

func (s *Server) handleGetSuggestions(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	sug, err := s.store.GetSuggestions(r.Context(), u.ID)
	if err != nil {
		handleStoreErr(w, err, "get suggestions")
		return
	}
	writeJSON(w, http.StatusOK, sug)
}

func (s *Server) handleHideSuggestion(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	var body struct {
		Kind  string `json:"kind"`
		Value string `json:"value"`
	}
	if err := decodeJSON(w, r, 16<<10, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if err := s.store.HideSuggestion(r.Context(), u.ID, body.Kind, body.Value); err != nil {
		handleStoreErr(w, err, "hide suggestion")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleUnhideSuggestion(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	var body struct {
		All   bool   `json:"all"`
		Kind  string `json:"kind"`
		Value string `json:"value"`
	}
	if err := decodeJSON(w, r, 16<<10, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if body.All {
		if err := s.store.ClearHiddenSuggestions(r.Context(), u.ID); err != nil {
			handleStoreErr(w, err, "clear hidden suggestions")
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	if err := s.store.UnhideSuggestion(r.Context(), u.ID, body.Kind, body.Value); err != nil {
		handleStoreErr(w, err, "unhide suggestion")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleGetEntry(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	entryID := r.PathValue("id")
	entry, err := s.store.GetEntry(r.Context(), u.ID, entryID)
	if err != nil {
		handleStoreErr(w, err, "get entry")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entry": entry})
}

func (s *Server) handleGetSummary(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	days := 14
	if v := parseOptionalInt(r.URL.Query().Get("days")); v != nil {
		days = *v
	}
	sum, err := s.store.GetPeriodSummary(r.Context(), u.ID, days)
	if err != nil {
		handleStoreErr(w, err, "get period summary")
		return
	}
	writeJSON(w, http.StatusOK, sum)
}

func (s *Server) handleGetCalendar(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	month := strings.TrimSpace(r.URL.Query().Get("month"))
	cal, err := s.store.GetCalendarMonth(r.Context(), u.ID, month)
	if err != nil {
		handleStoreErr(w, err, "get calendar month")
		return
	}
	writeJSON(w, http.StatusOK, cal)
}

func (s *Server) handleCreateEntry(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	var in store.EntryInput
	if err := decodeJSON(w, r, 1<<20, &in); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	// Auto-tag local weather, humidity, AQI & pollen only for current dates (not historical backfills).
	if s.weather != nil && isCurrentLogDate(in.LocalDate) && in.WeatherTempC == nil && in.WeatherHumidity == nil && u.WeatherLat != nil && u.WeatherLon != nil {
		if snap, err := s.weather.FetchCurrent(r.Context(), *u.WeatherLat, *u.WeatherLon); err == nil && snap != nil {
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
		} else if err != nil {
			slog.Warn("weather fetch skipped", "user_id", u.ID, "err", err)
		}
	}
	entry, err := s.store.CreateEntry(r.Context(), u.ID, in)
	if err != nil {
		handleStoreErr(w, err, "create entry")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"entry": entry})
}

func (s *Server) handleUpdateEntry(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	entryID := r.PathValue("id")
	var in store.EntryInput
	if err := decodeJSON(w, r, 1<<20, &in); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	entry, err := s.store.UpdateEntry(r.Context(), u.ID, entryID, in)
	if err != nil {
		handleStoreErr(w, err, "update entry")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entry": entry})
}

func (s *Server) handleDeleteEntry(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	entryID := r.PathValue("id")
	paths, err := s.store.DeleteEntry(r.Context(), u.ID, entryID)
	if err != nil {
		handleStoreErr(w, err, "delete entry")
		return
	}
	for _, p := range paths {
		if rmErr := s.photos.Delete(p); rmErr != nil {
			slog.Warn("delete entry photo file", "path", p, "err", rmErr)
		}
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleIncrementMoisturizer(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	entryID := r.PathValue("id")
	var body struct {
		Delta int `json:"delta"`
	}
	if r.Body != nil {
		if err := decodeJSON(w, r, 4<<10, &body); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "Invalid JSON payload")
			return
		}
	}
	if body.Delta == 0 {
		body.Delta = 1
	}
	entry, err := s.store.IncrementEntryMoisturizer(r.Context(), u.ID, entryID, body.Delta)
	if err != nil {
		handleStoreErr(w, err, "increment entry moisturizer")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entry": entry})
}

func (s *Server) handleSetEntrySwitch(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	entryID := r.PathValue("id")
	switchID := r.PathValue("switchId")
	var body struct {
		State *int `json:"state"` // 1, 0, or null
	}
	if err := decodeJSON(w, r, 64<<10, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if err := s.store.SetEntrySwitch(r.Context(), u.ID, entryID, switchID, body.State); err != nil {
		handleStoreErr(w, err, "set entry switch")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "state": body.State})
}
