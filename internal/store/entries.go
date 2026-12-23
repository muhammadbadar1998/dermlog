package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Photo represents metadata for an uploaded photo attached to an entry.
type Photo struct {
	ID         string `json:"id"`
	EntryID    string `json:"entry_id"`
	UserID     string `json:"-"`
	Filename   string `json:"filename"`
	StoredPath string `json:"-"`
	MimeType   string `json:"mime_type"`
	SizeBytes  int64  `json:"size_bytes"`
	Caption    string `json:"caption"`
	BodyArea   string `json:"body_area"`
	CreatedAt  string `json:"created_at"`
	URL        string `json:"url"`
}

// Entry represents a single timestamped eczema journal log entry.
type Entry struct {
	ID               string         `json:"id"`
	UserID           string         `json:"-"`
	LoggedAt         string         `json:"logged_at"`
	LocalDate        string         `json:"local_date"`
	Notes            string         `json:"notes"`
	SkinScore        *int           `json:"skin_score"`
	ItchScore        *int           `json:"itch_score"`
	RednessScore     *int           `json:"redness_score"`
	DrynessScore     *int           `json:"dryness_score"`
	MoisturizerCount int            `json:"moisturizer_count"`
	MoisturizerNotes string         `json:"moisturizer_notes"`
	SleepHours       *float64       `json:"sleep_hours"`
	SleepQuality     *int           `json:"sleep_quality"`
	Mood             string         `json:"mood"`
	Medications      []string       `json:"medications"`
	Substances       []string       `json:"substances"`
	BodyAreas        []string       `json:"body_areas"`
	Switches         map[string]int `json:"switches"` // switch_id -> 0|1
	Photos           []Photo        `json:"photos"`
	Source           string         `json:"source"`
	WeatherTempC       *float64       `json:"weather_temp_c"`
	WeatherHumidity    *int           `json:"weather_humidity"`
	WeatherSummary     string         `json:"weather_summary"`
	WeatherAQI         *int           `json:"weather_aqi"`
	WeatherPollenLevel string         `json:"weather_pollen_level"`
	WeatherPollenMax   *float64       `json:"weather_pollen_max"`
	WokeUpItching      *bool          `json:"woke_up_itching"`
	RestingHR          *int           `json:"resting_hr"`
	HRVMs              *float64       `json:"hrv_ms"`
	CyclePhase         string         `json:"cycle_phase"`
	CreatedAt          string         `json:"created_at"`
	UpdatedAt          string         `json:"updated_at"`
}

// EntryInput holds fields for creating or updating an entry.
type EntryInput struct {
	LoggedAt           string         `json:"logged_at"`
	LocalDate          string         `json:"local_date"`
	Notes              string         `json:"notes"`
	SkinScore          *int           `json:"skin_score"`
	ItchScore          *int           `json:"itch_score"`
	RednessScore       *int           `json:"redness_score"`
	DrynessScore       *int           `json:"dryness_score"`
	MoisturizerCount   int            `json:"moisturizer_count"`
	MoisturizerNotes   string         `json:"moisturizer_notes"`
	SleepHours         *float64       `json:"sleep_hours"`
	SleepQuality       *int           `json:"sleep_quality"`
	Mood               string         `json:"mood"`
	Medications        []string       `json:"medications"`
	Substances         []string       `json:"substances"`
	BodyAreas          []string       `json:"body_areas"`
	Switches           map[string]int `json:"switches"`
	Source             string         `json:"source"`
	WeatherTempC       *float64       `json:"weather_temp_c"`
	WeatherHumidity    *int           `json:"weather_humidity"`
	WeatherSummary     string         `json:"weather_summary"`
	WeatherAQI         *int           `json:"weather_aqi"`
	WeatherPollenLevel string         `json:"weather_pollen_level"`
	WeatherPollenMax   *float64       `json:"weather_pollen_max"`
	WokeUpItching      *bool          `json:"woke_up_itching"`
	RestingHR          *int           `json:"resting_hr"`
	HRVMs              *float64       `json:"hrv_ms"`
	CyclePhase         string         `json:"cycle_phase"`
}

// EntryFilter controls listing/searching entries.
type EntryFilter struct {
	Query        string
	FromDate     string
	ToDate       string
	SwitchID     string
	SwitchState  *int // 0 or 1
	BodyArea     string
	MinSkinScore *int
	MaxSkinScore *int
	Source       string // "" | "manual" | "agent"
	Limit        int
	Offset       int
}

// Suggestions provides quick-pick chip options derived from defaults and user history.
type Suggestions struct {
	BodyAreas        []string `json:"body_areas"`
	Medications      []string `json:"medications"`
	Substances       []string `json:"substances"`
	MoisturizerNotes []string `json:"moisturizer_notes"`
	Moods            []string `json:"moods"`
	HiddenTriggers   []string `json:"hidden_triggers"`
}

var validSuggestionKinds = map[string]bool{
	"body_area":   true,
	"medication":  true,
	"substance":   true,
	"moisturizer": true,
	"trigger":     true,
	"mood":        true,
}

var defaultBodyAreas = []string{
	"Face", "Neck", "Hands", "Wrists", "Inner Elbows", "Arms", "Behind Knees", "Legs", "Scalp", "Torso",
}

var defaultMoods = []string{
	"Calm", "Good", "Okay", "Tired", "Stressed", "Frustrated",
}

func splitMoods(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ';' })
	return cleanStringSlice(parts)
}

func validateEntryInput(in *EntryInput) error {
	now := time.Now().UTC()
	if strings.TrimSpace(in.LoggedAt) == "" {
		in.LoggedAt = now.Format(time.RFC3339)
	} else {
		t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(in.LoggedAt))
		if err != nil {
			t, err = time.Parse(time.RFC3339, strings.TrimSpace(in.LoggedAt))
			if err != nil {
				return fmt.Errorf("%w: invalid logged_at timestamp", ErrInvalidInput)
			}
		}
		in.LoggedAt = t.UTC().Format(time.RFC3339Nano)
	}

	in.LocalDate = strings.TrimSpace(in.LocalDate)
	if in.LocalDate == "" {
		t, _ := time.Parse(time.RFC3339Nano, in.LoggedAt)
		in.LocalDate = t.Format("2006-01-02")
	}
	if _, err := time.Parse("2006-01-02", in.LocalDate); err != nil {
		return fmt.Errorf("%w: invalid local_date (expected YYYY-MM-DD)", ErrInvalidInput)
	}

	if in.SkinScore != nil && (*in.SkinScore < 1 || *in.SkinScore > 10) {
		return fmt.Errorf("%w: skin_score must be 1..10", ErrInvalidInput)
	}
	for name, ptr := range map[string]*int{
		"itch_score":    in.ItchScore,
		"redness_score": in.RednessScore,
		"dryness_score": in.DrynessScore,
	} {
		if ptr != nil && (*ptr < 0 || *ptr > 10) {
			return fmt.Errorf("%w: %s must be 0..10", ErrInvalidInput, name)
		}
	}
	if in.MoisturizerCount < 0 {
		in.MoisturizerCount = 0
	}
	if in.SleepHours != nil && (*in.SleepHours < 0 || *in.SleepHours > 24) {
		return fmt.Errorf("%w: sleep_hours must be 0..24", ErrInvalidInput)
	}
	if in.SleepQuality != nil && (*in.SleepQuality < 1 || *in.SleepQuality > 5) {
		return fmt.Errorf("%w: sleep_quality must be 1..5", ErrInvalidInput)
	}
	for _, st := range in.Switches {
		if st != 0 && st != 1 {
			return fmt.Errorf("%w: switch state must be 0 or 1", ErrInvalidInput)
		}
	}
	in.Notes = strings.TrimSpace(in.Notes)
	in.MoisturizerNotes = strings.TrimSpace(in.MoisturizerNotes)
	in.Mood = strings.Join(splitMoods(in.Mood), ", ")
	in.Medications = cleanStringSlice(in.Medications)
	in.Substances = cleanStringSlice(in.Substances)
	in.BodyAreas = cleanStringSlice(in.BodyAreas)
	in.WeatherSummary = strings.TrimSpace(in.WeatherSummary)
	in.WeatherPollenLevel = strings.TrimSpace(in.WeatherPollenLevel)
	if in.WeatherHumidity != nil && (*in.WeatherHumidity < 0 || *in.WeatherHumidity > 100) {
		in.WeatherHumidity = nil
	}
	if in.WeatherAQI != nil && (*in.WeatherAQI < 0 || *in.WeatherAQI > 500) {
		in.WeatherAQI = nil
	}
	if in.WeatherPollenMax != nil && *in.WeatherPollenMax < 0 {
		in.WeatherPollenMax = nil
	}
	if in.RestingHR != nil && (*in.RestingHR < 25 || *in.RestingHR > 240) {
		return fmt.Errorf("%w: resting_hr must be 25..240", ErrInvalidInput)
	}
	if in.HRVMs != nil && (*in.HRVMs < 0 || *in.HRVMs > 500) {
		return fmt.Errorf("%w: hrv_ms must be 0..500", ErrInvalidInput)
	}
	in.CyclePhase = strings.TrimSpace(in.CyclePhase)
	if len(in.CyclePhase) > 40 {
		in.CyclePhase = in.CyclePhase[:40]
	}
	in.Source = normalizeEntrySource(in.Source, false)
	return nil
}

func normalizeEntrySource(raw string, allowEmpty bool) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "agent":
		return "agent"
	case "agent_edited":
		return "agent_edited"
	case "manual":
		return "manual"
	case "":
		if allowEmpty {
			return ""
		}
		return "manual"
	default:
		if allowEmpty {
			return ""
		}
		return "manual"
	}
}

// CreateEntry inserts a new entry and any attached switch states in one transaction.
func (s *Store) CreateEntry(ctx context.Context, userID string, in EntryInput) (*Entry, error) {
	if err := validateEntryInput(&in); err != nil {
		return nil, err
	}
	now := nowUTC()
	entryID := newID()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO entries (
			id, user_id, logged_at, local_date, notes,
			skin_score, itch_score, redness_score, dryness_score,
			moisturizer_count, moisturizer_notes, sleep_hours, sleep_quality, mood,
			medications_json, substances_json, body_areas_json, source,
			weather_temp_c, weather_humidity, weather_summary,
			weather_aqi, weather_pollen_level, weather_pollen_max, woke_up_itching,
			resting_hr, hrv_ms, cycle_phase, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		entryID, userID, in.LoggedAt, in.LocalDate, in.Notes,
		nullableInt(in.SkinScore), nullableInt(in.ItchScore), nullableInt(in.RednessScore), nullableInt(in.DrynessScore),
		in.MoisturizerCount, in.MoisturizerNotes, nullableFloat(in.SleepHours), nullableInt(in.SleepQuality), in.Mood,
		encodeStringSlice(in.Medications), encodeStringSlice(in.Substances), encodeStringSlice(in.BodyAreas), in.Source,
		nullableFloat(in.WeatherTempC), nullableInt(in.WeatherHumidity), in.WeatherSummary,
		nullableInt(in.WeatherAQI), in.WeatherPollenLevel, nullableFloat(in.WeatherPollenMax), nullableBool(in.WokeUpItching),
		nullableInt(in.RestingHR), nullableFloat(in.HRVMs), in.CyclePhase, now, now,
	); err != nil {
		return nil, err
	}

	swSource := "manual"
	if in.Source == "agent" {
		swSource = "agent"
	}
	if err := replaceEntrySwitches(ctx, tx, userID, entryID, in.Switches, swSource, now); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetEntry(ctx, userID, entryID)
}

// UpdateEntry replaces an existing entry's fields and switch states atomically.
func (s *Store) UpdateEntry(ctx context.Context, userID, entryID string, in EntryInput) (*Entry, error) {
	rawSource := in.Source
	if err := validateEntryInput(&in); err != nil {
		return nil, err
	}
	explicitSource := normalizeEntrySource(rawSource, true)
	now := nowUTC()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
		UPDATE entries SET
			logged_at = ?, local_date = ?, notes = ?,
			skin_score = ?, itch_score = ?, redness_score = ?, dryness_score = ?,
			moisturizer_count = ?, moisturizer_notes = ?, sleep_hours = ?, sleep_quality = ?, mood = ?,
			medications_json = ?, substances_json = ?, body_areas_json = ?,
			source = CASE WHEN ? <> '' THEN ? ELSE source END,
			weather_temp_c = COALESCE(?, weather_temp_c),
			weather_humidity = COALESCE(?, weather_humidity),
			weather_summary = CASE WHEN ? <> '' THEN ? ELSE weather_summary END,
			weather_aqi = COALESCE(?, weather_aqi),
			weather_pollen_level = CASE WHEN ? <> '' THEN ? ELSE weather_pollen_level END,
			weather_pollen_max = COALESCE(?, weather_pollen_max),
			woke_up_itching = ?,
			resting_hr = ?,
			hrv_ms = ?,
			cycle_phase = ?,
			updated_at = ?
		WHERE id = ? AND user_id = ?`,
		in.LoggedAt, in.LocalDate, in.Notes,
		nullableInt(in.SkinScore), nullableInt(in.ItchScore), nullableInt(in.RednessScore), nullableInt(in.DrynessScore),
		in.MoisturizerCount, in.MoisturizerNotes, nullableFloat(in.SleepHours), nullableInt(in.SleepQuality), in.Mood,
		encodeStringSlice(in.Medications), encodeStringSlice(in.Substances), encodeStringSlice(in.BodyAreas),
		explicitSource, explicitSource,
		nullableFloat(in.WeatherTempC), nullableInt(in.WeatherHumidity), in.WeatherSummary, in.WeatherSummary,
		nullableInt(in.WeatherAQI), in.WeatherPollenLevel, in.WeatherPollenLevel, nullableFloat(in.WeatherPollenMax),
		nullableBool(in.WokeUpItching),
		nullableInt(in.RestingHR), nullableFloat(in.HRVMs), in.CyclePhase,
		now,
		entryID, userID,
	)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}

	if in.Switches != nil {
		if err := replaceEntrySwitches(ctx, tx, userID, entryID, in.Switches, "manual", now); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetEntry(ctx, userID, entryID)
}

func replaceEntrySwitches(ctx context.Context, tx *sql.Tx, userID, entryID string, states map[string]int, source, now string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM entry_switches WHERE entry_id = ?`, entryID); err != nil {
		return err
	}
	if len(states) == 0 {
		return nil
	}
	if source == "" {
		source = "manual"
	}
	for switchID, state := range states {
		// Verify switch belongs to this user before attaching.
		var ok int
		if err := tx.QueryRowContext(ctx, `SELECT 1 FROM switches WHERE id = ? AND user_id = ?`, switchID, userID).Scan(&ok); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO entry_switches (entry_id, switch_id, state, source, updated_at)
			VALUES (?, ?, ?, ?, ?)`,
			entryID, switchID, state, source, now,
		); err != nil {
			return err
		}
	}
	return nil
}

// GetEntry returns a single entry scoped to userID with attached switches and photos.
func (s *Store) GetEntry(ctx context.Context, userID, entryID string) (*Entry, error) {
	e, err := scanEntryRow(s.db.QueryRowContext(ctx, `
		SELECT id, user_id, logged_at, local_date, notes,
		       skin_score, itch_score, redness_score, dryness_score,
		       moisturizer_count, moisturizer_notes, sleep_hours, sleep_quality, mood,
		       medications_json, substances_json, body_areas_json, source,
		       weather_temp_c, weather_humidity, weather_summary,
		       weather_aqi, weather_pollen_level, weather_pollen_max, woke_up_itching,
		       resting_hr, hrv_ms, cycle_phase, created_at, updated_at
		FROM entries WHERE id = ? AND user_id = ?`,
		entryID, userID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	entries := []Entry{*e}
	if err := s.attachEntryRelations(ctx, entries); err != nil {
		return nil, err
	}
	return &entries[0], nil
}

// DeleteEntry deletes an entry and returns stored photo file paths so the caller
// can remove them from disk after the transaction commits.
func (s *Store) DeleteEntry(ctx context.Context, userID, entryID string) ([]string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM entries WHERE id = ? AND user_id = ?`, entryID, userID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}

	rows, err := tx.QueryContext(ctx, `SELECT stored_path FROM photos WHERE entry_id = ? AND user_id = ?`, entryID, userID)
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0)
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			_ = rows.Close()
			return nil, err
		}
		paths = append(paths, p)
	}
	_ = rows.Close()

	if _, err := tx.ExecContext(ctx, `DELETE FROM entries WHERE id = ? AND user_id = ?`, entryID, userID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return paths, nil
}

// ListEntries returns filtered entries ordered newest first along with the total matching count.
func (s *Store) ListEntries(ctx context.Context, userID string, f EntryFilter) ([]Entry, int, error) {
	where := []string{"e.user_id = ?"}
	args := []any{userID}

	if q := strings.ToLower(strings.TrimSpace(f.Query)); q != "" {
		like := "%" + q + "%"
		where = append(where, `(
			LOWER(e.notes) LIKE ? OR
			LOWER(e.moisturizer_notes) LIKE ? OR
			LOWER(e.mood) LIKE ? OR
			LOWER(e.medications_json) LIKE ? OR
			LOWER(e.substances_json) LIKE ? OR
			LOWER(e.body_areas_json) LIKE ?
		)`)
		args = append(args, like, like, like, like, like, like)
	}
	if from := strings.TrimSpace(f.FromDate); from != "" {
		where = append(where, "e.local_date >= ?")
		args = append(args, from)
	}
	if to := strings.TrimSpace(f.ToDate); to != "" {
		where = append(where, "e.local_date <= ?")
		args = append(args, to)
	}
	if f.SwitchID != "" && f.SwitchState != nil {
		where = append(where, "EXISTS (SELECT 1 FROM entry_switches es WHERE es.entry_id = e.id AND es.switch_id = ? AND es.state = ?)")
		args = append(args, f.SwitchID, *f.SwitchState)
	}
	if area := strings.ToLower(strings.TrimSpace(f.BodyArea)); area != "" {
		where = append(where, "LOWER(e.body_areas_json) LIKE ?")
		args = append(args, "%\""+area+"\"%")
	}
	if f.MinSkinScore != nil {
		where = append(where, "e.skin_score >= ?")
		args = append(args, *f.MinSkinScore)
	}
	if f.MaxSkinScore != nil {
		where = append(where, "e.skin_score <= ?")
		args = append(args, *f.MaxSkinScore)
	}
	switch strings.ToLower(strings.TrimSpace(f.Source)) {
	case "agent":
		where = append(where, "e.source IN ('agent', 'agent_edited')")
	case "manual":
		where = append(where, "e.source = 'manual'")
	}

	whereSQL := strings.Join(where, " AND ")

	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM entries e WHERE `+whereSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	limit := f.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	offset := f.Offset
	if offset < 0 {
		offset = 0
	}

	queryArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.db.QueryContext(ctx, `
		SELECT e.id, e.user_id, e.logged_at, e.local_date, e.notes,
		       e.skin_score, e.itch_score, e.redness_score, e.dryness_score,
		       e.moisturizer_count, e.moisturizer_notes, e.sleep_hours, e.sleep_quality, e.mood,
		       e.medications_json, e.substances_json, e.body_areas_json, e.source,
		       e.weather_temp_c, e.weather_humidity, e.weather_summary,
		       e.weather_aqi, e.weather_pollen_level, e.weather_pollen_max, e.woke_up_itching,
		       e.resting_hr, e.hrv_ms, e.cycle_phase, e.created_at, e.updated_at
		FROM entries e
		WHERE `+whereSQL+`
		ORDER BY e.logged_at DESC, e.created_at DESC
		LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	entries := make([]Entry, 0)
	for rows.Next() {
		e, err := scanEntryRow(rows)
		if err != nil {
			return nil, 0, err
		}
		entries = append(entries, *e)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	if err := s.attachEntryRelations(ctx, entries); err != nil {
		return nil, 0, err
	}
	return entries, total, nil
}

// ListAllEntriesForUser fetches all entries for analytics/export ordered chronologically ascending.
func (s *Store) ListAllEntriesForUser(ctx context.Context, userID string) ([]Entry, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, user_id, logged_at, local_date, notes,
		       skin_score, itch_score, redness_score, dryness_score,
		       moisturizer_count, moisturizer_notes, sleep_hours, sleep_quality, mood,
		       medications_json, substances_json, body_areas_json, source,
		       weather_temp_c, weather_humidity, weather_summary,
		       weather_aqi, weather_pollen_level, weather_pollen_max, woke_up_itching,
		       resting_hr, hrv_ms, cycle_phase, created_at, updated_at
		FROM entries
		WHERE user_id = ?
		ORDER BY logged_at ASC, created_at ASC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	entries := make([]Entry, 0)
	for rows.Next() {
		e, err := scanEntryRow(rows)
		if err != nil {
			return nil, err
		}
		entries = append(entries, *e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := s.attachEntryRelations(ctx, entries); err != nil {
		return nil, err
	}
	return entries, nil
}

func (s *Store) attachEntryRelations(ctx context.Context, entries []Entry) error {
	if len(entries) == 0 {
		return nil
	}
	indexByID := make(map[string]int, len(entries))
	placeholders := make([]string, len(entries))
	args := make([]any, len(entries))
	for i := range entries {
		entries[i].Switches = make(map[string]int)
		entries[i].Photos = make([]Photo, 0)
		indexByID[entries[i].ID] = i
		placeholders[i] = "?"
		args[i] = entries[i].ID
	}
	inClause := strings.Join(placeholders, ",")

	// Batch load entry_switches
	swRows, err := s.db.QueryContext(ctx, `
		SELECT entry_id, switch_id, state FROM entry_switches WHERE entry_id IN (`+inClause+`)`, args...)
	if err != nil {
		return err
	}
	defer swRows.Close()
	for swRows.Next() {
		var entryID, switchID string
		var state int
		if err := swRows.Scan(&entryID, &switchID, &state); err != nil {
			return err
		}
		if idx, ok := indexByID[entryID]; ok {
			entries[idx].Switches[switchID] = state
		}
	}
	if err := swRows.Err(); err != nil {
		return err
	}

	// Batch load photos
	phRows, err := s.db.QueryContext(ctx, `
		SELECT id, entry_id, user_id, filename, stored_path, mime_type, size_bytes, caption, body_area, created_at
		FROM photos WHERE entry_id IN (`+inClause+`) ORDER BY created_at ASC`, args...)
	if err != nil {
		return err
	}
	defer phRows.Close()
	for phRows.Next() {
		var p Photo
		if err := phRows.Scan(
			&p.ID, &p.EntryID, &p.UserID, &p.Filename, &p.StoredPath,
			&p.MimeType, &p.SizeBytes, &p.Caption, &p.BodyArea, &p.CreatedAt,
		); err != nil {
			return err
		}
		p.URL = "/api/photos/" + p.ID
		if idx, ok := indexByID[p.EntryID]; ok {
			entries[idx].Photos = append(entries[idx].Photos, p)
		}
	}
	return phRows.Err()
}

func scanEntryRow(row interface{ Scan(...any) error }) (*Entry, error) {
	var e Entry
	var skin, itch, redness, dryness, sleepQual, wHum, wAQI, wokeUp, restingHR sql.NullInt64
	var sleepHours, wTemp, wPollenMax, hrvMs sql.NullFloat64
	var medsJSON, subsJSON, areasJSON string
	if err := row.Scan(
		&e.ID, &e.UserID, &e.LoggedAt, &e.LocalDate, &e.Notes,
		&skin, &itch, &redness, &dryness,
		&e.MoisturizerCount, &e.MoisturizerNotes, &sleepHours, &sleepQual, &e.Mood,
		&medsJSON, &subsJSON, &areasJSON, &e.Source,
		&wTemp, &wHum, &e.WeatherSummary,
		&wAQI, &e.WeatherPollenLevel, &wPollenMax, &wokeUp,
		&restingHR, &hrvMs, &e.CyclePhase, &e.CreatedAt, &e.UpdatedAt,
	); err != nil {
		return nil, err
	}
	e.SkinScore = fromNullInt(skin)
	e.ItchScore = fromNullInt(itch)
	e.RednessScore = fromNullInt(redness)
	e.DrynessScore = fromNullInt(dryness)
	e.SleepHours = fromNullFloat(sleepHours)
	e.SleepQuality = fromNullInt(sleepQual)
	e.WeatherTempC = fromNullFloat(wTemp)
	e.WeatherHumidity = fromNullInt(wHum)
	e.WeatherAQI = fromNullInt(wAQI)
	e.WeatherPollenMax = fromNullFloat(wPollenMax)
	e.WokeUpItching = fromNullBool(wokeUp)
	e.RestingHR = fromNullInt(restingHR)
	e.HRVMs = fromNullFloat(hrvMs)
	e.Medications = decodeStringSlice(medsJSON)
	e.Substances = decodeStringSlice(subsJSON)
	e.BodyAreas = decodeStringSlice(areasJSON)
	e.Switches = make(map[string]int)
	e.Photos = make([]Photo, 0)
	return &e, nil
}

// SetEntrySwitch sets a single switch state (1=ON, 0=OFF, nil=unset) on an entry.
func (s *Store) SetEntrySwitch(ctx context.Context, userID, entryID, switchID string, state *int) error {
	if state != nil && *state != 0 && *state != 1 {
		return fmt.Errorf("%w: state must be 0, 1, or null", ErrInvalidInput)
	}
	var ok int
	if err := s.db.QueryRowContext(ctx, `SELECT 1 FROM entries WHERE id = ? AND user_id = ?`, entryID, userID).Scan(&ok); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if err := s.db.QueryRowContext(ctx, `SELECT 1 FROM switches WHERE id = ? AND user_id = ?`, switchID, userID).Scan(&ok); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}

	if state == nil {
		_, err := s.db.ExecContext(ctx, `DELETE FROM entry_switches WHERE entry_id = ? AND switch_id = ?`, entryID, switchID)
		return err
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO entry_switches (entry_id, switch_id, state, source, updated_at)
		VALUES (?, ?, ?, 'manual', ?)
		ON CONFLICT(entry_id, switch_id) DO UPDATE SET state = excluded.state, source = 'manual', updated_at = excluded.updated_at`,
		entryID, switchID, *state, nowUTC(),
	)
	return err
}

// HideSuggestion hides an auto-suggested chip value for userID without altering past entries.
func (s *Store) HideSuggestion(ctx context.Context, userID, kind, value string) error {
	kind = strings.ToLower(strings.TrimSpace(kind))
	valLower := strings.ToLower(strings.TrimSpace(value))
	if !validSuggestionKinds[kind] {
		return fmt.Errorf("%w: invalid suggestion kind", ErrInvalidInput)
	}
	if valLower == "" {
		return fmt.Errorf("%w: suggestion value is required", ErrInvalidInput)
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT OR IGNORE INTO hidden_suggestions (user_id, kind, value_lower, created_at)
		VALUES (?, ?, ?, ?)`,
		userID, kind, valLower, nowUTC(),
	)
	return err
}

// UnhideSuggestion restores a previously hidden auto-suggested chip value for userID.
func (s *Store) UnhideSuggestion(ctx context.Context, userID, kind, value string) error {
	kind = strings.ToLower(strings.TrimSpace(kind))
	valLower := strings.ToLower(strings.TrimSpace(value))
	if !validSuggestionKinds[kind] {
		return fmt.Errorf("%w: invalid suggestion kind", ErrInvalidInput)
	}
	if valLower == "" {
		return fmt.Errorf("%w: suggestion value is required", ErrInvalidInput)
	}
	_, err := s.db.ExecContext(ctx, `
		DELETE FROM hidden_suggestions WHERE user_id = ? AND kind = ? AND value_lower = ?`,
		userID, kind, valLower,
	)
	return err
}

// ClearHiddenSuggestions removes all hidden suggestion overrides for userID.
func (s *Store) ClearHiddenSuggestions(ctx context.Context, userID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM hidden_suggestions WHERE user_id = ?`, userID)
	return err
}

func filterHidden(items []string, hidden map[string]bool) []string {
	if len(hidden) == 0 {
		return items
	}
	out := make([]string, 0, len(items))
	for _, it := range items {
		if !hidden[strings.ToLower(strings.TrimSpace(it))] {
			out = append(out, it)
		}
	}
	return out
}

// GetSuggestions returns deduplicated past values for quick-pick chips, excluding hidden suggestions.
func (s *Store) GetSuggestions(ctx context.Context, userID string) (*Suggestions, error) {
	hiddenByKind := make(map[string]map[string]bool)
	hiddenTriggers := make([]string, 0)
	hRows, err := s.db.QueryContext(ctx, `
		SELECT kind, value_lower FROM hidden_suggestions WHERE user_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	for hRows.Next() {
		var kind, val string
		if err := hRows.Scan(&kind, &val); err != nil {
			_ = hRows.Close()
			return nil, err
		}
		if hiddenByKind[kind] == nil {
			hiddenByKind[kind] = make(map[string]bool)
		}
		hiddenByKind[kind][val] = true
		if kind == "trigger" {
			hiddenTriggers = append(hiddenTriggers, val)
		}
	}
	if err := hRows.Err(); err != nil {
		_ = hRows.Close()
		return nil, err
	}
	_ = hRows.Close()

	rows, err := s.db.QueryContext(ctx, `
		SELECT medications_json, substances_json, body_areas_json, moisturizer_notes, mood
		FROM entries WHERE user_id = ? ORDER BY logged_at DESC LIMIT 300`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	areas := append([]string{}, defaultBodyAreas...)
	moods := append([]string{}, defaultMoods...)
	var meds, subs, mNotes []string
	for rows.Next() {
		var medsJ, subsJ, areasJ, mNote, moodStr string
		if err := rows.Scan(&medsJ, &subsJ, &areasJ, &mNote, &moodStr); err != nil {
			return nil, err
		}
		meds = append(meds, decodeStringSlice(medsJ)...)
		subs = append(subs, decodeStringSlice(subsJ)...)
		areas = append(areas, decodeStringSlice(areasJ)...)
		moods = append(moods, splitMoods(moodStr)...)
		if strings.TrimSpace(mNote) != "" {
			for _, part := range strings.FieldsFunc(mNote, func(r rune) bool { return r == ',' || r == ';' }) {
				if p := strings.TrimSpace(part); p != "" {
					mNotes = append(mNotes, p)
				}
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return &Suggestions{
		BodyAreas:        filterHidden(cleanStringSlice(areas), hiddenByKind["body_area"]),
		Medications:      filterHidden(cleanStringSlice(meds), hiddenByKind["medication"]),
		Substances:       filterHidden(cleanStringSlice(subs), hiddenByKind["substance"]),
		MoisturizerNotes: filterHidden(cleanStringSlice(mNotes), hiddenByKind["moisturizer"]),
		Moods:            filterHidden(cleanStringSlice(moods), hiddenByKind["mood"]),
		HiddenTriggers:   hiddenTriggers,
	}, nil
}

// IncrementEntryMoisturizer atomically adjusts an entry's moisturizer count by delta (-1 or +1; 0 defaults to +1).
func (s *Store) IncrementEntryMoisturizer(ctx context.Context, userID, entryID string, delta int) (*Entry, error) {
	if delta == 0 {
		delta = 1
	}
	if delta < -1 || delta > 1 {
		return nil, fmt.Errorf("%w: delta must be -1 or 1", ErrInvalidInput)
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE entries
		SET moisturizer_count = MIN(99, MAX(0, moisturizer_count + ?)), updated_at = ?
		WHERE id = ? AND user_id = ?`,
		delta, nowUTC(), entryID, userID,
	)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	return s.GetEntry(ctx, userID, entryID)
}

// CreatePhoto records uploaded photo metadata after the file has been written to disk.
func (s *Store) CreatePhoto(ctx context.Context, p Photo) (*Photo, error) {
	var ok int
	if err := s.db.QueryRowContext(ctx, `SELECT 1 FROM entries WHERE id = ? AND user_id = ?`, p.EntryID, p.UserID).Scan(&ok); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if p.ID == "" {
		p.ID = newID()
	}
	p.CreatedAt = nowUTC()
	p.URL = "/api/photos/" + p.ID
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO photos (id, entry_id, user_id, filename, stored_path, mime_type, size_bytes, caption, body_area, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.EntryID, p.UserID, p.Filename, p.StoredPath, p.MimeType, p.SizeBytes, p.Caption, p.BodyArea, p.CreatedAt,
	); err != nil {
		return nil, err
	}
	return &p, nil
}

// GetPhoto fetches photo metadata scoped to userID.
func (s *Store) GetPhoto(ctx context.Context, userID, photoID string) (*Photo, error) {
	var p Photo
	err := s.db.QueryRowContext(ctx, `
		SELECT id, entry_id, user_id, filename, stored_path, mime_type, size_bytes, caption, body_area, created_at
		FROM photos WHERE id = ? AND user_id = ?`,
		photoID, userID,
	).Scan(&p.ID, &p.EntryID, &p.UserID, &p.Filename, &p.StoredPath, &p.MimeType, &p.SizeBytes, &p.Caption, &p.BodyArea, &p.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	p.URL = "/api/photos/" + p.ID
	return &p, nil
}

// DeletePhoto removes photo metadata scoped to userID and returns the stored path for disk cleanup.
func (s *Store) DeletePhoto(ctx context.Context, userID, photoID string) (string, error) {
	var storedPath string
	err := s.db.QueryRowContext(ctx, `SELECT stored_path FROM photos WHERE id = ? AND user_id = ?`, photoID, userID).Scan(&storedPath)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM photos WHERE id = ? AND user_id = ?`, photoID, userID); err != nil {
		return "", err
	}
	return storedPath, nil
}
