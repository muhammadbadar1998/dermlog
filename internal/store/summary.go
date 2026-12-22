package store

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"strings"
	"time"
)

// ItemFreq counts distinct days (and total logs) where a medication or body area appeared.
type ItemFreq struct {
	Name       string `json:"name"`
	Days       int    `json:"days"`
	EntryCount int    `json:"entry_count"`
}

// PeriodSummary holds rolling routine, severity, weather, and medication stats.
type PeriodSummary struct {
	Days                 int        `json:"days"`
	LoggedDays           int        `json:"logged_days"`
	TotalEntries         int        `json:"total_entries"`
	AvgSkinScore         *float64   `json:"avg_skin_score"`
	AvgItchScore         *float64   `json:"avg_itch_score"`
	FlareRatePct         *float64   `json:"flare_rate_pct"`
	AvgMoisturizerPerDay *float64   `json:"avg_moisturizer_per_day"`
	AvgHumidity          *float64   `json:"avg_humidity"`
	Medications          []ItemFreq `json:"medications"`
	BodyAreas            []ItemFreq `json:"body_areas"`
	LatestEntry          *Entry     `json:"latest_entry,omitempty"`
}

// PhotoWithContext pairs a photo with its parent entry summary for Before/After comparison.
type PhotoWithContext struct {
	Photo
	LocalDate   string   `json:"local_date"`
	LoggedAt    string   `json:"logged_at"`
	SkinScore   *int     `json:"skin_score"`
	ItchScore   *int     `json:"itch_score"`
	Medications []string `json:"medications"`
	Notes       string   `json:"notes"`
}

// GetPeriodSummary computes summary stats over the trailing N days (0 = all time).
func (s *Store) GetPeriodSummary(ctx context.Context, userID string, days int) (*PeriodSummary, error) {
	if days < 0 {
		days = 14
	}
	filter := EntryFilter{Limit: 500}
	if days > 0 {
		filter.FromDate = time.Now().UTC().AddDate(0, 0, -(days - 1)).Format("2006-01-02")
	}
	entries, total, err := s.ListEntries(ctx, userID, filter)
	if err != nil {
		return nil, err
	}

	sum := &PeriodSummary{
		Days:         days,
		TotalEntries: total,
		Medications:  make([]ItemFreq, 0),
		BodyAreas:    make([]ItemFreq, 0),
	}

	// Attach most recent entry overall (even if older than window) for 1-tap baseline copy.
	if len(entries) > 0 {
		cp := entries[0]
		sum.LatestEntry = &cp
	} else {
		latest, _, err := s.ListEntries(ctx, userID, EntryFilter{Limit: 1})
		if err == nil && len(latest) > 0 {
			cp := latest[0]
			sum.LatestEntry = &cp
		}
	}

	if len(entries) == 0 {
		return sum, nil
	}

	byDate, dates := aggregateDays(entries, nil)
	sum.LoggedDays = len(dates)

	var moistSum, skinSum, itchSum, humSum float64
	var skinN, itchN, humN, flareDays, outcomeDays int

	medDays := make(map[string]map[string]bool)
	medEntries := make(map[string]int)
	medLabel := make(map[string]string)

	areaDays := make(map[string]map[string]bool)
	areaEntries := make(map[string]int)
	areaLabel := make(map[string]string)

	for _, date := range dates {
		d := byDate[date]
		moistSum += float64(d.moisturizerSum)
		if d.hasOutcome() {
			outcomeDays++
			if d.isFlare() {
				flareDays++
			}
		}
		if v := d.avgSkin(); v != nil {
			skinSum += *v
			skinN++
		}
		if v := d.avgItch(); v != nil {
			itchSum += *v
			itchN++
		}
		if v := d.avgHumidity(); v != nil {
			humSum += *v
			humN++
		}
		for _, e := range d.entries {
			for _, m := range e.Medications {
				k := strings.ToLower(m)
				if medLabel[k] == "" {
					medLabel[k] = m
				}
				if medDays[k] == nil {
					medDays[k] = make(map[string]bool)
				}
				medDays[k][date] = true
				medEntries[k]++
			}
			for _, a := range e.BodyAreas {
				k := strings.ToLower(a)
				if areaLabel[k] == "" {
					areaLabel[k] = a
				}
				if areaDays[k] == nil {
					areaDays[k] = make(map[string]bool)
				}
				areaDays[k][date] = true
				areaEntries[k]++
			}
		}
	}

	if len(dates) > 0 {
		m := round2(moistSum / float64(len(dates)))
		sum.AvgMoisturizerPerDay = &m
	}
	if skinN > 0 {
		v := round2(skinSum / float64(skinN))
		sum.AvgSkinScore = &v
	}
	if itchN > 0 {
		v := round2(itchSum / float64(itchN))
		sum.AvgItchScore = &v
	}
	if humN > 0 {
		v := round1(humSum / float64(humN))
		sum.AvgHumidity = &v
	}
	if outcomeDays > 0 {
		v := round1(float64(flareDays) * 100.0 / float64(outcomeDays))
		sum.FlareRatePct = &v
	}

	sum.Medications = sortFreq(medLabel, medDays, medEntries)
	sum.BodyAreas = sortFreq(areaLabel, areaDays, areaEntries)
	return sum, nil
}

func sortFreq(labels map[string]string, daySets map[string]map[string]bool, counts map[string]int) []ItemFreq {
	out := make([]ItemFreq, 0, len(labels))
	for k, label := range labels {
		out = append(out, ItemFreq{
			Name:       label,
			Days:       len(daySets[k]),
			EntryCount: counts[k],
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Days != out[j].Days {
			return out[i].Days > out[j].Days
		}
		if out[i].EntryCount != out[j].EntryCount {
			return out[i].EntryCount > out[j].EntryCount
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

// ListUserPhotos returns all photos owned by userID with entry context, ordered chronologically
// ascending for Before/After comparison. Optional bodyArea filters by photo body_area OR parent entry body_areas.
func (s *Store) ListUserPhotos(ctx context.Context, userID, bodyArea string) ([]PhotoWithContext, error) {
	where := "p.user_id = ?"
	args := []any{userID}
	if area := strings.ToLower(strings.TrimSpace(bodyArea)); area != "" {
		where += " AND (LOWER(p.body_area) = ? OR LOWER(e.body_areas_json) LIKE ?)"
		args = append(args, area, "%\""+area+"\"%")
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT p.id, p.entry_id, p.user_id, p.filename, p.stored_path, p.mime_type,
		       p.size_bytes, p.caption, p.body_area, p.created_at,
		       e.local_date, e.logged_at, e.skin_score, e.itch_score, e.medications_json, e.notes
		FROM photos p
		JOIN entries e ON e.id = p.entry_id
		WHERE `+where+`
		ORDER BY e.logged_at ASC, p.created_at ASC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]PhotoWithContext, 0)
	for rows.Next() {
		var item PhotoWithContext
		var skin, itch sql.NullInt64
		var medsJ string
		if err := rows.Scan(
			&item.ID, &item.EntryID, &item.UserID, &item.Filename, &item.StoredPath, &item.MimeType,
			&item.SizeBytes, &item.Caption, &item.BodyArea, &item.CreatedAt,
			&item.LocalDate, &item.LoggedAt, &skin, &itch, &medsJ, &item.Notes,
		); err != nil {
			return nil, err
		}
		item.URL = "/api/photos/" + item.ID
		item.SkinScore = fromNullInt(skin)
		item.ItchScore = fromNullInt(itch)
		item.Medications = decodeStringSlice(medsJ)
		out = append(out, item)
	}
	return out, rows.Err()
}

// UpdatePhotoMeta updates a photo's body_area and caption scoped to userID.
func (s *Store) UpdatePhotoMeta(ctx context.Context, userID, photoID, bodyArea, caption string) (*Photo, error) {
	res, err := s.db.ExecContext(ctx, `
		UPDATE photos SET body_area = ?, caption = ? WHERE id = ? AND user_id = ?`,
		strings.TrimSpace(bodyArea), strings.TrimSpace(caption), photoID, userID,
	)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	p, err := s.GetPhoto(ctx, userID, photoID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}
