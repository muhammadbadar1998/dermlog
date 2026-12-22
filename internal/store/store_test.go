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
