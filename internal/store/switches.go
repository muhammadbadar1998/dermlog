package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// Switch represents a user-defined custom toggle/situation switch.
type Switch struct {
	ID          string   `json:"id"`
	UserID      string   `json:"-"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Category    string   `json:"category"`
	Color       string   `json:"color"`
	Keywords    []string `json:"keywords"`
	Archived    bool     `json:"archived"`
	SortOrder   int      `json:"sort_order"`
	OnCount     int      `json:"on_count"`
	OffCount    int      `json:"off_count"`
	CreatedAt   string   `json:"created_at"`
	UpdatedAt   string   `json:"updated_at"`
}

// SwitchInput holds fields for creating or updating a switch.
type SwitchInput struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Category    string   `json:"category"`
	Color       string   `json:"color"`
	Keywords    []string `json:"keywords"`
	Archived    bool     `json:"archived"`
	SortOrder   int      `json:"sort_order"`
}

// KeywordScanMatch represents a historical entry matching one or more switch keywords.
type KeywordScanMatch struct {
	EntryID         string   `json:"entry_id"`
	LocalDate       string   `json:"local_date"`
	LoggedAt        string   `json:"logged_at"`
	SkinScore       *int     `json:"skin_score"`
	MatchedKeywords []string `json:"matched_keywords"`
	Snippet         string   `json:"snippet"`
	ExistingState   *int     `json:"existing_state"` // nil=unset, 0=OFF, 1=ON
}

func validateSwitchInput(in *SwitchInput) error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return fmt.Errorf("%w: switch name is required", ErrInvalidInput)
	}
	if len(in.Name) > 80 {
		in.Name = in.Name[:80]
	}
	in.Description = strings.TrimSpace(in.Description)
	in.Category = strings.TrimSpace(in.Category)
	if in.Category == "" {
		in.Category = "General"
	}
	in.Color = strings.TrimSpace(in.Color)
	if in.Color == "" {
		in.Color = "#2a6f5b"
	}
	in.Keywords = cleanStringSlice(in.Keywords)
	return nil
}

// CreateSwitch creates a new custom switch for userID.
func (s *Store) CreateSwitch(ctx context.Context, userID string, in SwitchInput) (*Switch, error) {
	if err := validateSwitchInput(&in); err != nil {
		return nil, err
	}
	now := nowUTC()
	id := newID()
	arch := 0
	if in.Archived {
		arch = 1
	}
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO switches (id, user_id, name, description, category, color, keywords_json, archived, sort_order, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, userID, in.Name, in.Description, in.Category, in.Color,
		encodeStringSlice(in.Keywords), arch, in.SortOrder, now, now,
	); err != nil {
		if isUniqueConstraintErr(err) {
			return nil, fmt.Errorf("%w: switch %q already exists", ErrConflict, in.Name)
		}
		return nil, err
	}
	return s.GetSwitch(ctx, userID, id)
}

// GetSwitch fetches a single switch scoped to userID.
func (s *Store) GetSwitch(ctx context.Context, userID, switchID string) (*Switch, error) {
	var sw Switch
	var kwJSON string
	var arch int
	err := s.db.QueryRowContext(ctx, `
		SELECT sw.id, sw.user_id, sw.name, sw.description, sw.category, sw.color, sw.keywords_json,
		       sw.archived, sw.sort_order, sw.created_at, sw.updated_at,
		       COALESCE(SUM(CASE WHEN es.state = 1 THEN 1 ELSE 0 END), 0) AS on_count,
		       COALESCE(SUM(CASE WHEN es.state = 0 THEN 1 ELSE 0 END), 0) AS off_count
		FROM switches sw
		LEFT JOIN entry_switches es ON es.switch_id = sw.id
		WHERE sw.id = ? AND sw.user_id = ?
		GROUP BY sw.id`,
		switchID, userID,
	).Scan(
		&sw.ID, &sw.UserID, &sw.Name, &sw.Description, &sw.Category, &sw.Color, &kwJSON,
		&arch, &sw.SortOrder, &sw.CreatedAt, &sw.UpdatedAt, &sw.OnCount, &sw.OffCount,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	sw.Archived = arch != 0
	sw.Keywords = decodeStringSlice(kwJSON)
	return &sw, nil
}

// ListSwitches returns all switches for userID with ON/OFF usage counts.
func (s *Store) ListSwitches(ctx context.Context, userID string, includeArchived bool) ([]Switch, error) {
	where := "sw.user_id = ?"
	if !includeArchived {
		where += " AND sw.archived = 0"
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT sw.id, sw.user_id, sw.name, sw.description, sw.category, sw.color, sw.keywords_json,
		       sw.archived, sw.sort_order, sw.created_at, sw.updated_at,
		       COALESCE(SUM(CASE WHEN es.state = 1 THEN 1 ELSE 0 END), 0) AS on_count,
		       COALESCE(SUM(CASE WHEN es.state = 0 THEN 1 ELSE 0 END), 0) AS off_count
		FROM switches sw
		LEFT JOIN entry_switches es ON es.switch_id = sw.id
		WHERE `+where+`
		GROUP BY sw.id
		ORDER BY sw.archived ASC, sw.sort_order ASC, LOWER(sw.name) ASC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]Switch, 0)
	for rows.Next() {
		var sw Switch
		var kwJSON string
		var arch int
		if err := rows.Scan(
			&sw.ID, &sw.UserID, &sw.Name, &sw.Description, &sw.Category, &sw.Color, &kwJSON,
			&arch, &sw.SortOrder, &sw.CreatedAt, &sw.UpdatedAt, &sw.OnCount, &sw.OffCount,
		); err != nil {
			return nil, err
		}
		sw.Archived = arch != 0
		sw.Keywords = decodeStringSlice(kwJSON)
		out = append(out, sw)
	}
	return out, rows.Err()
}

// UpdateSwitch updates an existing switch.
func (s *Store) UpdateSwitch(ctx context.Context, userID, switchID string, in SwitchInput) (*Switch, error) {
	if err := validateSwitchInput(&in); err != nil {
		return nil, err
	}
	arch := 0
	if in.Archived {
		arch = 1
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE switches
		SET name = ?, description = ?, category = ?, color = ?, keywords_json = ?, archived = ?, sort_order = ?, updated_at = ?
		WHERE id = ? AND user_id = ?`,
		in.Name, in.Description, in.Category, in.Color, encodeStringSlice(in.Keywords),
		arch, in.SortOrder, nowUTC(), switchID, userID,
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return nil, fmt.Errorf("%w: switch %q already exists", ErrConflict, in.Name)
		}
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	return s.GetSwitch(ctx, userID, switchID)
}

// DeleteSwitch removes a switch and cascades entry_switches links.
func (s *Store) DeleteSwitch(ctx context.Context, userID, switchID string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM switches WHERE id = ? AND user_id = ?`, switchID, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ScanSwitchKeywords searches all of a user's entries for case-insensitive keyword
// matches across notes, medications, substances, moisturizer notes, mood, and body areas.
// If overrideKeywords is non-empty, it uses those instead of the switch's saved keywords.
func (s *Store) ScanSwitchKeywords(ctx context.Context, userID, switchID string, overrideKeywords []string) ([]KeywordScanMatch, error) {
	sw, err := s.GetSwitch(ctx, userID, switchID)
	if err != nil {
		return nil, err
	}
	keywords := sw.Keywords
	if len(overrideKeywords) > 0 {
		keywords = cleanStringSlice(overrideKeywords)
	}
	if len(keywords) == 0 {
		return []KeywordScanMatch{}, nil
	}

	entries, err := s.ListAllEntriesForUser(ctx, userID)
	if err != nil {
		return nil, err
	}

	matches := make([]KeywordScanMatch, 0)
	// Return newest first
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		haystack := entrySearchText(e)
		lowerHay := strings.ToLower(haystack)

		var matched []string
		firstIdx := -1
		for _, kw := range keywords {
			lkw := strings.ToLower(kw)
			if lkw == "" {
				continue
			}
			if idx := strings.Index(lowerHay, lkw); idx >= 0 {
				matched = append(matched, kw)
				if firstIdx == -1 || idx < firstIdx {
					firstIdx = idx
				}
			}
		}
		if len(matched) == 0 {
			continue
		}
		var existing *int
		if st, ok := e.Switches[switchID]; ok {
			v := st
			existing = &v
		}
		matches = append(matches, KeywordScanMatch{
			EntryID:         e.ID,
			LocalDate:       e.LocalDate,
			LoggedAt:        e.LoggedAt,
			SkinScore:       e.SkinScore,
			MatchedKeywords: matched,
			Snippet:         buildSnippet(haystack, firstIdx, 140),
			ExistingState:   existing,
		})
	}
	return matches, nil
}

// BulkSetSwitchState applies a switch state (1=ON, 0=OFF, nil=unset) to multiple entries atomically.
func (s *Store) BulkSetSwitchState(ctx context.Context, userID, switchID string, entryIDs []string, state *int, source string) (int, error) {
	if state != nil && *state != 0 && *state != 1 {
		return 0, fmt.Errorf("%w: state must be 0, 1, or null", ErrInvalidInput)
	}
	if len(entryIDs) == 0 {
		return 0, nil
	}
	if source == "" {
		source = "keyword"
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var ok int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM switches WHERE id = ? AND user_id = ?`, switchID, userID).Scan(&ok); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrNotFound
		}
		return 0, err
	}

	now := nowUTC()
	updated := 0
	for _, entryID := range cleanStringSlice(entryIDs) {
		var entryOK int
		if err := tx.QueryRowContext(ctx, `SELECT 1 FROM entries WHERE id = ? AND user_id = ?`, entryID, userID).Scan(&entryOK); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			return 0, err
		}
		if state == nil {
			if _, err := tx.ExecContext(ctx, `DELETE FROM entry_switches WHERE entry_id = ? AND switch_id = ?`, entryID, switchID); err != nil {
				return 0, err
			}
		} else {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO entry_switches (entry_id, switch_id, state, source, updated_at)
				VALUES (?, ?, ?, ?, ?)
				ON CONFLICT(entry_id, switch_id) DO UPDATE SET state = excluded.state, source = excluded.source, updated_at = excluded.updated_at`,
				entryID, switchID, *state, source, now,
			); err != nil {
				return 0, err
			}
		}
		updated++
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return updated, nil
}

func entrySearchText(e Entry) string {
	parts := make([]string, 0, 6)
	if e.Notes != "" {
		parts = append(parts, e.Notes)
	}
	if len(e.Medications) > 0 {
		parts = append(parts, "Meds: "+strings.Join(e.Medications, ", "))
	}
	if len(e.Substances) > 0 {
		parts = append(parts, "Substances: "+strings.Join(e.Substances, ", "))
	}
	if e.MoisturizerNotes != "" {
		parts = append(parts, "Moisturizer: "+e.MoisturizerNotes)
	}
	if e.Mood != "" {
		parts = append(parts, "Mood: "+e.Mood)
	}
	if len(e.BodyAreas) > 0 {
		parts = append(parts, "Areas: "+strings.Join(e.BodyAreas, ", "))
	}
	return strings.Join(parts, " | ")
}

func buildSnippet(text string, matchIdx, maxLen int) string {
	text = strings.ReplaceAll(text, "\n", " ")
	runes := []rune(text)
	if len(runes) <= maxLen {
		return string(runes)
	}
	// Map byte index to approximate rune index safely.
	approxRune := len([]rune(text[:min(matchIdx, len(text))]))
	start := approxRune - maxLen/3
	if start < 0 {
		start = 0
	}
	end := start + maxLen
	if end > len(runes) {
		end = len(runes)
		start = end - maxLen
		if start < 0 {
			start = 0
		}
	}
	prefix := ""
	suffix := ""
	if start > 0 {
		prefix = "…"
	}
	if end < len(runes) {
		suffix = "…"
	}
	return prefix + strings.TrimSpace(string(runes[start:end])) + suffix
}
