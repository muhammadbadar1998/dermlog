package store_test

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dermlog/internal/db"
	"dermlog/internal/store"
)

func openTestStore(t *testing.T) *store.Store {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "store_test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return store.New(d.SQL)
}

func intPtr(v int) *int           { return &v }
func floatPtr(v float64) *float64 { return &v }

func TestInviteOnlyAuthFlow(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	admins := map[string]bool{"owner@example.com": true}

	// Uninvited user is rejected.
	_, err := st.AuthorizeAndUpsertOAuthUser(ctx, store.OAuthIdentity{
		GoogleSub: "sub-stranger",
		Email:     "stranger@example.com",
		Name:      "Stranger",
	}, "", admins)
	if !errors.Is(err, store.ErrNotInvited) {
		t.Fatalf("expected ErrNotInvited, got %v", err)
	}

	// Bootstrap admin succeeds automatically with admin role.
	admin, err := st.AuthorizeAndUpsertOAuthUser(ctx, store.OAuthIdentity{
		GoogleSub: "sub-owner",
		Email:     "OWNER@example.com",
		Name:      "Owner",
	}, "", admins)
	if err != nil {
		t.Fatalf("admin login failed: %v", err)
	}
	if admin.Role != "admin" {
		t.Fatalf("expected admin role, got %q", admin.Role)
	}

	// Email allowlist invite works once and creates a regular user.
	if _, err := st.CreateEmailInvite(ctx, "friend@example.com", "user", "buddy", admin.ID, 24*time.Hour); err != nil {
		t.Fatalf("create email invite: %v", err)
	}
	friend, err := st.AuthorizeAndUpsertOAuthUser(ctx, store.OAuthIdentity{
		GoogleSub: "sub-friend",
		Email:     "friend@example.com",
		Name:      "Friend",
	}, "", admins)
	if err != nil {
		t.Fatalf("allowlisted user login failed: %v", err)
	}
	if friend.Role != "user" {
		t.Fatalf("expected user role, got %q", friend.Role)
	}

	// One-time invite link restricted to email rejects wrong email.
	_, tok, err := st.CreateLinkInvite(ctx, "locked@example.com", "user", "", admin.ID, time.Hour)
	if err != nil {
		t.Fatalf("create link invite: %v", err)
	}
	_, err = st.AuthorizeAndUpsertOAuthUser(ctx, store.OAuthIdentity{
		GoogleSub: "sub-wrong",
		Email:     "wrong@example.com",
	}, tok, admins)
	if !errors.Is(err, store.ErrNotInvited) {
		t.Fatalf("expected email-locked link to reject wrong email, got %v", err)
	}

	// Matching email succeeds and consumes the token.
	locked, err := st.AuthorizeAndUpsertOAuthUser(ctx, store.OAuthIdentity{
		GoogleSub: "sub-locked",
		Email:     "locked@example.com",
	}, tok, admins)
	if err != nil {
		t.Fatalf("matching email-locked link failed: %v", err)
	}

	// Reusing the same token for a new email fails.
	_, err = st.AuthorizeAndUpsertOAuthUser(ctx, store.OAuthIdentity{
		GoogleSub: "sub-reuse",
		Email:     "reuse@example.com",
	}, tok, admins)
	if !errors.Is(err, store.ErrNotInvited) {
		t.Fatalf("expected reused token to fail, got %v", err)
	}

	// Revoked invite fails.
	revInv, revTok, err := st.CreateLinkInvite(ctx, "", "user", "", admin.ID, time.Hour)
	if err != nil {
		t.Fatalf("create revoke invite: %v", err)
	}
	if err := st.RevokeInvite(ctx, revInv.ID); err != nil {
		t.Fatalf("revoke invite: %v", err)
	}
	_, err = st.AuthorizeAndUpsertOAuthUser(ctx, store.OAuthIdentity{
		GoogleSub: "sub-revoked",
		Email:     "revoked@example.com",
	}, revTok, admins)
	if !errors.Is(err, store.ErrNotInvited) {
		t.Fatalf("expected revoked invite to fail, got %v", err)
	}

	// Deactivated user loses sessions immediately and cannot sign back in.
	sessTok, err := st.CreateSession(ctx, locked.ID, "test-agent", time.Hour)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	if _, err := st.SetUserActive(ctx, locked.ID, false); err != nil {
		t.Fatalf("deactivate user: %v", err)
	}
	if _, err := st.GetUserBySessionToken(ctx, sessTok); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expected session revoked for disabled user, got %v", err)
	}
	_, err = st.AuthorizeAndUpsertOAuthUser(ctx, store.OAuthIdentity{
		GoogleSub: "sub-locked",
		Email:     "locked@example.com",
	}, "", admins)
	if !errors.Is(err, store.ErrAccountDisabled) {
		t.Fatalf("expected ErrAccountDisabled, got %v", err)
	}
}

func TestEntriesSwitchesScanBulkTagAndExport(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	user, err := st.AuthorizeAndUpsertOAuthUser(ctx, store.OAuthIdentity{
		GoogleSub: "u1", Email: "u1@example.com", Name: "User One",
	}, "", map[string]bool{"u1@example.com": true})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}

	// Create switch
	sw, err := st.CreateSwitch(ctx, user.ID, store.SwitchInput{
		Name:     "Alcohol",
		Category: "Diet",
		Color:    "#b84439",
		Keywords: []string{"wine", "beer"},
	})
	if err != nil {
		t.Fatalf("create switch: %v", err)
	}

	// Multiple timestamped entries on same day
	e1, err := st.CreateEntry(ctx, user.ID, store.EntryInput{
		LoggedAt:         "2026-12-01T09:00:00Z",
		LocalDate:        "2026-12-01",
		Notes:            "Morning check-in, dry wrists",
		SkinScore:        intPtr(7),
		MoisturizerCount: 2,
		BodyAreas:        []string{"Wrists"},
		Medications:      []string{"CeraVe"},
	})
	if err != nil {
		t.Fatalf("create e1: %v", err)
	}
	e2, err := st.CreateEntry(ctx, user.ID, store.EntryInput{
		LoggedAt:         "2026-12-01T21:00:00Z",
		LocalDate:        "2026-12-01",
		Notes:            "Had a glass of wine at dinner, mild itch",
		SkinScore:        intPtr(5),
		ItchScore:        intPtr(6),
		MoisturizerCount: 1,
		Substances:       []string{"Red Wine"},
		Source:           "agent",
	})
	if err != nil {
		t.Fatalf("create e2: %v", err)
	}
	if e1.Source != "manual" || e2.Source != "agent" {
		t.Fatalf("expected sources manual/agent, got %q/%q", e1.Source, e2.Source)
	}

	agentOnly, agentTotal, err := st.ListEntries(ctx, user.ID, store.EntryFilter{Source: "agent"})
	if err != nil || agentTotal != 1 || len(agentOnly) != 1 || agentOnly[0].ID != e2.ID {
		t.Fatalf("expected 1 agent entry, got total=%d err=%v", agentTotal, err)
	}
	manualOnly, manualTotal, err := st.ListEntries(ctx, user.ID, store.EntryFilter{Source: "manual"})
	if err != nil || manualTotal != 1 || len(manualOnly) != 1 || manualOnly[0].ID != e1.ID {
		t.Fatalf("expected 1 manual entry, got total=%d err=%v", manualTotal, err)
	}

	list, total, err := st.ListEntries(ctx, user.ID, store.EntryFilter{Query: "wine"})
	if err != nil || total != 1 || len(list) != 1 || list[0].ID != e2.ID {
		t.Fatalf("expected 1 wine entry, got total=%d len=%d err=%v", total, len(list), err)
	}

	// Scan past notes
	matches, err := st.ScanSwitchKeywords(ctx, user.ID, sw.ID, nil)
	if err != nil {
		t.Fatalf("scan keywords: %v", err)
	}
	if len(matches) != 1 || matches[0].EntryID != e2.ID {
		t.Fatalf("expected e2 match, got %+v", matches)
	}

	// Bulk tag ON
	updated, err := st.BulkSetSwitchState(ctx, user.ID, sw.ID, []string{e2.ID}, intPtr(1), "keyword")
	if err != nil || updated != 1 {
		t.Fatalf("expected 1 bulk update, got %d err=%v", updated, err)
	}

	// Verify switch counts
	swAfter, err := st.GetSwitch(ctx, user.ID, sw.ID)
	if err != nil || swAfter.OnCount != 1 {
		t.Fatalf("expected OnCount=1, got %+v err=%v", swAfter, err)
	}

	// Flip e1 OFF inline
	if err := st.SetEntrySwitch(ctx, user.ID, e1.ID, sw.ID, intPtr(0)); err != nil {
		t.Fatalf("set e1 OFF: %v", err)
	}

	// Export CSV includes dynamic switch:Alcohol column
	var buf bytes.Buffer
	if err := st.ExportCSV(ctx, user.ID, &buf); err != nil {
		t.Fatalf("export csv: %v", err)
	}
	records, err := csv.NewReader(&buf).ReadAll()
	if err != nil {
		t.Fatalf("parse csv: %v", err)
	}
	if len(records) != 3 {
		t.Fatalf("expected header + 2 rows, got %d", len(records))
	}
	header := strings.Join(records[0], ",")
	if !strings.Contains(header, "switch:Alcohol") {
		t.Fatalf("expected switch:Alcohol column in header %q", header)
	}
	if !strings.Contains(header, ",source,") {
		t.Fatalf("expected source column in header %q", header)
	}

	// Export JSON
	payload, err := st.ExportJSON(ctx, user.ID, user.Email, user.Name)
	if err != nil || len(payload.Entries) != 2 || len(payload.Switches) != 1 {
		t.Fatalf("unexpected json export: %+v err=%v", payload, err)
	}

	// Period summary (all time)
	sum, err := st.GetPeriodSummary(ctx, user.ID, 0)
	if err != nil || sum.TotalEntries != 2 || sum.LoggedDays != 1 {
		t.Fatalf("unexpected period summary: %+v err=%v", sum, err)
	}

	// Moisturizer note splitting in suggestions
	if _, err := st.CreateEntry(ctx, user.ID, store.EntryInput{
		LoggedAt:         "2026-12-02T12:00:00Z",
		LocalDate:        "2026-12-02",
		MoisturizerNotes: "CeraVe, Vaseline; Aquaphor",
	}); err != nil {
		t.Fatalf("create moisturizer entry: %v", err)
	}
	sug, err := st.GetSuggestions(ctx, user.ID)
	if err != nil {
		t.Fatalf("get suggestions: %v", err)
	}
	gotM := strings.Join(sug.MoisturizerNotes, "|")
	if gotM != "CeraVe|Vaseline|Aquaphor" {
		t.Fatalf("expected split moisturizer suggestions CeraVe|Vaseline|Aquaphor, got %q", gotM)
	}

	// Hide and unhide suggestions
	if err := st.HideSuggestion(ctx, user.ID, "moisturizer", "Vaseline"); err != nil {
		t.Fatalf("hide moisturizer: %v", err)
	}
	if err := st.HideSuggestion(ctx, user.ID, "trigger", "Dairy"); err != nil {
		t.Fatalf("hide trigger: %v", err)
	}
	sug2, err := st.GetSuggestions(ctx, user.ID)
	if err != nil {
		t.Fatalf("get suggestions after hide: %v", err)
	}
	if got := strings.Join(sug2.MoisturizerNotes, "|"); got != "CeraVe|Aquaphor" {
		t.Fatalf("expected Vaseline hidden, got %q", got)
	}
	if got := strings.Join(sug2.HiddenTriggers, "|"); got != "dairy" {
		t.Fatalf("expected dairy in hidden_triggers, got %q", got)
	}
	if err := st.UnhideSuggestion(ctx, user.ID, "moisturizer", "vaseline"); err != nil {
		t.Fatalf("unhide moisturizer: %v", err)
	}
	sug3, err := st.GetSuggestions(ctx, user.ID)
	if err != nil {
		t.Fatalf("get suggestions after unhide: %v", err)
	}
	if got := strings.Join(sug3.MoisturizerNotes, "|"); got != "CeraVe|Vaseline|Aquaphor" {
		t.Fatalf("expected Vaseline restored, got %q", got)
	}

	if err := st.ClearHiddenSuggestions(ctx, user.ID); err != nil {
		t.Fatalf("clear hidden suggestions: %v", err)
	}
	sug4, err := st.GetSuggestions(ctx, user.ID)
	if err != nil || len(sug4.HiddenTriggers) != 0 {
		t.Fatalf("expected no hidden triggers after clear, got %+v err=%v", sug4, err)
	}
	if sum.AvgMoisturizerPerDay == nil || *sum.AvgMoisturizerPerDay != 3 {
		t.Fatalf("expected 3 avg moisturizer/day, got %v", sum.AvgMoisturizerPerDay)
	}
}

func TestCalendarStreaksAndExperiments(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	user, err := st.AuthorizeAndUpsertOAuthUser(ctx, store.OAuthIdentity{
		GoogleSub: "sub-cal-1",
		Email:     "cal@example.com",
		Name:      "Cal User",
	}, "", map[string]bool{"cal@example.com": true})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}

	boolPtr := func(v bool) *bool { return &v }

	// Seed entries across a routine change started on 2026-12-10
	seed := []store.EntryInput{
		{LoggedAt: "2026-12-03T10:00:00Z", LocalDate: "2026-12-03", SkinScore: intPtr(8), ItchScore: intPtr(7), WokeUpItching: boolPtr(true), WeatherAQI: intPtr(65), WeatherPollenLevel: "High", WeatherPollenMax: floatPtr(72.5), Medications: []string{"Hydrocortisone"}},
		{LoggedAt: "2026-12-04T10:00:00Z", LocalDate: "2026-12-04", SkinScore: intPtr(7), ItchScore: intPtr(6), Medications: []string{"Hydrocortisone"}},
		{LoggedAt: "2026-12-09T10:00:00Z", LocalDate: "2026-12-09", SkinScore: intPtr(8), ItchScore: intPtr(8), Medications: []string{"Hydrocortisone"}},
		{LoggedAt: "2026-12-10T10:00:00Z", LocalDate: "2026-12-10", SkinScore: intPtr(4), ItchScore: intPtr(3), WokeUpItching: boolPtr(false), WeatherAQI: intPtr(25)},
		{LoggedAt: "2026-12-12T10:00:00Z", LocalDate: "2026-12-12", SkinScore: intPtr(2), ItchScore: intPtr(1)},
	}
	for _, s := range seed {
		if _, err := st.CreateEntry(ctx, user.ID, s); err != nil {
			t.Fatalf("seed entry %s: %v", s.LocalDate, err)
		}
	}

	// Verify roundtrip of new fields
	all, err := st.ListAllEntriesForUser(ctx, user.ID)
	if err != nil || len(all) != 5 {
		t.Fatalf("expected 5 entries, got %d err=%v", len(all), err)
	}
	if all[0].WokeUpItching == nil || !*all[0].WokeUpItching || all[0].WeatherAQI == nil || *all[0].WeatherAQI != 65 || all[0].WeatherPollenLevel != "High" {
		t.Fatalf("unexpected new field roundtrip: %+v", all[0])
	}

	// Verify calendar month and flare wave grouping (Dec 3-4 = wave 1, Dec 9 = wave 2)
	cal, err := st.GetCalendarMonth(ctx, user.ID, "2026-12")
	if err != nil {
		t.Fatalf("GetCalendarMonth: %v", err)
	}
	if cal.LoggedDays != 5 || cal.FlareDays != 3 || cal.FlareEpisodes != 2 {
		t.Fatalf("unexpected calendar stats: logged=%d flareDays=%d episodes=%d", cal.LoggedDays, cal.FlareDays, cal.FlareEpisodes)
	}
	if !cal.Days[0].WokeUpItching {
		t.Fatalf("expected WokeUpItching on 2026-12-03")
	}

	// Verify summary stats (avg AQI, itch wakeup days, flare episodes)
	sum, err := st.GetPeriodSummary(ctx, user.ID, 0)
	if err != nil {
		t.Fatalf("GetPeriodSummary: %v", err)
	}
	if sum.ItchWakeupDays != 1 || sum.FlareEpisodes != 2 {
		t.Fatalf("unexpected summary wakeup/episodes: %+v", sum)
	}
	if sum.AvgAQI == nil || *sum.AvgAQI != 45 {
		t.Fatalf("expected AvgAQI 45, got %+v", sum.AvgAQI)
	}
	if len(sum.Medications) != 1 || sum.Medications[0].LastUsedDate != "2026-12-09" {
		t.Fatalf("unexpected medication streak metadata: %+v", sum.Medications)
	}

	// Routine changes CRUD + 14-day before/after impact
	rc, err := st.CreateRoutineChange(ctx, user.ID, store.RoutineChangeInput{
		Title:     "Fragrance-free detergent",
		Category:  "Household",
		StartedOn: "2026-12-10",
		Notes:     "Switched entire laundry routine",
	})
	if err != nil {
		t.Fatalf("CreateRoutineChange: %v", err)
	}
	if rc.Impact == nil || rc.Impact.BeforeDays != 3 || rc.Impact.AfterDays != 2 {
		t.Fatalf("unexpected impact counts: %+v", rc.Impact)
	}
	if rc.Impact.SkinDelta == nil || *rc.Impact.SkinDelta >= 0 {
		t.Fatalf("expected negative (improved) skin delta, got %+v", rc.Impact)
	}

	// Update + Delete
	updated, err := st.UpdateRoutineChange(ctx, user.ID, rc.ID, store.RoutineChangeInput{
		Title:     "Free & Clear detergent",
		Category:  "Household",
		StartedOn: "2026-12-10",
		EndedOn:   "2026-12-20",
	})
	if err != nil || updated.Title != "Free & Clear detergent" || updated.EndedOn != "2026-12-20" {
		t.Fatalf("UpdateRoutineChange failed: %+v err=%v", updated, err)
	}
	if err := st.DeleteRoutineChange(ctx, user.ID, rc.ID); err != nil {
		t.Fatalf("DeleteRoutineChange failed: %v", err)
	}
	list, err := st.ListRoutineChanges(ctx, user.ID)
	if err != nil || len(list) != 0 {
		t.Fatalf("expected empty routine changes after delete, got %+v err=%v", list, err)
	}
}

func TestMultiMoodNormalizationAndFilter(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	user, err := st.AuthorizeAndUpsertOAuthUser(ctx, store.OAuthIdentity{
		GoogleSub: "sub-mood-1",
		Email:     "mood@example.com",
		Name:      "Mood User",
	}, "", map[string]bool{"mood@example.com": true})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}

	created, err := st.CreateEntry(ctx, user.ID, store.EntryInput{
		LoggedAt:  "2026-12-22T12:00:00Z",
		LocalDate: "2026-12-22",
		SkinScore: intPtr(6),
		Mood:      "Tired, Stressed; tired, ",
	})
	if err != nil {
		t.Fatalf("create entry: %v", err)
	}
	if created.Mood != "Tired, Stressed" {
		t.Fatalf("expected normalized mood %q, got %q", "Tired, Stressed", created.Mood)
	}

	res, err := st.AnalyzeSituation(ctx, user.ID, store.AnalyzeRequest{Mood: "stressed"})
	if err != nil {
		t.Fatalf("analyze situation by mood: %v", err)
	}
	if res.Matched.Days != 1 || len(res.MatchingEntries) != 1 {
		t.Fatalf("expected 1 matching day for mood=stressed, got %+v", res.Matched)
	}

	// Custom logged mood appears in suggestions and can be hidden/restored
	if _, err := st.CreateEntry(ctx, user.ID, store.EntryInput{
		LoggedAt:  "2026-12-22T14:00:00Z",
		LocalDate: "2026-12-22",
		Mood:      "Anxious",
	}); err != nil {
		t.Fatalf("create custom mood entry: %v", err)
	}
	sug, err := st.GetSuggestions(ctx, user.ID)
	if err != nil {
		t.Fatalf("get suggestions: %v", err)
	}
	hasMood := func(list []string, target string) bool {
		for _, m := range list {
			if strings.EqualFold(m, target) {
				return true
			}
		}
		return false
	}
	if !hasMood(sug.Moods, "Calm") || !hasMood(sug.Moods, "Anxious") {
		t.Fatalf("expected default Calm and custom Anxious moods, got %+v", sug.Moods)
	}
	if err := st.HideSuggestion(ctx, user.ID, "mood", "Tired"); err != nil {
		t.Fatalf("hide mood: %v", err)
	}
	sugHidden, err := st.GetSuggestions(ctx, user.ID)
	if err != nil {
		t.Fatalf("get suggestions after hide: %v", err)
	}
	if hasMood(sugHidden.Moods, "Tired") {
		t.Fatalf("expected Tired hidden from moods, got %+v", sugHidden.Moods)
	}
	if err := st.UnhideSuggestion(ctx, user.ID, "mood", "tired"); err != nil {
		t.Fatalf("unhide mood: %v", err)
	}
	sugRestored, err := st.GetSuggestions(ctx, user.ID)
	if err != nil {
		t.Fatalf("get suggestions after unhide: %v", err)
	}
	if !hasMood(sugRestored.Moods, "Tired") {
		t.Fatalf("expected Tired restored to moods, got %+v", sugRestored.Moods)
	}
}

func TestMinimalEntryBackfillAndLateEdit(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	user, err := st.AuthorizeAndUpsertOAuthUser(ctx, store.OAuthIdentity{
		GoogleSub: "sub-min-1",
		Email:     "min@example.com",
		Name:      "Min User",
	}, "", map[string]bool{"min@example.com": true})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}

	sw, err := st.CreateSwitch(ctx, user.ID, store.SwitchInput{Name: "Wool"})
	if err != nil {
		t.Fatalf("create switch: %v", err)
	}

	boolPtr := func(v bool) *bool { return &v }

	// 1. Minimal single-field entries all succeed with zero other fields.
	cases := []store.EntryInput{
		{LocalDate: "2026-12-20", Notes: "Just a quick note"},
		{LocalDate: "2026-12-20", SkinScore: intPtr(2)},
		{LocalDate: "2026-12-20", Mood: "Calm"},
		{LocalDate: "2026-12-20", Switches: map[string]int{sw.ID: 1}},
	}
	for i, c := range cases {
		if _, err := st.CreateEntry(ctx, user.ID, c); err != nil {
			t.Fatalf("minimal entry case %d failed: %v", i, err)
		}
	}

	// 2. Backfill an entry dated 45 days ago.
	oldDate := time.Now().UTC().AddDate(0, 0, -45).Format("2006-01-02")
	oldTime := oldDate + "T08:30:00Z"
	oldEntry, err := st.CreateEntry(ctx, user.ID, store.EntryInput{
		LoggedAt:      oldTime,
		LocalDate:     oldDate,
		SkinScore:     intPtr(7),
		SleepHours:    floatPtr(5.5),
		WokeUpItching: boolPtr(true),
		Mood:          "Tired",
		Notes:         "Logged weeks later",
	})
	if err != nil {
		t.Fatalf("backfill 45d-ago entry: %v", err)
	}
	if oldEntry.LocalDate != oldDate {
		t.Fatalf("expected backfilled local_date %s, got %s", oldDate, oldEntry.LocalDate)
	}

	// 3. Edit that old entry days later: change date, update notes, and clear optional fields back to nil/empty.
	movedDate := time.Now().UTC().AddDate(0, 0, -44).Format("2006-01-02")
	updated, err := st.UpdateEntry(ctx, user.ID, oldEntry.ID, store.EntryInput{
		LoggedAt:      movedDate + "T21:00:00Z",
		LocalDate:     movedDate,
		SkinScore:     nil,
		SleepHours:    nil,
		WokeUpItching: nil,
		Mood:          "",
		Notes:         "Updated date & cleared scores",
	})
	if err != nil {
		t.Fatalf("late update old entry: %v", err)
	}
	if updated.LocalDate != movedDate || updated.SkinScore != nil || updated.SleepHours != nil || updated.WokeUpItching != nil || updated.Mood != "" {
		t.Fatalf("expected cleared fields and moved date %s, got %+v", movedDate, updated)
	}
}

func TestThemeAutoIncrementMoisturizerAndFlareRecovery(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	user1, err := st.AuthorizeAndUpsertOAuthUser(ctx, store.OAuthIdentity{
		GoogleSub: "sub-ux-1",
		Email:     "ux1@example.com",
		Name:      "UX User",
	}, "", map[string]bool{"ux1@example.com": true})
	if err != nil {
		t.Fatalf("create user1: %v", err)
	}
	user2, err := st.AuthorizeAndUpsertOAuthUser(ctx, store.OAuthIdentity{
		GoogleSub: "sub-ux-2",
		Email:     "ux2@example.com",
		Name:      "Other User",
	}, "", map[string]bool{"ux2@example.com": true})
	if err != nil {
		t.Fatalf("create user2: %v", err)
	}

	// Theme 'auto' allowed, invalid rejected.
	updatedUser, err := st.UpdateUserTheme(ctx, user1.ID, "auto")
	if err != nil || updatedUser.Theme != "auto" {
		t.Fatalf("expected theme=auto, got user=%+v err=%v", updatedUser, err)
	}
	if _, err := st.UpdateUserTheme(ctx, user1.ID, "purple"); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for invalid theme, got %v", err)
	}

	// Increment moisturizer: +1, -1, floor at 0, cap at 99, wrong-user ErrNotFound.
	today := time.Now().UTC().Format("2006-01-02")
	entry, err := st.CreateEntry(ctx, user1.ID, store.EntryInput{LocalDate: today, MoisturizerCount: 0})
	if err != nil {
		t.Fatalf("create entry: %v", err)
	}
	if e, err := st.IncrementEntryMoisturizer(ctx, user1.ID, entry.ID, -1); err != nil || e.MoisturizerCount != 0 {
		t.Fatalf("expected floor at 0, got %+v err=%v", e, err)
	}
	if e, err := st.IncrementEntryMoisturizer(ctx, user1.ID, entry.ID, 0); err != nil || e.MoisturizerCount != 1 {
		t.Fatalf("expected default delta=1 -> count=1, got %+v err=%v", e, err)
	}
	if _, err := st.IncrementEntryMoisturizer(ctx, user2.ID, entry.ID, 1); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for wrong user, got %v", err)
	}
	if _, err := st.IncrementEntryMoisturizer(ctx, user1.ID, entry.ID, 5); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for delta=5, got %v", err)
	}
	if _, err := st.UpdateEntry(ctx, user1.ID, entry.ID, store.EntryInput{LocalDate: today, MoisturizerCount: 99}); err != nil {
		t.Fatalf("set count=99: %v", err)
	}
	if e, err := st.IncrementEntryMoisturizer(ctx, user1.ID, entry.ID, 1); err != nil || e.MoisturizerCount != 99 {
		t.Fatalf("expected cap at 99, got %+v err=%v", e, err)
	}

	// Flare recovery stats: 2 resolved flares (3d, 5d) and 1 ongoing flare ignored.
	addDay := func(daysAgo, score int) {
		d := time.Now().UTC().AddDate(0, 0, -daysAgo).Format("2006-01-02")
		if _, err := st.CreateEntry(ctx, user1.ID, store.EntryInput{
			LoggedAt:  d + "T12:00:00Z",
			LocalDate: d,
			SkinScore: intPtr(score),
		}); err != nil {
			t.Fatalf("add day -%d: %v", daysAgo, err)
		}
	}
	// Resolved flare 1: daysAgo 30 (8) -> 29 (7) -> 27 (3) => duration 3 days, peak 8
	addDay(30, 8)
	addDay(29, 7)
	addDay(27, 3)
	// Resolved flare 2: daysAgo 15 (9) -> 13 (8) -> 10 (4) => duration 5 days, peak 9
	addDay(15, 9)
	addDay(13, 8)
	addDay(10, 4)
	// Ongoing flare: daysAgo 1 (8) -> today (8), not yet settled
	addDay(1, 8)
	addDay(0, 8)

	sum, err := st.GetPeriodSummary(ctx, user1.ID, 14)
	if err != nil {
		t.Fatalf("get period summary: %v", err)
	}
	if sum.FlareRecovery == nil {
		t.Fatalf("expected FlareRecovery to be populated")
	}
	if sum.FlareRecovery.ResolvedFlares != 2 {
		t.Fatalf("expected 2 resolved flares, got %+v", sum.FlareRecovery)
	}
	if sum.FlareRecovery.LastFlareDays != 5 || sum.FlareRecovery.TypicalDays != 4 || sum.FlareRecovery.LastFlarePeak != 9 {
		t.Fatalf("unexpected recovery stats: %+v", sum.FlareRecovery)
	}
}
