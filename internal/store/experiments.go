package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const experimentWindowDays = 14

// RoutineChangeImpact compares skin & itch scores for 14 days before vs up to 14 days after started_on.
type RoutineChangeImpact struct {
	WindowDays    int      `json:"window_days"`
	BeforeDays    int      `json:"before_days"`
	AfterDays     int      `json:"after_days"`
	BeforeAvgSkin *float64 `json:"before_avg_skin"`
	AfterAvgSkin  *float64 `json:"after_avg_skin"`
	SkinDelta     *float64 `json:"skin_delta"`
	BeforeAvgItch *float64 `json:"before_avg_itch"`
	AfterAvgItch  *float64 `json:"after_avg_itch"`
	ItchDelta     *float64 `json:"itch_delta"`
}

// RoutineChange tracks a multi-day routine change or product trial (e.g. new detergent or humidifier).
type RoutineChange struct {
	ID        string               `json:"id"`
	UserID    string               `json:"-"`
	Title     string               `json:"title"`
	Category  string               `json:"category"`
	StartedOn string               `json:"started_on"`
	EndedOn   string               `json:"ended_on"`
	Notes     string               `json:"notes"`
	Impact    *RoutineChangeImpact `json:"impact,omitempty"`
	CreatedAt string               `json:"created_at"`
	UpdatedAt string               `json:"updated_at"`
}

// RoutineChangeInput holds fields for creating or updating a routine change.
type RoutineChangeInput struct {
	Title     string `json:"title"`
	Category  string `json:"category"`
	StartedOn string `json:"started_on"`
	EndedOn   string `json:"ended_on"`
	Notes     string `json:"notes"`
}

func validateRoutineChangeInput(in *RoutineChangeInput) error {
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		return fmt.Errorf("%w: title is required", ErrInvalidInput)
	}
	if len(in.Title) > 120 {
		return fmt.Errorf("%w: title must be 120 characters or fewer", ErrInvalidInput)
	}
	in.Category = strings.TrimSpace(in.Category)
	if in.Category == "" {
		in.Category = "Routine"
	}
	if len(in.Category) > 40 {
		in.Category = in.Category[:40]
	}
	in.StartedOn = strings.TrimSpace(in.StartedOn)
	if _, err := time.Parse("2006-01-02", in.StartedOn); err != nil {
		return fmt.Errorf("%w: started_on must be YYYY-MM-DD", ErrInvalidInput)
	}
	in.EndedOn = strings.TrimSpace(in.EndedOn)
	if in.EndedOn != "" {
		if _, err := time.Parse("2006-01-02", in.EndedOn); err != nil {
			return fmt.Errorf("%w: ended_on must be YYYY-MM-DD", ErrInvalidInput)
		}
		if in.EndedOn < in.StartedOn {
			return fmt.Errorf("%w: ended_on cannot be before started_on", ErrInvalidInput)
		}
	}
	in.Notes = strings.TrimSpace(in.Notes)
	return nil
}

// CreateRoutineChange inserts a new routine change / experiment for userID.
func (s *Store) CreateRoutineChange(ctx context.Context, userID string, in RoutineChangeInput) (*RoutineChange, error) {
	if err := validateRoutineChangeInput(&in); err != nil {
		return nil, err
	}
	id := newID()
	now := nowUTC()
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO routine_changes (id, user_id, title, category, started_on, ended_on, notes, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, userID, in.Title, in.Category, in.StartedOn, in.EndedOn, in.Notes, now, now,
	); err != nil {
		return nil, err
	}
	return s.getRoutineChangeWithImpact(ctx, userID, id)
}

// UpdateRoutineChange updates an existing routine change scoped to userID.
func (s *Store) UpdateRoutineChange(ctx context.Context, userID, id string, in RoutineChangeInput) (*RoutineChange, error) {
	if err := validateRoutineChangeInput(&in); err != nil {
		return nil, err
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE routine_changes
		SET title = ?, category = ?, started_on = ?, ended_on = ?, notes = ?, updated_at = ?
		WHERE id = ? AND user_id = ?`,
		in.Title, in.Category, in.StartedOn, in.EndedOn, in.Notes, nowUTC(), id, userID,
	)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	return s.getRoutineChangeWithImpact(ctx, userID, id)
}

// DeleteRoutineChange removes a routine change scoped to userID.
func (s *Store) DeleteRoutineChange(ctx context.Context, userID, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM routine_changes WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListRoutineChanges returns all routine changes for userID newest first with 14-day before/after impact.
func (s *Store) ListRoutineChanges(ctx context.Context, userID string) ([]RoutineChange, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, user_id, title, category, started_on, ended_on, notes, created_at, updated_at
		FROM routine_changes
		WHERE user_id = ?
		ORDER BY started_on DESC, created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	changes := make([]RoutineChange, 0)
	for rows.Next() {
		var rc RoutineChange
		if err := rows.Scan(
			&rc.ID, &rc.UserID, &rc.Title, &rc.Category,
			&rc.StartedOn, &rc.EndedOn, &rc.Notes, &rc.CreatedAt, &rc.UpdatedAt,
		); err != nil {
			return nil, err
		}
		changes = append(changes, rc)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(changes) == 0 {
		return changes, nil
	}

	entries, err := s.ListAllEntriesForUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	byDate, dates := aggregateDays(entries, nil)
	for i := range changes {
		changes[i].Impact = computeRoutineChangeImpact(changes[i], byDate, dates)
	}
	return changes, nil
}

func (s *Store) getRoutineChangeWithImpact(ctx context.Context, userID, id string) (*RoutineChange, error) {
	var rc RoutineChange
	err := s.db.QueryRowContext(ctx, `
		SELECT id, user_id, title, category, started_on, ended_on, notes, created_at, updated_at
		FROM routine_changes
		WHERE id = ? AND user_id = ?`, id, userID,
	).Scan(
		&rc.ID, &rc.UserID, &rc.Title, &rc.Category,
		&rc.StartedOn, &rc.EndedOn, &rc.Notes, &rc.CreatedAt, &rc.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	entries, err := s.ListAllEntriesForUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	byDate, dates := aggregateDays(entries, nil)
	rc.Impact = computeRoutineChangeImpact(rc, byDate, dates)
	return &rc, nil
}

func computeRoutineChangeImpact(rc RoutineChange, byDate map[string]*daySummary, dates []string) *RoutineChangeImpact {
	beforeStart := addDays(rc.StartedOn, -experimentWindowDays)
	beforeEnd := addDays(rc.StartedOn, -1)
	afterStart := rc.StartedOn
	afterEnd := addDays(rc.StartedOn, experimentWindowDays-1)
	if rc.EndedOn != "" && rc.EndedOn < afterEnd {
		afterEnd = rc.EndedOn
	}

	var beforeSkin, beforeItch, afterSkin, afterItch float64
	var beforeSkinN, beforeItchN, afterSkinN, afterItchN int
	var beforeDays, afterDays int

	for _, date := range dates {
		d := byDate[date]
		if date >= beforeStart && date <= beforeEnd {
			beforeDays++
			if v := d.avgSkin(); v != nil {
				beforeSkin += *v
				beforeSkinN++
			}
			if v := d.avgItch(); v != nil {
				beforeItch += *v
				beforeItchN++
			}
		} else if date >= afterStart && date <= afterEnd {
			afterDays++
			if v := d.avgSkin(); v != nil {
				afterSkin += *v
				afterSkinN++
			}
			if v := d.avgItch(); v != nil {
				afterItch += *v
				afterItchN++
			}
		}
	}

	impact := &RoutineChangeImpact{
		WindowDays: experimentWindowDays,
		BeforeDays: beforeDays,
		AfterDays:  afterDays,
	}
	if beforeSkinN > 0 {
		v := round2(beforeSkin / float64(beforeSkinN))
		impact.BeforeAvgSkin = &v
	}
	if afterSkinN > 0 {
		v := round2(afterSkin / float64(afterSkinN))
		impact.AfterAvgSkin = &v
	}
	impact.SkinDelta = diffPtr(impact.AfterAvgSkin, impact.BeforeAvgSkin)

	if beforeItchN > 0 {
		v := round2(beforeItch / float64(beforeItchN))
		impact.BeforeAvgItch = &v
	}
	if afterItchN > 0 {
		v := round2(afterItch / float64(afterItchN))
		impact.AfterAvgItch = &v
	}
	impact.ItchDelta = diffPtr(impact.AfterAvgItch, impact.BeforeAvgItch)
	return impact
}
