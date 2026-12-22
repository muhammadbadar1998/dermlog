package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"dermlog/internal/store"
)

func toolDefinitions() []map[string]any {
	return []map[string]any{
		{
			"name":        "get_user_context",
			"description": "Fetch the user's active custom switches, quick-pick suggestions (body areas, medications, substances, moisturizer notes), and 5 most recent journal entries.",
			"inputSchema": map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
		{
			"name":        "log_eczema_entry",
			"description": "Create a new eczema journal entry on the user's behalf. Automatically tagged as 'Agent Filled' (source='agent'). Custom switches may be passed by switch ID or case-insensitive name.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"local_date":        map[string]any{"type": "string", "description": "YYYY-MM-DD local date (defaults to today UTC if omitted)."},
					"logged_at":         map[string]any{"type": "string", "description": "RFC3339 timestamp (defaults to now UTC if omitted)."},
					"notes":             map[string]any{"type": "string", "description": "Free-text journal summary."},
					"skin_score":        map[string]any{"type": "integer", "minimum": 1, "maximum": 10, "description": "Overall skin severity score: 1=clear/perfect, 10=severe flare."},
					"itch_score":        map[string]any{"type": "integer", "minimum": 0, "maximum": 10},
					"redness_score":     map[string]any{"type": "integer", "minimum": 0, "maximum": 10},
					"dryness_score":     map[string]any{"type": "integer", "minimum": 0, "maximum": 10},
					"moisturizer_count": map[string]any{"type": "integer", "minimum": 0},
					"moisturizer_notes": map[string]any{"type": "string"},
					"sleep_hours":       map[string]any{"type": "number", "minimum": 0, "maximum": 24},
					"sleep_quality":     map[string]any{"type": "integer", "minimum": 1, "maximum": 5},
					"woke_up_itching":   map[string]any{"type": "boolean", "description": "Optional: true if nighttime itch woke the user up."},
					"resting_hr":        map[string]any{"type": "integer", "minimum": 25, "maximum": 240},
					"hrv_ms":            map[string]any{"type": "number", "minimum": 0, "maximum": 500},
					"cycle_phase":       map[string]any{"type": "string", "description": "Optional menstrual cycle phase (e.g. Period, Follicular, Ovulation, Luteal)."},
					"mood":              map[string]any{"type": "string", "description": "Optional feelings — supports multiple comma-separated values (e.g. \"Tired, Stressed\")."},
					"medications":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"substances":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"body_areas":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"switches": map[string]any{
						"type":                 "object",
						"description":          "Map of switch ID or switch name to 1 (ON) or 0 (OFF).",
						"additionalProperties": map[string]any{"type": "integer"},
					},
				},
			},
		},
		{
			"name":        "update_eczema_entry",
			"description": "Update an existing journal entry by ID (merges only the fields you provide and preserves existing photos and unset fields).",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"entry_id"},
				"properties": map[string]any{
					"entry_id":          map[string]any{"type": "string"},
					"notes":             map[string]any{"type": "string"},
					"skin_score":        map[string]any{"type": "integer", "minimum": 1, "maximum": 10, "description": "Overall skin severity score: 1=clear/perfect, 10=severe flare."},
					"itch_score":        map[string]any{"type": "integer", "minimum": 0, "maximum": 10},
					"redness_score":     map[string]any{"type": "integer", "minimum": 0, "maximum": 10},
					"dryness_score":     map[string]any{"type": "integer", "minimum": 0, "maximum": 10},
					"moisturizer_count": map[string]any{"type": "integer", "minimum": 0},
					"moisturizer_notes": map[string]any{"type": "string"},
					"sleep_hours":       map[string]any{"type": "number", "minimum": 0, "maximum": 24},
					"sleep_quality":     map[string]any{"type": "integer", "minimum": 1, "maximum": 5},
					"woke_up_itching":   map[string]any{"type": "boolean", "description": "Optional: true if nighttime itch woke the user up."},
					"resting_hr":        map[string]any{"type": "integer", "minimum": 25, "maximum": 240},
					"hrv_ms":            map[string]any{"type": "number", "minimum": 0, "maximum": 500},
					"cycle_phase":       map[string]any{"type": "string"},
					"mood":              map[string]any{"type": "string", "description": "Optional feelings — supports multiple comma-separated values (e.g. \"Tired, Stressed\")."},
					"medications":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"substances":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"body_areas":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"switches": map[string]any{
						"type":                 "object",
						"description":          "Switch ID or name -> 1 (ON) or 0 (OFF) to merge onto the entry.",
						"additionalProperties": map[string]any{"type": "integer"},
					},
				},
			},
		},
		{
			"name":        "list_eczema_entries",
			"description": "Search and list the user's past eczema log entries.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query":     map[string]any{"type": "string"},
					"from_date": map[string]any{"type": "string", "description": "YYYY-MM-DD"},
					"to_date":   map[string]any{"type": "string", "description": "YYYY-MM-DD"},
					"body_area": map[string]any{"type": "string"},
					"source":    map[string]any{"type": "string", "enum": []string{"manual", "agent"}},
					"limit":     map[string]any{"type": "integer", "minimum": 1, "maximum": 100},
				},
			},
		},
		{
			"name":        "create_custom_switch",
			"description": "Create a new custom situation switch/toggle for the user (e.g., Dairy, Cold Shower, Alcohol).",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"name"},
				"properties": map[string]any{
					"name":        map[string]any{"type": "string"},
					"category":    map[string]any{"type": "string"},
					"description": map[string]any{"type": "string"},
					"color":       map[string]any{"type": "string"},
					"keywords":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				},
			},
		},
		{
			"name":        "analyze_skin_situation",
			"description": "Compare skin outcomes on days matching custom switches and filters against baseline days, with optional lag_days (0=same day, 1=next day, 2=+2 days).",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"switch_filters": map[string]any{
						"type":                 "object",
						"description":          "Map of switch ID or name to 'on' or 'off'.",
						"additionalProperties": map[string]any{"type": "string"},
					},
					"include_keyword_matches": map[string]any{"type": "boolean"},
					"lag_days":                map[string]any{"type": "integer", "minimum": 0, "maximum": 3},
					"min_moisturizer":         map[string]any{"type": "integer"},
					"max_moisturizer":         map[string]any{"type": "integer"},
					"min_sleep":               map[string]any{"type": "number"},
					"max_sleep":               map[string]any{"type": "number"},
					"max_humidity":            map[string]any{"type": "integer", "description": "Match dry-air days at or below this relative humidity %."},
					"medication":              map[string]any{"type": "string"},
					"substance":               map[string]any{"type": "string"},
					"body_area":               map[string]any{"type": "string"},
					"keyword":                 map[string]any{"type": "string"},
					"from_date":               map[string]any{"type": "string"},
					"to_date":                 map[string]any{"type": "string"},
				},
			},
		},
		{
			"name":        "get_switch_impact_ranking",
			"description": "Rank all of the user's custom switches by their observed skin-score correlation.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"lag_days":                map[string]any{"type": "integer", "minimum": 0, "maximum": 3},
					"days":                    map[string]any{"type": "integer", "minimum": 0, "maximum": 3650},
					"include_keyword_matches": map[string]any{"type": "boolean"},
				},
			},
		},
	}
}

func (s *Server) callTool(ctx context.Context, user *store.User, name string, rawArgs json.RawMessage) (string, bool) {
	if len(rawArgs) == 0 {
		rawArgs = json.RawMessage("{}")
	}

	switch name {
	case "get_user_context":
		switches, err := s.store.ListSwitches(ctx, user.ID, false)
		if err != nil {
			return err.Error(), true
		}
		sug, err := s.store.GetSuggestions(ctx, user.ID)
		if err != nil {
			return err.Error(), true
		}
		recent, _, err := s.store.ListEntries(ctx, user.ID, store.EntryFilter{Limit: 5})
		if err != nil {
			return err.Error(), true
		}
		summary14d, _ := s.store.GetPeriodSummary(ctx, user.ID, 14)
		changes, _ := s.store.ListRoutineChanges(ctx, user.ID)
		return mustJSON(map[string]any{
			"today_utc":       time.Now().UTC().Format("2006-01-02"),
			"weather_city":    user.WeatherCity,
			"switches":        switches,
			"suggestions":     sug,
			"recent_entries":  recent,
			"summary_14d":     summary14d,
			"routine_changes": changes,
		}), false

	case "log_eczema_entry":
		var in store.EntryInput
		if err := json.Unmarshal(rawArgs, &in); err != nil {
			return "Invalid arguments: " + err.Error(), true
		}
		switches, err := s.store.ListSwitches(ctx, user.ID, true)
		if err != nil {
			return err.Error(), true
		}
		if s.weather != nil && isCurrentLogDate(in.LocalDate) && in.WeatherTempC == nil && in.WeatherHumidity == nil && user.WeatherLat != nil && user.WeatherLon != nil {
			if snap, err := s.weather.FetchCurrent(ctx, *user.WeatherLat, *user.WeatherLon); err == nil && snap != nil {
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
		}
		in.Switches = resolveSwitchStates(in.Switches, switches)
		in.Source = "agent"

		entry, err := s.store.CreateEntry(ctx, user.ID, in)
		if err != nil {
			return "Failed to save entry: " + err.Error(), true
		}
		return mustJSON(map[string]any{
			"saved":  true,
			"tagged": "Agent Filled",
			"entry":  entry,
		}), false

	case "update_eczema_entry":
		var patch struct {
			EntryID          string         `json:"entry_id"`
			Notes            *string        `json:"notes"`
			SkinScore        *int           `json:"skin_score"`
			ItchScore        *int           `json:"itch_score"`
			RednessScore     *int           `json:"redness_score"`
			DrynessScore     *int           `json:"dryness_score"`
			MoisturizerCount *int           `json:"moisturizer_count"`
			MoisturizerNotes *string        `json:"moisturizer_notes"`
			SleepHours       *float64       `json:"sleep_hours"`
			SleepQuality     *int           `json:"sleep_quality"`
			WokeUpItching    *bool          `json:"woke_up_itching"`
			RestingHR        *int           `json:"resting_hr"`
			HRVMs            *float64       `json:"hrv_ms"`
			CyclePhase       *string        `json:"cycle_phase"`
			Mood             *string        `json:"mood"`
			Medications      []string       `json:"medications"`
			Substances       []string       `json:"substances"`
			BodyAreas        []string       `json:"body_areas"`
			Switches         map[string]int `json:"switches"`
		}
		if err := json.Unmarshal(rawArgs, &patch); err != nil || strings.TrimSpace(patch.EntryID) == "" {
			return "entry_id is required and arguments must be valid JSON", true
		}
		existing, err := s.store.GetEntry(ctx, user.ID, patch.EntryID)
		if err != nil {
			return "Entry not found: " + err.Error(), true
		}
		switches, err := s.store.ListSwitches(ctx, user.ID, true)
		if err != nil {
			return err.Error(), true
		}

		merged := store.EntryInput{
			LoggedAt:         existing.LoggedAt,
			LocalDate:        existing.LocalDate,
			Notes:            existing.Notes,
			SkinScore:        existing.SkinScore,
			ItchScore:        existing.ItchScore,
			RednessScore:     existing.RednessScore,
			DrynessScore:     existing.DrynessScore,
			MoisturizerCount: existing.MoisturizerCount,
			MoisturizerNotes: existing.MoisturizerNotes,
			SleepHours:       existing.SleepHours,
			SleepQuality:     existing.SleepQuality,
			WokeUpItching:    existing.WokeUpItching,
			RestingHR:        existing.RestingHR,
			HRVMs:            existing.HRVMs,
			CyclePhase:       existing.CyclePhase,
			Mood:             existing.Mood,
			Medications:      existing.Medications,
			Substances:       existing.Substances,
			BodyAreas:        existing.BodyAreas,
			Switches:         existing.Switches,
			Source:           existing.Source,
		}
		if patch.Notes != nil {
			merged.Notes = *patch.Notes
		}
		if patch.SkinScore != nil {
			merged.SkinScore = patch.SkinScore
		}
		if patch.ItchScore != nil {
			merged.ItchScore = patch.ItchScore
		}
		if patch.RednessScore != nil {
			merged.RednessScore = patch.RednessScore
		}
		if patch.DrynessScore != nil {
			merged.DrynessScore = patch.DrynessScore
		}
		if patch.MoisturizerCount != nil {
			merged.MoisturizerCount = *patch.MoisturizerCount
		}
		if patch.MoisturizerNotes != nil {
			merged.MoisturizerNotes = *patch.MoisturizerNotes
		}
		if patch.SleepHours != nil {
			merged.SleepHours = patch.SleepHours
		}
		if patch.SleepQuality != nil {
			merged.SleepQuality = patch.SleepQuality
		}
		if patch.WokeUpItching != nil {
			merged.WokeUpItching = patch.WokeUpItching
		}
		if patch.RestingHR != nil {
			merged.RestingHR = patch.RestingHR
		}
		if patch.HRVMs != nil {
			merged.HRVMs = patch.HRVMs
		}
		if patch.CyclePhase != nil {
			merged.CyclePhase = *patch.CyclePhase
		}
		if patch.Mood != nil {
			merged.Mood = *patch.Mood
		}
		if patch.Medications != nil {
			merged.Medications = patch.Medications
		}
		if patch.Substances != nil {
			merged.Substances = patch.Substances
		}
		if patch.BodyAreas != nil {
			merged.BodyAreas = patch.BodyAreas
		}
		if patch.Switches != nil {
			resolved := resolveSwitchStates(patch.Switches, switches)
			if merged.Switches == nil {
				merged.Switches = make(map[string]int)
			}
			for id, st := range resolved {
				merged.Switches[id] = st
			}
		}

		updated, err := s.store.UpdateEntry(ctx, user.ID, existing.ID, merged)
		if err != nil {
			return "Failed to update entry: " + err.Error(), true
		}
		return mustJSON(map[string]any{"updated": true, "entry": updated}), false

	case "list_eczema_entries":
		var args struct {
			Query    string `json:"query"`
			FromDate string `json:"from_date"`
			ToDate   string `json:"to_date"`
			BodyArea string `json:"body_area"`
			Source   string `json:"source"`
			Limit    int    `json:"limit"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return "Invalid arguments: " + err.Error(), true
		}
		if args.Limit <= 0 {
			args.Limit = 25
		}
		entries, total, err := s.store.ListEntries(ctx, user.ID, store.EntryFilter{
			Query:    args.Query,
			FromDate: args.FromDate,
			ToDate:   args.ToDate,
			BodyArea: args.BodyArea,
			Source:   args.Source,
			Limit:    args.Limit,
		})
		if err != nil {
			return err.Error(), true
		}
		return mustJSON(map[string]any{"total": total, "entries": entries}), false

	case "create_custom_switch":
		var in store.SwitchInput
		if err := json.Unmarshal(rawArgs, &in); err != nil {
			return "Invalid arguments: " + err.Error(), true
		}
		sw, err := s.store.CreateSwitch(ctx, user.ID, in)
		if err != nil {
			return "Failed to create switch: " + err.Error(), true
		}
		return mustJSON(map[string]any{"created": true, "switch": sw}), false

	case "analyze_skin_situation":
		var req store.AnalyzeRequest
		if err := json.Unmarshal(rawArgs, &req); err != nil {
			return "Invalid arguments: " + err.Error(), true
		}
		switches, err := s.store.ListSwitches(ctx, user.ID, true)
		if err != nil {
			return err.Error(), true
		}
		req.SwitchFilters = resolveSwitchFilters(req.SwitchFilters, switches)
		res, err := s.store.AnalyzeSituation(ctx, user.ID, req)
		if err != nil {
			return err.Error(), true
		}
		return mustJSON(res), false

	case "get_switch_impact_ranking":
		var args struct {
			LagDays               int  `json:"lag_days"`
			Days                  int  `json:"days"`
			IncludeKeywordMatches bool `json:"include_keyword_matches"`
		}
		_ = json.Unmarshal(rawArgs, &args)
		ranking, err := s.store.RankSwitches(ctx, user.ID, args.LagDays, args.Days, args.IncludeKeywordMatches)
		if err != nil {
			return err.Error(), true
		}
		return mustJSON(map[string]any{"ranking": ranking}), false

	default:
		return fmt.Sprintf("Unknown tool: %s", name), true
	}
}

func resolveSwitchStates(in map[string]int, userSwitches []store.Switch) map[string]int {
	if len(in) == 0 {
		return nil
	}
	byID, byName := switchLookup(userSwitches)
	out := make(map[string]int, len(in))
	for k, v := range in {
		if v != 0 && v != 1 {
			continue
		}
		if id, ok := byID[k]; ok {
			out[id] = v
		} else if id, ok := byName[strings.ToLower(strings.TrimSpace(k))]; ok {
			out[id] = v
		}
	}
	return out
}

func resolveSwitchFilters(in map[string]string, userSwitches []store.Switch) map[string]string {
	if len(in) == 0 {
		return nil
	}
	byID, byName := switchLookup(userSwitches)
	out := make(map[string]string, len(in))
	for k, v := range in {
		mode := strings.ToLower(strings.TrimSpace(v))
		if mode != "on" && mode != "off" {
			continue
		}
		if id, ok := byID[k]; ok {
			out[id] = mode
		} else if id, ok := byName[strings.ToLower(strings.TrimSpace(k))]; ok {
			out[id] = mode
		}
	}
	return out
}

func switchLookup(switches []store.Switch) (map[string]string, map[string]string) {
	byID := make(map[string]string, len(switches))
	byName := make(map[string]string, len(switches))
	for _, sw := range switches {
		byID[sw.ID] = sw.ID
		byName[strings.ToLower(strings.TrimSpace(sw.Name))] = sw.ID
	}
	return byID, byName
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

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
