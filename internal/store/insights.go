package store

import (
	"context"
	"math"
	"sort"
	"strings"
	"time"
)

// AnalyzeRequest defines a combination of custom switches and built-in filters
// to compare matching days against baseline days (with optional lag days).
type AnalyzeRequest struct {
	SwitchFilters         map[string]string `json:"switch_filters"` // switch_id -> "on" | "off"
	IncludeKeywordMatches bool              `json:"include_keyword_matches"`
	MinMoisturizer        *int              `json:"min_moisturizer"`
	MaxMoisturizer        *int              `json:"max_moisturizer"`
	MinSleep              *float64          `json:"min_sleep"`
	MaxSleep              *float64          `json:"max_sleep"`
	MaxHumidity           *int              `json:"max_humidity"`
	Medication            string            `json:"medication"`
	Substance             string            `json:"substance"`
	BodyArea              string            `json:"body_area"`
	Mood                  string            `json:"mood"`
	Keyword               string            `json:"keyword"`
	FromDate              string            `json:"from_date"`
	ToDate                string            `json:"to_date"`
	LagDays               int               `json:"lag_days"`
}

// GroupStats summarizes outcome metrics for a cohort of days.
type GroupStats struct {
	Days           int      `json:"days"`
	OutcomeDays    int      `json:"outcome_days"`
	AvgSkinScore   *float64 `json:"avg_skin_score"`
	AvgItchScore   *float64 `json:"avg_itch_score"`
	AvgRedness     *float64 `json:"avg_redness_score"`
	AvgDryness     *float64 `json:"avg_dryness_score"`
	FlareRatePct   *float64 `json:"flare_rate_pct"`
	AvgMoisturizer *float64 `json:"avg_moisturizer"`
}

// MetricDeltas holds (Matched - Baseline) differences.
type MetricDeltas struct {
	SkinScore    *float64 `json:"skin_score"`
	ItchScore    *float64 `json:"itch_score"`
	RednessScore *float64 `json:"redness_score"`
	DrynessScore *float64 `json:"dryness_score"`
	FlareRatePct *float64 `json:"flare_rate_pct"`
}

// TimelinePoint represents one day on the insights chart.
type TimelinePoint struct {
	Date           string   `json:"date"`
	AvgSkinScore   *float64 `json:"avg_skin_score"`
	AvgItchScore   *float64 `json:"avg_itch_score"`
	AvgRedness     *float64 `json:"avg_redness_score"`
	AvgDryness     *float64 `json:"avg_dryness_score"`
	MoisturizerSum int      `json:"moisturizer_sum"`
	Matched        bool     `json:"matched"`
	EntryCount     int      `json:"entry_count"`
}

// AnalyzeResult is the response returned by AnalyzeSituation.
type AnalyzeResult struct {
	LagDays         int             `json:"lag_days"`
	TotalDays       int             `json:"total_days"`
	Matched         GroupStats      `json:"matched"`
	Baseline        GroupStats      `json:"baseline"`
	ExplicitOff     *GroupStats     `json:"explicit_off,omitempty"`
	Deltas          MetricDeltas    `json:"deltas"`
	Timeline        []TimelinePoint `json:"timeline"`
	MatchingEntries []Entry         `json:"matching_entries"`
}

// SwitchImpact summarizes a single switch's correlation with skin outcomes.
type SwitchImpact struct {
	SwitchID    string   `json:"switch_id"`
	Name        string   `json:"name"`
	Category    string   `json:"category"`
	Color       string   `json:"color"`
	OnDays      int      `json:"on_days"`
	OtherDays   int      `json:"other_days"`
	OnAvgSkin   *float64 `json:"on_avg_skin"`
	OffAvgSkin  *float64 `json:"other_avg_skin"`
	SkinDelta   *float64 `json:"skin_delta"`
	OnAvgItch   *float64 `json:"on_avg_itch"`
	OffAvgItch  *float64 `json:"other_avg_itch"`
	ItchDelta   *float64 `json:"itch_delta"`
	OnFlarePct  *float64 `json:"on_flare_pct"`
	OffFlarePct *float64 `json:"other_flare_pct"`
}

type daySummary struct {
	date            string
	entries         []Entry
	onSwitches      map[string]bool
	offSwitches     map[string]bool
	keywordSwitches map[string]bool
	moisturizerSum  int
	sleepSum        float64
	sleepCount      int
	humiditySum     float64
	humidityCount   int
	skinSum         float64
	skinCount       int
	itchSum         float64
	itchCount       int
	maxItch         int
	hasItch         bool
	rednessSum      float64
	rednessCount    int
	drynessSum      float64
	drynessCount    int
	meds            map[string]bool
	substances      map[string]bool
	bodyAreas       map[string]bool
	moods           map[string]bool
	searchTextLower string
}

func (d *daySummary) avgSkin() *float64 {
	if d.skinCount == 0 {
		return nil
	}
	v := d.skinSum / float64(d.skinCount)
	return &v
}

func (d *daySummary) avgItch() *float64 {
	if d.itchCount == 0 {
		return nil
	}
	v := d.itchSum / float64(d.itchCount)
	return &v
}

func (d *daySummary) avgRedness() *float64 {
	if d.rednessCount == 0 {
		return nil
	}
	v := d.rednessSum / float64(d.rednessCount)
	return &v
}

func (d *daySummary) avgDryness() *float64 {
	if d.drynessCount == 0 {
		return nil
	}
	v := d.drynessSum / float64(d.drynessCount)
	return &v
}

func (d *daySummary) avgSleep() *float64 {
	if d.sleepCount == 0 {
		return nil
	}
	v := d.sleepSum / float64(d.sleepCount)
	return &v
}

func (d *daySummary) avgHumidity() *float64 {
	if d.humidityCount == 0 {
		return nil
	}
	v := d.humiditySum / float64(d.humidityCount)
	return &v
}

func (d *daySummary) hasOutcome() bool {
	return d.skinCount > 0 || d.itchCount > 0 || d.rednessCount > 0 || d.drynessCount > 0
}

func (d *daySummary) isFlare() bool {
	if d.skinCount > 0 && (d.skinSum/float64(d.skinCount)) >= 7.0 {
		return true
	}
	if d.hasItch && d.maxItch >= 7 {
		return true
	}
	return false
}

func aggregateDays(entries []Entry, switches []Switch) (map[string]*daySummary, []string) {
	byDate := make(map[string]*daySummary)
	var textParts = make(map[string][]string)

	for _, e := range entries {
		d, ok := byDate[e.LocalDate]
		if !ok {
			d = &daySummary{
				date:            e.LocalDate,
				onSwitches:      make(map[string]bool),
				offSwitches:     make(map[string]bool),
				keywordSwitches: make(map[string]bool),
				meds:            make(map[string]bool),
				substances:      make(map[string]bool),
				bodyAreas:       make(map[string]bool),
				moods:           make(map[string]bool),
			}
			byDate[e.LocalDate] = d
		}
		d.entries = append(d.entries, e)
		d.moisturizerSum += e.MoisturizerCount
		if e.SleepHours != nil {
			d.sleepSum += *e.SleepHours
			d.sleepCount++
		}
		if e.WeatherHumidity != nil {
			d.humiditySum += float64(*e.WeatherHumidity)
			d.humidityCount++
		}
		if e.SkinScore != nil {
			d.skinSum += float64(*e.SkinScore)
			d.skinCount++
		}
		if e.ItchScore != nil {
			d.itchSum += float64(*e.ItchScore)
			d.itchCount++
			if !d.hasItch || *e.ItchScore > d.maxItch {
				d.maxItch = *e.ItchScore
				d.hasItch = true
			}
		}
		if e.RednessScore != nil {
			d.rednessSum += float64(*e.RednessScore)
			d.rednessCount++
		}
		if e.DrynessScore != nil {
			d.drynessSum += float64(*e.DrynessScore)
			d.drynessCount++
		}
		for _, m := range e.Medications {
			d.meds[strings.ToLower(m)] = true
		}
		for _, sub := range e.Substances {
			d.substances[strings.ToLower(sub)] = true
		}
		for _, area := range e.BodyAreas {
			d.bodyAreas[strings.ToLower(area)] = true
		}
		for _, m := range splitMoods(e.Mood) {
			d.moods[strings.ToLower(m)] = true
		}
		for swID, state := range e.Switches {
			if state == 1 {
				d.onSwitches[swID] = true
			} else if state == 0 {
				d.offSwitches[swID] = true
			}
		}
		textParts[e.LocalDate] = append(textParts[e.LocalDate], entrySearchText(e))
	}

	dates := make([]string, 0, len(byDate))
	for date, d := range byDate {
		d.searchTextLower = strings.ToLower(strings.Join(textParts[date], " "))
		for _, sw := range switches {
			for _, kw := range sw.Keywords {
				lkw := strings.ToLower(strings.TrimSpace(kw))
				if lkw != "" && strings.Contains(d.searchTextLower, lkw) {
					d.keywordSwitches[sw.ID] = true
					break
				}
			}
		}
		dates = append(dates, date)
	}
	sort.Strings(dates)
	return byDate, dates
}

func addDays(localDate string, delta int) string {
	if delta == 0 {
		return localDate
	}
	t, err := time.Parse("2006-01-02", localDate)
	if err != nil {
		return localDate
	}
	return t.AddDate(0, 0, delta).Format("2006-01-02")
}

func dayMatchesSwitch(d *daySummary, switchID, mode string, includeKeywords bool) bool {
	switch strings.ToLower(mode) {
	case "on":
		if d.onSwitches[switchID] {
			return true
		}
		if includeKeywords && !d.offSwitches[switchID] && d.keywordSwitches[switchID] {
			return true
		}
		return false
	case "off":
		return d.offSwitches[switchID]
	default:
		return true
	}
}

func dayMatchesRequest(d *daySummary, req AnalyzeRequest) bool {
	for swID, mode := range req.SwitchFilters {
		mode = strings.ToLower(strings.TrimSpace(mode))
		if mode != "on" && mode != "off" {
			continue
		}
		if !dayMatchesSwitch(d, swID, mode, req.IncludeKeywordMatches) {
			return false
		}
	}
	if req.MinMoisturizer != nil && d.moisturizerSum < *req.MinMoisturizer {
		return false
	}
	if req.MaxMoisturizer != nil && d.moisturizerSum > *req.MaxMoisturizer {
		return false
	}
	if req.MinSleep != nil {
		sl := d.avgSleep()
		if sl == nil || *sl < *req.MinSleep {
			return false
		}
	}
	if req.MaxSleep != nil {
		sl := d.avgSleep()
		if sl == nil || *sl > *req.MaxSleep {
			return false
		}
	}
	if req.MaxHumidity != nil {
		hum := d.avgHumidity()
		if hum == nil || *hum > float64(*req.MaxHumidity) {
			return false
		}
	}
	if med := strings.ToLower(strings.TrimSpace(req.Medication)); med != "" {
		found := false
		for m := range d.meds {
			if strings.Contains(m, med) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if sub := strings.ToLower(strings.TrimSpace(req.Substance)); sub != "" {
		found := false
		for s := range d.substances {
			if strings.Contains(s, sub) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if area := strings.ToLower(strings.TrimSpace(req.BodyArea)); area != "" {
		if !d.bodyAreas[area] {
			return false
		}
	}
	if mood := strings.ToLower(strings.TrimSpace(req.Mood)); mood != "" {
		if !d.moods[mood] {
			return false
		}
	}
	if kw := strings.ToLower(strings.TrimSpace(req.Keyword)); kw != "" {
		if !strings.Contains(d.searchTextLower, kw) {
			return false
		}
	}
	return true
}

type statsAccumulator struct {
	days           int
	outcomeDays    int
	skinSum        float64
	skinCount      int
	itchSum        float64
	itchCount      int
	rednessSum     float64
	rednessCount   int
	drynessSum     float64
	drynessCount   int
	flareCount     int
	moisturizerSum float64
}

func (a *statsAccumulator) add(conditionDay, outcomeDay *daySummary) {
	a.days++
	a.moisturizerSum += float64(conditionDay.moisturizerSum)
	if outcomeDay == nil || !outcomeDay.hasOutcome() {
		return
	}
	a.outcomeDays++
	if v := outcomeDay.avgSkin(); v != nil {
		a.skinSum += *v
		a.skinCount++
	}
	if v := outcomeDay.avgItch(); v != nil {
		a.itchSum += *v
		a.itchCount++
	}
	if v := outcomeDay.avgRedness(); v != nil {
		a.rednessSum += *v
		a.rednessCount++
	}
	if v := outcomeDay.avgDryness(); v != nil {
		a.drynessSum += *v
		a.drynessCount++
	}
	if outcomeDay.isFlare() {
		a.flareCount++
	}
}

func (a *statsAccumulator) finalize() GroupStats {
	gs := GroupStats{
		Days:        a.days,
		OutcomeDays: a.outcomeDays,
	}
	if a.days > 0 {
		m := round2(a.moisturizerSum / float64(a.days))
		gs.AvgMoisturizer = &m
	}
	if a.skinCount > 0 {
		v := round2(a.skinSum / float64(a.skinCount))
		gs.AvgSkinScore = &v
	}
	if a.itchCount > 0 {
		v := round2(a.itchSum / float64(a.itchCount))
		gs.AvgItchScore = &v
	}
	if a.rednessCount > 0 {
		v := round2(a.rednessSum / float64(a.rednessCount))
		gs.AvgRedness = &v
	}
	if a.drynessCount > 0 {
		v := round2(a.drynessSum / float64(a.drynessCount))
		gs.AvgDryness = &v
	}
	if a.outcomeDays > 0 {
		v := round1(float64(a.flareCount) * 100.0 / float64(a.outcomeDays))
		gs.FlareRatePct = &v
	}
	return gs
}

func diffPtr(a, b *float64) *float64 {
	if a == nil || b == nil {
		return nil
	}
	v := round2(*a - *b)
	return &v
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

func roundPtr2(p *float64) *float64 {
	if p == nil {
		return nil
	}
	v := round2(*p)
	return &v
}

// AnalyzeSituation compares days matching the requested switch/filter combination
// against non-matching baseline days, aligned by lag_days (0=same day, 1=next day, 2=+2 days).
func (s *Store) AnalyzeSituation(ctx context.Context, userID string, req AnalyzeRequest) (*AnalyzeResult, error) {
	if req.LagDays < 0 {
		req.LagDays = 0
	}
	if req.LagDays > 3 {
		req.LagDays = 3
	}

	entries, err := s.ListAllEntriesForUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	switches, err := s.ListSwitches(ctx, userID, true)
	if err != nil {
		return nil, err
	}

	allByDate, allDates := aggregateDays(entries, switches)

	fromDate := strings.TrimSpace(req.FromDate)
	toDate := strings.TrimSpace(req.ToDate)

	// Detect if a single switch filter is active so we can also surface ExplicitOff stats.
	var singleSwitchID string
	activeSwitchCount := 0
	for swID, mode := range req.SwitchFilters {
		m := strings.ToLower(strings.TrimSpace(mode))
		if m == "on" || m == "off" {
			activeSwitchCount++
			singleSwitchID = swID
		}
	}
	if activeSwitchCount != 1 {
		singleSwitchID = ""
	}

	var matchedAcc, baselineAcc, explicitOffAcc statsAccumulator
	matchedDates := make(map[string]bool)
	matchingEntries := make([]Entry, 0)
	timeline := make([]TimelinePoint, 0)

	for _, date := range allDates {
		if fromDate != "" && date < fromDate {
			continue
		}
		if toDate != "" && date > toDate {
			continue
		}
		condDay := allByDate[date]
		outcomeDate := addDays(date, req.LagDays)
		outcomeDay := allByDate[outcomeDate]

		matched := dayMatchesRequest(condDay, req)
		if matched {
			matchedDates[date] = true
			matchedAcc.add(condDay, outcomeDay)
			matchingEntries = append(matchingEntries, condDay.entries...)
		} else {
			baselineAcc.add(condDay, outcomeDay)
		}
		if singleSwitchID != "" && condDay.offSwitches[singleSwitchID] {
			explicitOffAcc.add(condDay, outcomeDay)
		}

		timeline = append(timeline, TimelinePoint{
			Date:           date,
			AvgSkinScore:   roundPtr2(condDay.avgSkin()),
			AvgItchScore:   roundPtr2(condDay.avgItch()),
			AvgRedness:     roundPtr2(condDay.avgRedness()),
			AvgDryness:     roundPtr2(condDay.avgDryness()),
			MoisturizerSum: condDay.moisturizerSum,
			Matched:        matched,
			EntryCount:     len(condDay.entries),
		})
	}

	// Sort matching entries newest first and cap at 200 for UI responsiveness.
	sort.Slice(matchingEntries, func(i, j int) bool {
		if matchingEntries[i].LoggedAt == matchingEntries[j].LoggedAt {
			return matchingEntries[i].CreatedAt > matchingEntries[j].CreatedAt
		}
		return matchingEntries[i].LoggedAt > matchingEntries[j].LoggedAt
	})
	if len(matchingEntries) > 200 {
		matchingEntries = matchingEntries[:200]
	}

	matchedStats := matchedAcc.finalize()
	baselineStats := baselineAcc.finalize()
	var explicitOffStats *GroupStats
	if singleSwitchID != "" && explicitOffAcc.days > 0 {
		eo := explicitOffAcc.finalize()
		explicitOffStats = &eo
	}

	return &AnalyzeResult{
		LagDays:     req.LagDays,
		TotalDays:   len(timeline),
		Matched:     matchedStats,
		Baseline:    baselineStats,
		ExplicitOff: explicitOffStats,
		Deltas: MetricDeltas{
			SkinScore:    diffPtr(matchedStats.AvgSkinScore, baselineStats.AvgSkinScore),
			ItchScore:    diffPtr(matchedStats.AvgItchScore, baselineStats.AvgItchScore),
			RednessScore: diffPtr(matchedStats.AvgRedness, baselineStats.AvgRedness),
			DrynessScore: diffPtr(matchedStats.AvgDryness, baselineStats.AvgDryness),
			FlareRatePct: diffPtr(matchedStats.FlareRatePct, baselineStats.FlareRatePct),
		},
		Timeline:        timeline,
		MatchingEntries: matchingEntries,
	}, nil
}

// RankSwitches evaluates every non-archived switch independently and returns
// correlations sorted by largest absolute skin-score delta first.
func (s *Store) RankSwitches(ctx context.Context, userID string, lagDays, lookbackDays int, includeKeywords bool) ([]SwitchImpact, error) {
	if lagDays < 0 {
		lagDays = 0
	}
	if lagDays > 3 {
		lagDays = 3
	}

	entries, err := s.ListAllEntriesForUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	switches, err := s.ListSwitches(ctx, userID, false)
	if err != nil {
		return nil, err
	}

	allByDate, allDates := aggregateDays(entries, switches)
	fromDate := ""
	if lookbackDays > 0 {
		fromDate = time.Now().UTC().AddDate(0, 0, -lookbackDays).Format("2006-01-02")
	}

	results := make([]SwitchImpact, 0, len(switches))
	for _, sw := range switches {
		var onAcc, otherAcc statsAccumulator
		for _, date := range allDates {
			if fromDate != "" && date < fromDate {
				continue
			}
			condDay := allByDate[date]
			outcomeDay := allByDate[addDays(date, lagDays)]
			if dayMatchesSwitch(condDay, sw.ID, "on", includeKeywords) {
				onAcc.add(condDay, outcomeDay)
			} else {
				otherAcc.add(condDay, outcomeDay)
			}
		}
		onStats := onAcc.finalize()
		otherStats := otherAcc.finalize()
		results = append(results, SwitchImpact{
			SwitchID:    sw.ID,
			Name:        sw.Name,
			Category:    sw.Category,
			Color:       sw.Color,
			OnDays:      onStats.Days,
			OtherDays:   otherStats.Days,
			OnAvgSkin:   onStats.AvgSkinScore,
			OffAvgSkin:  otherStats.AvgSkinScore,
			SkinDelta:   diffPtr(onStats.AvgSkinScore, otherStats.AvgSkinScore),
			OnAvgItch:   onStats.AvgItchScore,
			OffAvgItch:  otherStats.AvgItchScore,
			ItchDelta:   diffPtr(onStats.AvgItchScore, otherStats.AvgItchScore),
			OnFlarePct:  onStats.FlareRatePct,
			OffFlarePct: otherStats.FlareRatePct,
		})
	}

	sort.Slice(results, func(i, j int) bool {
		var ai, aj float64
		if results[i].SkinDelta != nil {
			ai = math.Abs(*results[i].SkinDelta)
		}
		if results[j].SkinDelta != nil {
			aj = math.Abs(*results[j].SkinDelta)
		}
		if ai != aj {
			return ai > aj
		}
		return results[i].OnDays > results[j].OnDays
	})
	return results, nil
}
