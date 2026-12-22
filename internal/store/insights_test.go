package store_test

import (
	"context"
	"math"
	"testing"

	"dermlog/internal/store"
)

func TestInsightsLagAndSwitchCombinations(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	user, err := st.AuthorizeAndUpsertOAuthUser(ctx, store.OAuthIdentity{
		GoogleSub: "ins1", Email: "ins@example.com", Name: "Insights User",
	}, "", map[string]bool{"ins@example.com": true})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}

	swDairy, err := st.CreateSwitch(ctx, user.ID, store.SwitchInput{
		Name: "Dairy", Keywords: []string{"cheese", "milk"},
	})
	if err != nil {
		t.Fatalf("create dairy switch: %v", err)
	}
	swCold, err := st.CreateSwitch(ctx, user.ID, store.SwitchInput{
		Name: "Cold Shower",
	})
	if err != nil {
		t.Fatalf("create cold shower switch: %v", err)
	}

	// Day 1: Dairy ON (manual), skin 8 today -> Day 2 drops to skin 3, itch 8 (lag +1 day flare!)
	// Day 2: Dairy OFF, Cold Shower ON, skin 3, itch 8
	// Day 3: Keyword-only "ate cheese", skin 8 -> Day 4 drops to skin 4
	// Day 4: No switches, skin 4
	seed := []store.EntryInput{
		{
			LoggedAt: "2026-12-01T18:00:00Z", LocalDate: "2026-12-01",
			Notes: "Good day", SkinScore: intPtr(8), ItchScore: intPtr(2),
			MoisturizerCount: 3, SleepHours: floatPtr(8),
			Switches: map[string]int{swDairy.ID: 1},
		},
		{
			LoggedAt: "2026-12-02T18:00:00Z", LocalDate: "2026-12-02",
			Notes: "Flare day", SkinScore: intPtr(3), ItchScore: intPtr(8),
			MoisturizerCount: 4, SleepHours: floatPtr(5.5),
			Switches: map[string]int{swDairy.ID: 0, swCold.ID: 1},
		},
		{
			LoggedAt: "2026-12-03T18:00:00Z", LocalDate: "2026-12-03",
			Notes: "Ate cheese at lunch", SkinScore: intPtr(8), ItchScore: intPtr(1),
			MoisturizerCount: 2, SleepHours: floatPtr(7.5),
		},
		{
			LoggedAt: "2026-12-04T18:00:00Z", LocalDate: "2026-12-04",
			Notes: "Mild flare", SkinScore: intPtr(4), ItchScore: intPtr(6),
			MoisturizerCount: 2, SleepHours: floatPtr(6),
		},
	}
	for _, in := range seed {
		if _, err := st.CreateEntry(ctx, user.ID, in); err != nil {
			t.Fatalf("seed entry %s: %v", in.LocalDate, err)
		}
	}

	// Same-day Dairy ON (manual only) -> Day 1 only (skin 8 vs other avg (3+8+4)/3 = 5)
	res0, err := st.AnalyzeSituation(ctx, user.ID, store.AnalyzeRequest{
		SwitchFilters:         map[string]string{swDairy.ID: "on"},
		IncludeKeywordMatches: false,
		LagDays:               0,
	})
	if err != nil {
		t.Fatalf("analyze lag 0: %v", err)
	}
	if res0.Matched.Days != 1 || res0.Matched.AvgSkinScore == nil || *res0.Matched.AvgSkinScore != 8 {
		t.Fatalf("unexpected lag 0 matched stats: %+v", res0.Matched)
	}
	if res0.ExplicitOff == nil || res0.ExplicitOff.Days != 1 || *res0.ExplicitOff.AvgSkinScore != 3 {
		t.Fatalf("unexpected explicit off stats: %+v", res0.ExplicitOff)
	}

	// Lag +1 day WITH keyword matches -> matches Day 1 (outcome Day 2: skin 3) and Day 3 (outcome Day 4: skin 4)
	// Avg matched outcome skin = 3.5!
	res1, err := st.AnalyzeSituation(ctx, user.ID, store.AnalyzeRequest{
		SwitchFilters:         map[string]string{swDairy.ID: "on"},
		IncludeKeywordMatches: true,
		LagDays:               1,
	})
	if err != nil {
		t.Fatalf("analyze lag 1: %v", err)
	}
	if res1.Matched.Days != 2 || res1.Matched.OutcomeDays != 2 {
		t.Fatalf("expected 2 matched outcome days, got %+v", res1.Matched)
	}
	if math.Abs(*res1.Matched.AvgSkinScore-3.5) > 0.01 {
		t.Fatalf("expected lag +1 avg skin 3.5, got %v", *res1.Matched.AvgSkinScore)
	}

	// Rank switches at lag +1 with keywords
	ranking, err := st.RankSwitches(ctx, user.ID, 1, 0, true)
	if err != nil {
		t.Fatalf("rank switches: %v", err)
	}
	if len(ranking) != 2 {
		t.Fatalf("expected 2 switches in ranking, got %d", len(ranking))
	}
	// Find Dairy and Cold Shower
	foundDairy := false
	for _, r := range ranking {
		if r.SwitchID == swDairy.ID {
			foundDairy = true
			if r.SkinDelta == nil || *r.SkinDelta >= 0 {
				t.Fatalf("expected negative skin delta for Dairy at lag+1, got %+v", r)
			}
		}
	}
	if !foundDairy {
		t.Fatal("Dairy switch missing from ranking")
	}

	// Humidity filter (seed one dry day and match max_humidity=40)
	dryHum := 32
	if _, err := st.CreateEntry(ctx, user.ID, store.EntryInput{
		LoggedAt: "2026-12-05T18:00:00Z", LocalDate: "2026-12-05",
		Notes: "Dry winter air", SkinScore: intPtr(3), WeatherHumidity: &dryHum,
	}); err != nil {
		t.Fatalf("seed dry day: %v", err)
	}
	maxH := 40
	dryRes, err := st.AnalyzeSituation(ctx, user.ID, store.AnalyzeRequest{MaxHumidity: &maxH})
	if err != nil || dryRes.Matched.Days != 1 || dryRes.Matched.AvgSkinScore == nil || *dryRes.Matched.AvgSkinScore != 3 {
		t.Fatalf("unexpected max_humidity result: %+v err=%v", dryRes, err)
	}
}
