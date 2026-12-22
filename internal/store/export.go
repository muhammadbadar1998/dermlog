package store

import (
	"context"
	"encoding/csv"
	"io"
	"strconv"
	"strings"
)

// ExportPayload is the structured JSON export format for a user's complete data.
type ExportPayload struct {
	ExportedAt     string          `json:"exported_at"`
	User           UserMeta        `json:"user"`
	Switches       []Switch        `json:"switches"`
	RoutineChanges []RoutineChange `json:"routine_changes"`
	Entries        []Entry         `json:"entries"`
}

// UserMeta holds non-sensitive user metadata included in exports.
type UserMeta struct {
	Email string `json:"email"`
	Name  string `json:"name"`
}

// ExportJSON gathers all switches, routine changes, and entries for a user.
func (s *Store) ExportJSON(ctx context.Context, userID, email, name string) (*ExportPayload, error) {
	switches, err := s.ListSwitches(ctx, userID, true)
	if err != nil {
		return nil, err
	}
	entries, err := s.ListAllEntriesForUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	changes, err := s.ListRoutineChanges(ctx, userID)
	if err != nil {
		return nil, err
	}
	return &ExportPayload{
		ExportedAt:     nowUTC(),
		User:           UserMeta{Email: email, Name: name},
		Switches:       switches,
		RoutineChanges: changes,
		Entries:        entries,
	}, nil
}

// ExportCSV streams all entries for userID as UTF-8 CSV with dynamic switch columns.
func (s *Store) ExportCSV(ctx context.Context, userID string, w io.Writer) error {
	switches, err := s.ListSwitches(ctx, userID, true)
	if err != nil {
		return err
	}
	entries, err := s.ListAllEntriesForUser(ctx, userID)
	if err != nil {
		return err
	}

	cw := csv.NewWriter(w)
	header := []string{
		"id", "local_date", "logged_at", "skin_score", "itch_score", "redness_score", "dryness_score",
		"moisturizer_count", "moisturizer_notes", "sleep_hours", "sleep_quality", "mood",
		"medications", "substances", "body_areas", "notes", "source",
		"weather_temp_c", "weather_humidity", "weather_summary",
		"weather_aqi", "weather_pollen_level", "woke_up_itching",
		"resting_hr", "hrv_ms", "cycle_phase", "photo_count",
	}
	for _, sw := range switches {
		header = append(header, "switch:"+sw.Name)
	}
	if err := cw.Write(header); err != nil {
		return err
	}

	for _, e := range entries {
		row := []string{
			e.ID,
			e.LocalDate,
			e.LoggedAt,
			intPtrStr(e.SkinScore),
			intPtrStr(e.ItchScore),
			intPtrStr(e.RednessScore),
			intPtrStr(e.DrynessScore),
			strconv.Itoa(e.MoisturizerCount),
			e.MoisturizerNotes,
			floatPtrStr(e.SleepHours),
			intPtrStr(e.SleepQuality),
			e.Mood,
			strings.Join(e.Medications, "; "),
			strings.Join(e.Substances, "; "),
			strings.Join(e.BodyAreas, "; "),
			e.Notes,
			e.Source,
			floatPtrStr(e.WeatherTempC),
			intPtrStr(e.WeatherHumidity),
			e.WeatherSummary,
			intPtrStr(e.WeatherAQI),
			e.WeatherPollenLevel,
			boolPtrStr(e.WokeUpItching),
			intPtrStr(e.RestingHR),
			floatPtrStr(e.HRVMs),
			e.CyclePhase,
			strconv.Itoa(len(e.Photos)),
		}
		for _, sw := range switches {
			if st, ok := e.Switches[sw.ID]; ok {
				if st == 1 {
					row = append(row, "ON")
				} else {
					row = append(row, "OFF")
				}
			} else {
				row = append(row, "")
			}
		}
		if err := cw.Write(row); err != nil {
			return err
		}
	}

	cw.Flush()
	return cw.Error()
}

func intPtrStr(p *int) string {
	if p == nil {
		return ""
	}
	return strconv.Itoa(*p)
}

func floatPtrStr(p *float64) string {
	if p == nil {
		return ""
	}
	return strconv.FormatFloat(*p, 'f', -1, 64)
}

func boolPtrStr(p *bool) string {
	if p == nil {
		return ""
	}
	if *p {
		return "true"
	}
	return "false"
}
