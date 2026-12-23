package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// ItemFreq counts distinct days (and total logs) where a medication or body area appeared.
type ItemFreq struct {
	Name          string `json:"name"`
	Days          int    `json:"days"`
	EntryCount    int    `json:"entry_count"`
	CurrentStreak int    `json:"current_streak,omitempty"`
	DaysSinceLast *int   `json:"days_since_last,omitempty"`
	LastUsedDate  string `json:"last_used_date,omitempty"`
}

// FlareRecoveryStats summarizes how quickly recent flares eased back down to calm days.
type FlareRecoveryStats struct {
	ResolvedFlares int     `json:"resolved_flares"`
	TypicalDays    float64 `json:"typical_days"`
	LastFlareDays  int     `json:"last_flare_days"`
	LastFlarePeak  float64 `json:"last_flare_peak"`
}

// PeriodSummary holds rolling routine, severity, weather, and medication stats.
type PeriodSummary struct {
	Days                 int                 `json:"days"`
	LoggedDays           int                 `json:"logged_days"`
	TotalEntries         int                 `json:"total_entries"`
	AvgSkinScore         *float64            `json:"avg_skin_score"`
	AvgItchScore         *float64            `json:"avg_itch_score"`
	FlareRatePct         *float64            `json:"flare_rate_pct"`
	FlareEpisodes        int                 `json:"flare_episodes"`
	ItchWakeupDays       int                 `json:"itch_wakeup_days"`
	AvgMoisturizerPerDay *float64            `json:"avg_moisturizer_per_day"`
	AvgHumidity          *float64            `json:"avg_humidity"`
	AvgAQI               *float64            `json:"avg_aqi"`
	Medications          []ItemFreq          `json:"medications"`
	BodyAreas            []ItemFreq          `json:"body_areas"`
	LatestEntry          *Entry              `json:"latest_entry,omitempty"`
	FlareRecovery        *FlareRecoveryStats `json:"flare_recovery,omitempty"`
}

// CalendarDay summarizes a single logged date for the monthly heatmap calendar.
type CalendarDay struct {
	Date          string   `json:"date"`
	EntryCount    int      `json:"entry_count"`
	AvgSkinScore  *float64 `json:"avg_skin_score"`
	MaxItchScore  *int     `json:"max_itch_score"`
	IsFlare       bool     `json:"is_flare"`
	WokeUpItching bool     `json:"woke_up_itching"`
	PhotoCount    int      `json:"photo_count"`
	LatestEntryID string   `json:"latest_entry_id"`
}

// CalendarMonth returns heatmap calendar data and flare wave count for one YYYY-MM month.
type CalendarMonth struct {
	Month         string        `json:"month"`
	LoggedDays    int           `json:"logged_days"`
	FlareDays     int           `json:"flare_days"`
	FlareEpisodes int           `json:"flare_episodes"`
	Days          []CalendarDay `json:"days"`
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

	var moistSum, skinSum, itchSum, humSum, aqiSum float64
	var skinN, itchN, humN, aqiN, flareDays, outcomeDays, itchWakeupDays int
	flareDates := make(map[string]bool)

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
				flareDates[date] = true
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
		dayItchWake := false
		for _, e := range d.entries {
			if e.WokeUpItching != nil && *e.WokeUpItching {
				dayItchWake = true
			}
			if e.WeatherAQI != nil {
				aqiSum += float64(*e.WeatherAQI)
				aqiN++
			}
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
		if dayItchWake {
			itchWakeupDays++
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
	if aqiN > 0 {
		v := round1(aqiSum / float64(aqiN))
		sum.AvgAQI = &v
	}
	if outcomeDays > 0 {
		v := round1(float64(flareDays) * 100.0 / float64(outcomeDays))
		sum.FlareRatePct = &v
	}
	sum.FlareEpisodes = countFlareEpisodes(dates, flareDates)
	sum.ItchWakeupDays = itchWakeupDays

	todayUTC := time.Now().UTC().Format("2006-01-02")
	sum.Medications = sortFreqWithStreaks(medLabel, medDays, medEntries, todayUTC)
	sum.BodyAreas = sortFreq(areaLabel, areaDays, areaEntries)
	sum.FlareRecovery = s.computeFlareRecovery(ctx, userID)
	return sum, nil
}

func (s *Store) computeFlareRecovery(ctx context.Context, userID string) *FlareRecoveryStats {
	fromDate := time.Now().UTC().AddDate(0, 0, -180).Format("2006-01-02")
	rows, err := s.db.QueryContext(ctx, `
		SELECT local_date, AVG(skin_score)
		FROM entries
		WHERE user_id = ? AND skin_score IS NOT NULL AND local_date >= ?
		GROUP BY local_date
		ORDER BY local_date ASC`, userID, fromDate)
	if err != nil {
		return nil
	}
	defer rows.Close()

	type dayScore struct {
		date time.Time
		avg  float64
	}
	var days []dayScore
	for rows.Next() {
		var dStr string
		var avg float64
		if err := rows.Scan(&dStr, &avg); err != nil {
			return nil
		}
		dt, err := time.Parse("2006-01-02", dStr)
		if err != nil {
			continue
		}
		days = append(days, dayScore{date: dt, avg: avg})
	}
	if err := rows.Err(); err != nil || len(days) == 0 {
		return nil
	}

	type episode struct {
		start time.Time
		end   time.Time
		peak  float64
	}
	var episodes []episode
	for _, d := range days {
		if d.avg < 7.0 {
			continue
		}
		if len(episodes) == 0 || d.date.Sub(episodes[len(episodes)-1].end).Hours()/24 > 2 {
			episodes = append(episodes, episode{start: d.date, end: d.date, peak: d.avg})
		} else {
			ep := &episodes[len(episodes)-1]
			ep.end = d.date
			if d.avg > ep.peak {
				ep.peak = d.avg
			}
		}
	}

	type resolved struct {
		days int
		peak float64
	}
	var list []resolved
	for _, ep := range episodes {
		for _, d := range days {
			if !d.date.After(ep.end) {
				continue
			}
			sinceEnd := d.date.Sub(ep.end).Hours() / 24
			if sinceEnd > 21 {
				break
			}
			if d.avg <= 4.0 {
				dur := int(d.date.Sub(ep.start).Hours() / 24)
				if dur < 1 {
					dur = 1
				}
				list = append(list, resolved{days: dur, peak: ep.peak})
				break
			}
		}
	}
	if len(list) == 0 {
		return nil
	}
	if len(list) > 5 {
		list = list[len(list)-5:]
	}
	durs := make([]int, len(list))
	for i, r := range list {
		durs[i] = r.days
	}
	sort.Ints(durs)
	var median float64
	mid := len(durs) / 2
	if len(durs)%2 == 1 {
		median = float64(durs[mid])
	} else {
		median = math.Round(float64(durs[mid-1]+durs[mid]) / 2.0)
	}
	last := list[len(list)-1]
	return &FlareRecoveryStats{
		ResolvedFlares: len(list),
		TypicalDays:    median,
		LastFlareDays:  last.days,
		LastFlarePeak:  round1(last.peak),
	}
}

func sortFreqWithStreaks(labels map[string]string, daySets map[string]map[string]bool, counts map[string]int, todayUTC string) []ItemFreq {
	out := sortFreq(labels, daySets, counts)
	todayT, _ := time.Parse("2006-01-02", todayUTC)
	for i := range out {
		k := strings.ToLower(out[i].Name)
		dSet := daySets[k]
		if len(dSet) == 0 {
			continue
		}
		sorted := make([]string, 0, len(dSet))
		for d := range dSet {
			sorted = append(sorted, d)
		}
		sort.Strings(sorted)
		lastDate := sorted[len(sorted)-1]
		out[i].LastUsedDate = lastDate

		if lastT, err := time.Parse("2006-01-02", lastDate); err == nil {
			diff := int(todayT.Sub(lastT).Hours() / 24)
			if diff < 0 {
				diff = 0
			}
			out[i].DaysSinceLast = &diff
			if diff <= 1 {
				streak := 0
				cur := lastT
				for dSet[cur.Format("2006-01-02")] {
					streak++
					cur = cur.AddDate(0, 0, -1)
				}
				out[i].CurrentStreak = streak
			}
		}
	}
	return out
}

func countFlareEpisodes(sortedDates []string, flareDates map[string]bool) int {
	episodes := 0
	var prev time.Time
	hasPrev := false
	for _, d := range sortedDates {
		if !flareDates[d] {
			continue
		}
		cur, err := time.Parse("2006-01-02", d)
		if err != nil {
			continue
		}
		if !hasPrev || cur.Sub(prev).Hours()/24 > 2 {
			episodes++
		}
		prev = cur
		hasPrev = true
	}
	return episodes
}

// GetCalendarMonth aggregates daily heatmap data and flare wave counts for a YYYY-MM month.
func (s *Store) GetCalendarMonth(ctx context.Context, userID, month string) (*CalendarMonth, error) {
	month = strings.TrimSpace(month)
	if month == "" {
		month = time.Now().UTC().Format("2006-01")
	}
	firstDay, err := time.Parse("2006-01", month)
	if err != nil {
		return nil, fmt.Errorf("%w: month must be YYYY-MM", ErrInvalidInput)
	}
	lastDay := firstDay.AddDate(0, 1, -1)
	fromDate := firstDay.Format("2006-01-02")
	toDate := lastDay.Format("2006-01-02")

	entries, _, err := s.ListEntries(ctx, userID, EntryFilter{
		FromDate: fromDate,
		ToDate:   toDate,
		Limit:    500,
	})
	if err != nil {
		return nil, err
	}

	cm := &CalendarMonth{
		Month: month,
		Days:  make([]CalendarDay, 0),
	}
	if len(entries) == 0 {
		return cm, nil
	}

	byDate, dates := aggregateDays(entries, nil)
	flareDates := make(map[string]bool)
	for _, date := range dates {
		d := byDate[date]
		isFlare := d.isFlare()
		if isFlare {
			flareDates[date] = true
			cm.FlareDays++
		}
		var maxItch *int
		if d.hasItch {
			v := d.maxItch
			maxItch = &v
		}
		wokeUp := false
		photoCount := 0
		latestEntryID := ""
		latestAt := ""
		for _, e := range d.entries {
			if e.WokeUpItching != nil && *e.WokeUpItching {
				wokeUp = true
			}
			photoCount += len(e.Photos)
			if e.LoggedAt >= latestAt {
				latestAt = e.LoggedAt
				latestEntryID = e.ID
			}
		}
		cm.Days = append(cm.Days, CalendarDay{
			Date:          date,
			EntryCount:    len(d.entries),
			AvgSkinScore:  roundPtr2(d.avgSkin()),
			MaxItchScore:  maxItch,
			IsFlare:       isFlare,
			WokeUpItching: wokeUp,
			PhotoCount:    photoCount,
			LatestEntryID: latestEntryID,
		})
	}
	cm.LoggedDays = len(cm.Days)
	cm.FlareEpisodes = countFlareEpisodes(dates, flareDates)
	return cm, nil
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
