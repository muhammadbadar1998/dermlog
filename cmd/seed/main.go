package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log/slog"
	"math"
	"math/rand"
	"os"
	"strings"
	"time"

	"dermlog/internal/config"
	"dermlog/internal/db"
	"dermlog/internal/photos"
	"dermlog/internal/store"
)

func main() {
	reset := flag.Bool("reset", false, "Delete existing entries, switches, experiments, and photos for the target dev user before seeding")
	emailFlag := flag.String("email", "", "Target dev user email (defaults to first ADMIN_EMAILS)")
	flag.Parse()

	cfg, err := config.Load()
	if err != nil {
		slog.Error("load config", "err", err)
		os.Exit(1)
	}
	if !cfg.DevAuthEnabled || !cfg.IsLocalhost() {
		slog.Error("refusing to seed: requires DEV_AUTH_ENABLED=true and localhost BASE_URL",
			"dev_auth", cfg.DevAuthEnabled, "base_url", cfg.BaseURL)
		os.Exit(1)
	}

	targetEmail := strings.ToLower(strings.TrimSpace(*emailFlag))
	if targetEmail == "" {
		targetEmail = strings.ToLower(strings.TrimSpace(cfg.FirstAdminEmail))
	}
	if targetEmail == "" {
		slog.Error("no target email configured; pass --email or set ADMIN_EMAILS")
		os.Exit(1)
	}

	database, err := db.Open(cfg.DBPath)
	if err != nil {
		slog.Error("open database", "err", err)
		os.Exit(1)
	}
	defer func() { _ = database.Close() }()

	st := store.New(database.SQL)
	photoStore, err := photos.NewStorage(cfg.UploadsDir, cfg.PhotoEncryptionKey)
	if err != nil {
		slog.Error("init photo storage", "err", err)
		os.Exit(1)
	}

	ctx := context.Background()
	sum := sha256.Sum256([]byte("dev:" + targetEmail))
	devSub := "dev_" + hex.EncodeToString(sum[:12])
	localName, _, _ := strings.Cut(targetEmail, "@")

	admins := map[string]bool{}
	for k, v := range cfg.AdminEmails {
		admins[k] = v
	}
	admins[targetEmail] = true

	user, err := st.AuthorizeAndUpsertOAuthUser(ctx, store.OAuthIdentity{
		GoogleSub: devSub,
		Email:     targetEmail,
		Name:      localName,
	}, "", admins)
	if err != nil {
		slog.Error("upsert dev user", "err", err)
		os.Exit(1)
	}

	lat, lon := 43.65, -79.38
	if _, err := st.UpdateUserWeatherLocation(ctx, user.ID, "Toronto, Ontario, Canada", &lat, &lon); err != nil {
		slog.Error("set weather location", "err", err)
		os.Exit(1)
	}

	if *reset {
		if err := resetUserData(ctx, database, st, photoStore, user.ID); err != nil {
			slog.Error("reset user data", "err", err)
			os.Exit(1)
		}
	}

	rng := rand.New(rand.NewSource(42))

	// 1. Create 6 custom triggers (switches)
	switchDefs := []store.SwitchInput{
		{Name: "Dairy", Category: "Diet", Description: "Milk, cheese, yogurt, or ice cream", Color: "#b84439", Keywords: []string{"dairy", "milk", "cheese", "latte", "ice cream"}},
		{Name: "Hot Shower", Category: "Routine", Description: "Very hot or long shower", Color: "#c47b27", Keywords: []string{"hot shower", "steam", "scalding"}},
		{Name: "Stress", Category: "Lifestyle", Description: "High work/life stress day", Color: "#7c5cbf", Keywords: []string{"stress", "deadline", "anxious", "tense"}},
		{Name: "Alcohol", Category: "Diet", Description: "Wine, beer, or cocktails", Color: "#8c5a3c", Keywords: []string{"wine", "beer", "alcohol", "drink"}},
		{Name: "Humidifier", Category: "Environment", Description: "Bedroom humidifier running overnight", Color: "#2a6f5b", Keywords: []string{"humidifier", "mist"}},
		{Name: "Cold Wind", Category: "Environment", Description: "Outdoor exposure to dry winter wind", Color: "#3a7ca5", Keywords: []string{"wind", "freezing", "cold air"}},
	}

	existingSwitches, _ := st.ListSwitches(ctx, user.ID, true)
	swIDs := map[string]string{}
	for _, s := range existingSwitches {
		swIDs[strings.ToLower(s.Name)] = s.ID
	}
	createdSwitches := 0
	for _, def := range switchDefs {
		if _, ok := swIDs[strings.ToLower(def.Name)]; ok {
			continue
		}
		sw, err := st.CreateSwitch(ctx, user.ID, def)
		if err != nil {
			slog.Error("create switch", "name", def.Name, "err", err)
			os.Exit(1)
		}
		swIDs[strings.ToLower(sw.Name)] = sw.ID
		createdSwitches++
	}

	// 2. Seed ~54 daily entries across the last 60 days (today inclusive = daysAgo 0)
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, now.Location())

	// Realistic unlogged gap days so calendar backfill can be tested.
	gapDays := map[int]bool{
		3:  true,
		9:  true,
		22: true,
		34: true,
		44: true,
		53: true,
	}

	// Three clear flare waves (daysAgo ranges):
	// Wave 1: daysAgo 46..51
	// Wave 2: daysAgo 25..31
	// Wave 3: daysAgo 5..8 (recovering daysAgo 4..0)
	isWave := func(d int) (bool, int) {
		switch {
		case d >= 46 && d <= 51:
			return true, 1
		case d >= 25 && d <= 31:
			return true, 2
		case d >= 5 && d <= 8:
			return true, 3
		default:
			return false, 0
		}
	}

	flareNotes := []string{
		"Hands felt tight and itchy by afternoon. Applied ointment after washing dishes.",
		"Woke up scratching inner elbows; had a rough deadline and a latte with whole milk.",
		"Redness flared up on neck and wrists after walking outside in freezing wind.",
		"Long hot shower felt nice in the moment, skin felt noticeably drier afterward.",
		"Stressful afternoon meetings, had a glass of wine at dinner. Skin angry tonight.",
		"Tough flare day — extra Vaseline layer before bed with cotton gloves.",
	}
	midNotes := []string{
		"Recovering slowly. Still a bit pink on inner elbows but much less itchy.",
		"Kept up with moisturizing twice today. Texture is smoothing out.",
		"Mild dryness on knuckles after being outdoors. Reapplied CeraVe right away.",
		"Decent day overall; humidifier ran overnight and mornings feel less tight.",
	}
	calmNotes := []string{
		"Calm skin day, barely thought about itching. Kept routine simple.",
		"Slept really well with humidifier on 50%. Hands look almost completely clear.",
		"Great morning — soft skin, no redness on face or neck.",
		"Same routine as usual. Cool shower and thick moisturizer right after toweling off.",
		"Comfortable all day even outdoors. Vanicream really helped seal moisture.",
	}

	createdEntries := 0
	entryByDaysAgo := map[int]string{}
	dateByDaysAgo := map[int]string{}

	for daysAgo := 59; daysAgo >= 0; daysAgo-- {
		if gapDays[daysAgo] {
			continue
		}
		dt := today.AddDate(0, 0, -daysAgo)
		localDate := dt.Format("2006-01-02")
		dateByDaysAgo[daysAgo] = localDate

		hour := 8 + rng.Intn(12)
		min := rng.Intn(60)
		loggedAt := time.Date(dt.Year(), dt.Month(), dt.Day(), hour, min, 0, 0, now.Location()).UTC().Format(time.RFC3339)

		inWave, _ := isWave(daysAgo)
		isRecovering := (daysAgo >= 42 && daysAgo <= 45) || (daysAgo >= 20 && daysAgo <= 24) || (daysAgo >= 1 && daysAgo <= 4)

		// Severity curve: flare waves (7-9), recovering (4-6), calm (1-3)
		var skin, itch, redness, dryness int
		var sleepH float64
		var sleepQ, rhr int
		var hrv float64
		var hum, aqi int
		var temp float64
		var summary, pollenLvl string
		var pollenMax float64
		var wokeUp bool
		var mood string
		var moistCount int
		var moistNotes string
		var areas, meds, subs []string
		var notes string
		swMap := map[string]int{}

		if inWave {
			skin = 7 + rng.Intn(3)    // 7..9
			itch = 6 + rng.Intn(4)    // 6..9
			redness = 6 + rng.Intn(4) // 6..9
			dryness = 6 + rng.Intn(4) // 6..9
			sleepH = round1(5.3 + rng.Float64()*1.1)
			sleepQ = 1 + rng.Intn(2)
			rhr = 66 + rng.Intn(7)
			hrv = round1(38 + rng.Float64()*10)
			hum = 25 + rng.Intn(13) // dry 25..37%
			temp = round1(-6 + rng.Float64()*7)
			aqi = 62 + rng.Intn(50) // moderate/high
			if rng.Intn(2) == 0 {
				pollenLvl = "High"
				pollenMax = round1(60 + rng.Float64()*45)
			} else {
				pollenLvl = "Moderate"
				pollenMax = round1(20 + rng.Float64()*25)
			}
			summary = pick(rng, []string{"Clear", "Cloudy", "Partly cloudy"})
			wokeUp = rng.Intn(10) < 8
			mood = pick(rng, []string{"Tired, Stressed", "Anxious, Frustrated", "Stressed, Frustrated", "Tired, Anxious"})
			moistCount = 2 + rng.Intn(2)
			moistNotes = pick(rng, []string{"CeraVe, Vaseline", "Aquaphor, CeraVe", "Vanicream, Vaseline"})
			areas = []string{"Hands", "Inner Elbows"}
			if rng.Intn(2) == 0 {
				areas = append(areas, "Neck")
			}
			if rng.Intn(3) == 0 {
				areas = append(areas, "Wrists")
			}
			meds = []string{"Hydrocortisone"}
			if rng.Intn(2) == 0 {
				meds = append(meds, "Zyrtec")
			}
			if daysAgo == 28 || daysAgo == 48 {
				meds = append(meds, "Triamcinolone")
			}
			subs = []string{"Dairy", "Coffee"}
			if rng.Intn(2) == 0 {
				subs = append(subs, "Wine")
			}
			notes = flareNotes[rng.Intn(len(flareNotes))]

			swMap[swIDs["dairy"]] = 1
			swMap[swIDs["stress"]] = 1
			if rng.Intn(3) != 0 {
				swMap[swIDs["hot shower"]] = 1
			}
			if rng.Intn(2) == 0 {
				swMap[swIDs["alcohol"]] = 1
			} else {
				swMap[swIDs["alcohol"]] = 0
			}
			if rng.Intn(2) == 0 {
				swMap[swIDs["cold wind"]] = 1
			}
			swMap[swIDs["humidifier"]] = 0
		} else if isRecovering {
			skin = 4 + rng.Intn(3)    // 4..6
			itch = 3 + rng.Intn(3)    // 3..5
			redness = 3 + rng.Intn(3) // 3..5
			dryness = 4 + rng.Intn(3) // 4..6
			sleepH = round1(6.6 + rng.Float64()*1.0)
			sleepQ = 3 + rng.Intn(2)
			rhr = 61 + rng.Intn(5)
			hrv = round1(50 + rng.Float64()*12)
			hum = 39 + rng.Intn(14)
			temp = round1(1 + rng.Float64()*8)
			aqi = 32 + rng.Intn(26)
			pollenLvl = pick(rng, []string{"Low", "Moderate"})
			if pollenLvl == "Low" {
				pollenMax = round1(2 + rng.Float64()*6)
			} else {
				pollenMax = round1(12 + rng.Float64()*18)
			}
			summary = pick(rng, []string{"Partly cloudy", "Cloudy", "Drizzle"})
			wokeUp = rng.Intn(10) < 2
			mood = pick(rng, []string{"Okay, Tired", "Okay, Calm", "Good, Relieved"})
			moistCount = 2 + rng.Intn(2)
			moistNotes = pick(rng, []string{"CeraVe", "Vanicream", "CeraVe, Aquaphor"})
			areas = []string{"Hands"}
			if rng.Intn(2) == 0 {
				areas = append(areas, "Inner Elbows")
			}
			if daysAgo <= 18 {
				swMap[swIDs["humidifier"]] = 1
			}
			swMap[swIDs["dairy"]] = 0
			swMap[swIDs["hot shower"]] = 0
			if rng.Intn(4) == 0 {
				swMap[swIDs["stress"]] = 1
			} else {
				swMap[swIDs["stress"]] = 0
			}
			swMap[swIDs["alcohol"]] = 0
			notes = midNotes[rng.Intn(len(midNotes))]
		} else {
			skin = 1 + rng.Intn(3)    // 1..3
			itch = rng.Intn(3)        // 0..2
			redness = rng.Intn(2)     // 0..1
			dryness = 1 + rng.Intn(2) // 1..2
			sleepH = round1(7.4 + rng.Float64()*1.2)
			sleepQ = 4 + rng.Intn(2)
			rhr = 55 + rng.Intn(6)
			hrv = round1(62 + rng.Float64()*17)
			hum = 50 + rng.Intn(16)
			temp = round1(3 + rng.Float64()*8)
			aqi = 16 + rng.Intn(22)
			pollenLvl = "Low"
			pollenMax = round1(1 + rng.Float64()*5)
			summary = pick(rng, []string{"Partly cloudy", "Clear", "Rain", "Cloudy"})
			wokeUp = false
			mood = pick(rng, []string{"Calm, Rested", "Good, Calm", "Good, Relieved", "Calm"})
			moistCount = 2 + rng.Intn(2)
			moistNotes = pick(rng, []string{"CeraVe", "Vanicream", "CeraVe, Vanicream"})
			areas = []string{}
			if rng.Intn(4) == 0 {
				areas = []string{"Face"}
			}
			subs = []string{"Coffee"}
			swMap[swIDs["dairy"]] = 0
			swMap[swIDs["hot shower"]] = 0
			swMap[swIDs["stress"]] = 0
			swMap[swIDs["alcohol"]] = 0
			swMap[swIDs["cold wind"]] = 0
			if daysAgo <= 18 || rng.Intn(2) == 0 {
				swMap[swIDs["humidifier"]] = 1
			}
			notes = calmNotes[rng.Intn(len(calmNotes))]
		}

		// Force realistic medication streaks:
		// Hydrocortisone on last 3 consecutive days (daysAgo 0, 1, 2) -> "3d streak"
		// Dupixent 11 days ago -> "11d ago"
		if daysAgo <= 2 {
			meds = ensureUnique(meds, "Hydrocortisone")
		}
		if daysAgo == 11 || daysAgo == 25 || daysAgo == 39 {
			meds = ensureUnique(meds, "Dupixent")
		}
		if daysAgo == 0 {
			skin = 3
			itch = 2
			notes = "Morning check-in: much calmer than last week! Just a tiny dry patch on left knuckles. Hydrocortisone + Vanicream applied."
		}

		// Realistic 28-day menstrual cycle phase progression
		cycleDay := (59 - daysAgo) % 28
		var cyclePhase string
		switch {
		case cycleDay < 5:
			cyclePhase = "Period"
		case cycleDay < 13:
			cyclePhase = "Follicular"
		case cycleDay < 16:
			cyclePhase = "Ovulation"
		default:
			cyclePhase = "Luteal"
		}

		// ~8 agent-filled entries so Agent Filled badge & filter can be tested
		source := "manual"
		if daysAgo == 4 || daysAgo == 12 || daysAgo == 19 || daysAgo == 27 || daysAgo == 35 || daysAgo == 41 || daysAgo == 49 || daysAgo == 55 {
			source = "agent"
			notes = "[Logged via Gemini] " + notes
		}

		created, err := st.CreateEntry(ctx, user.ID, store.EntryInput{
			LoggedAt:           loggedAt,
			LocalDate:          localDate,
			Notes:              notes,
			SkinScore:          intPtr(skin),
			ItchScore:          intPtr(itch),
			RednessScore:       intPtr(redness),
			DrynessScore:       intPtr(dryness),
			MoisturizerCount:   moistCount,
			MoisturizerNotes:   moistNotes,
			SleepHours:         floatPtr(sleepH),
			SleepQuality:       intPtr(sleepQ),
			WokeUpItching:      boolPtr(wokeUp),
			RestingHR:          intPtr(rhr),
			HRVMs:              floatPtr(hrv),
			CyclePhase:         cyclePhase,
			Mood:               mood,
			Medications:        meds,
			Substances:         subs,
			BodyAreas:          areas,
			Switches:           swMap,
			Source:             source,
			WeatherTempC:       floatPtr(temp),
			WeatherHumidity:    intPtr(hum),
			WeatherSummary:     summary,
			WeatherAQI:         intPtr(aqi),
			WeatherPollenLevel: pollenLvl,
			WeatherPollenMax:   floatPtr(pollenMax),
		})
		if err != nil {
			slog.Error("create entry", "date", localDate, "err", err)
			os.Exit(1)
		}
		entryByDaysAgo[daysAgo] = created.ID
		createdEntries++
	}

	// 3. Create 3 Routine Changes / Experiments (with real 14d Before/After data!)
	expDefs := []store.RoutineChangeInput{
		{
			Title:     "Fragrance-free laundry detergent",
			Category:  "Household",
			StartedOn: today.AddDate(0, 0, -38).Format("2006-01-02"),
			Notes:     "Switched detergent and skipped fabric softener on sheets & clothes.",
		},
		{
			Title:     "Bedroom humidifier (50% RH)",
			Category:  "Environment",
			StartedOn: today.AddDate(0, 0, -18).Format("2006-01-02"),
			Notes:     "Running cool-mist humidifier every night to combat dry winter indoor air.",
		},
		{
			Title:     "Vanicream ointment trial",
			Category:  "Skincare",
			StartedOn: today.AddDate(0, 0, -8).Format("2006-01-02"),
			EndedOn:   today.AddDate(0, 0, -2).Format("2006-01-02"),
			Notes:     "Layered over damp skin after evening showers.",
		},
	}
	createdExperiments := 0
	for _, ed := range expDefs {
		if _, err := st.CreateRoutineChange(ctx, user.ID, ed); err != nil {
			slog.Error("create experiment", "title", ed.Title, "err", err)
			os.Exit(1)
		}
		createdExperiments++
	}

	// 4. Generate 6 encrypted sample progression PNGs (3 Hands, 3 Inner Elbows)
	photoSpecs := []struct {
		daysAgo  int
		area     string
		severity float64 // 0.0 (clear) -> 1.0 (angry red flare)
		caption  string
		filename string
	}{
		{28, "Hands", 0.90, "Day 1 of flare — dry & inflamed knuckles", "hands-flare-day1.png"},
		{21, "Hands", 0.48, "Mid-recovery — redness fading", "hands-recovery-day8.png"},
		{1, "Hands", 0.12, "Mostly clear — soft & calm skin", "hands-clear-latest.png"},
		{27, "Inner Elbows", 0.85, "Active flare inside left elbow", "elbows-flare.png"},
		{20, "Inner Elbows", 0.45, "Less itchy, patches flattening", "elbows-healing.png"},
		{0, "Inner Elbows", 0.08, "Almost clear after humidifier & Vanicream", "elbows-clear.png"},
	}

	createdPhotos := 0
	for _, ps := range photoSpecs {
		entryID, ok := entryByDaysAgo[ps.daysAgo]
		if !ok {
			continue
		}
		imgBytes, err := renderSkinSwatchPNG(ps.severity, ps.area)
		if err != nil {
			slog.Error("render swatch png", "err", err)
			os.Exit(1)
		}
		saved, err := photoStore.Save(user.ID, bytes.NewReader(imgBytes))
		if err != nil {
			slog.Error("save encrypted photo", "err", err)
			os.Exit(1)
		}
		if _, err := st.CreatePhoto(ctx, store.Photo{
			ID:         saved.ID,
			EntryID:    entryID,
			UserID:     user.ID,
			Filename:   ps.filename,
			StoredPath: saved.StoredPath,
			MimeType:   saved.MimeType,
			SizeBytes:  saved.SizeBytes,
			Caption:    ps.caption,
			BodyArea:   ps.area,
		}); err != nil {
			slog.Error("insert photo row", "err", err)
			os.Exit(1)
		}
		createdPhotos++
	}

	fmt.Printf("Seeded local dev data for %s (id=%s):\n", user.Email, user.ID)
	fmt.Printf("  Weather city: Toronto, Ontario, Canada (43.65, -79.38)\n")
	fmt.Printf("  Triggers:     %d created (%d total)\n", createdSwitches, len(swIDs))
	fmt.Printf("  Experiments:  %d created\n", createdExperiments)
	fmt.Printf("  Entries:      %d created (across 60 days, 6 gap days left for backfill)\n", createdEntries)
	fmt.Printf("  Photos:       %d encrypted sample PNGs (Hands & Inner Elbows)\n", createdPhotos)
}

func resetUserData(ctx context.Context, database *db.DB, st *store.Store, photoStore *photos.Storage, userID string) error {
	// Remove encrypted photo files from disk first.
	rows, err := database.SQL.QueryContext(ctx, `SELECT stored_path FROM photos WHERE user_id = ?`, userID)
	if err == nil {
		var paths []string
		for rows.Next() {
			var p string
			if scanErr := rows.Scan(&p); scanErr == nil {
				paths = append(paths, p)
			}
		}
		_ = rows.Close()
		for _, p := range paths {
			_ = photoStore.Delete(p)
		}
	}

	for _, q := range []string{
		`DELETE FROM entries WHERE user_id = ?`,
		`DELETE FROM switches WHERE user_id = ?`,
		`DELETE FROM routine_changes WHERE user_id = ?`,
		`DELETE FROM hidden_suggestions WHERE user_id = ?`,
	} {
		if _, err := database.SQL.ExecContext(ctx, q, userID); err != nil {
			return err
		}
	}
	_ = st
	return nil
}

// renderSkinSwatchPNG generates a soft, organic skin-tone gradient PNG with subtle
// redness patches scaled by severity (0 = calm/clear, 1 = active flare) for testing
// encrypted photo storage and Before/After comparison without real medical photos.
func renderSkinSwatchPNG(severity float64, area string) ([]byte, error) {
	const w, h = 360, 360
	img := image.NewRGBA(image.Rect(0, 0, w, h))

	// Base warm skin tone
	baseR, baseG, baseB := 224.0, 189.0, 162.0
	// Flare erythema target
	flareR, flareG, flareB := 204.0, 96.0, 88.0

	// Deterministic patch centers shifted slightly by body area
	offset := 0.0
	if area == "Inner Elbows" {
		offset = 0.35
	}
	centers := []struct{ cx, cy, rad float64 }{
		{0.50 + offset*0.15, 0.48, 0.30},
		{0.34, 0.62 - offset*0.12, 0.22},
		{0.66 - offset*0.10, 0.36, 0.19},
	}

	for y := 0; y < h; y++ {
		ny := float64(y) / float64(h)
		for x := 0; x < w; x++ {
			nx := float64(x) / float64(w)
			// Subtle lighting vignette + fine skin grain
			light := 1.0 - 0.14*(math.Pow(nx-0.45, 2)+math.Pow(ny-0.40, 2))*2.6
			grain := 0.025 * math.Sin(nx*71.0+ny*19.0) * math.Cos(ny*63.0-nx*11.0)

			var patch float64
			for _, c := range centers {
				dx := nx - c.cx
				dy := ny - c.cy
				dist := math.Sqrt(dx*dx + dy*dy)
				if dist < c.rad {
					wgt := math.Cos((dist / c.rad) * (math.Pi / 2))
					patch += wgt * wgt * (0.75 + 0.25*math.Sin(nx*26.0+ny*22.0))
				}
			}
			if patch > 1.0 {
				patch = 1.0
			}
			alpha := patch * severity * 0.85

			r := (baseR*(1-alpha) + flareR*alpha) * (light + grain)
			g := (baseG*(1-alpha) + flareG*alpha) * (light + grain)
			b := (baseB*(1-alpha) + flareB*alpha) * (light + grain)
			img.SetRGBA(x, y, color.RGBA{
				R: clampByte(r),
				G: clampByte(g),
				B: clampByte(b),
				A: 255,
			})
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func clampByte(v float64) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v + 0.5)
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

func intPtr(v int) *int           { return &v }
func floatPtr(v float64) *float64 { return &v }
func boolPtr(v bool) *bool        { return &v }

func pick(rng *rand.Rand, vals []string) string {
	return vals[rng.Intn(len(vals))]
}

func ensureUnique(list []string, item string) []string {
	for _, x := range list {
		if strings.EqualFold(x, item) {
			return list
		}
	}
	return append(list, item)
}
