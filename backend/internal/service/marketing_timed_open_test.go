package service

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

func makeTimedOpenSpec(mode string) TimedOpenCampaignSpec {
	now := time.Now().UTC()
	return TimedOpenCampaignSpec{
		Name:              "Test Timed Open",
		GroupID:           10,
		StartsAt:          now.Add(-24 * time.Hour),
		EndsAt:            now.Add(30 * 24 * time.Hour),
		Timezone:          "Asia/Shanghai",
		VisibilityMode:    TimedOpenVisibilityAdvancePreview,
		AllowPrebind:      boolPtr(true),
		PreviewAheadHours: 24,
		ScheduleMode:      mode,
		ManualRule: TimedOpenManualRule{
			DefaultWindows: []TimedOpenTimeRange{{Start: "10:00", End: "12:00"}, {Start: "14:00", End: "16:00"}},
		},
		RandomRule: TimedOpenRandomRule{
			AllowedStart:         "09:00",
			AllowedEnd:           "22:00",
			SegmentsMin:          1,
			SegmentsMax:          3,
			DurationMinMinutes:   30,
			DurationMaxMinutes:   90,
			TotalDailyMinutesCap: 180,
			MinGapMinutes:        30,
			StepMinutes:          15,
			ActiveWeekdays:       []int{1, 2, 3, 4, 5, 6, 0},
			GenerateAheadDays:    7,
		},
		Audience: TimedOpenAudienceRule{
			Mode:               TimedOpenAudienceModeAll,
			SubscriptionFilter: TimedOpenSubscriptionFilterAny,
		},
	}
}

// Case 1: Manual multi-segment + weekday override + weekday closed.
func TestTimedOpenManualAndWeekdayRules(t *testing.T) {
	spec := makeTimedOpenSpec(TimedOpenScheduleModeManual)
	// Saturday closed, Sunday special evening slot.
	spec.ManualRule.WeekdayRules = map[string][]TimedOpenTimeRange{
		"6": {},
		"0": {{Start: "20:00", End: "22:00"}},
	}
	loc, err := spec.Location()
	require.NoError(t, err)

	// 2027-01-04 is Monday, 2027-01-09 is Saturday, 2027-01-10 is Sunday.
	spec.StartsAt = time.Date(2027, 1, 1, 0, 0, 0, 0, loc).UTC()
	spec.EndsAt = time.Date(2027, 2, 1, 0, 0, 0, 0, loc).UTC()
	require.NoError(t, spec.Validate())

	mon, err := GenerateDailyWindows(spec, time.Date(2027, 1, 4, 0, 0, 0, 0, loc), nil)
	require.NoError(t, err)
	require.Equal(t, TimedOpenScheduleSourceManual, mon.Source)
	require.False(t, mon.IsClosed)
	require.Len(t, mon.Windows, 2)
	require.Equal(t, "10:00", mon.Windows[0].StartsAt.In(loc).Format("15:04"))
	require.Equal(t, "16:00", mon.Windows[1].EndsAt.In(loc).Format("15:04"))

	sat, err := GenerateDailyWindows(spec, time.Date(2027, 1, 9, 0, 0, 0, 0, loc), nil)
	require.NoError(t, err)
	require.Equal(t, TimedOpenScheduleSourceWeekdayRule, sat.Source)
	require.True(t, sat.IsClosed)
	require.Empty(t, sat.Windows)

	sun, err := GenerateDailyWindows(spec, time.Date(2027, 1, 10, 0, 0, 0, 0, loc), nil)
	require.NoError(t, err)
	require.Equal(t, TimedOpenScheduleSourceWeekdayRule, sun.Source)
	require.Len(t, sun.Windows, 1)
	require.Equal(t, "20:00", sun.Windows[0].StartsAt.In(loc).Format("15:04"))
	require.Equal(t, "22:00", sun.Windows[0].EndsAt.In(loc).Format("15:04"))
}

// Case 2: Cross-midnight window preserves continuous UTC range across midnight boundary.
func TestTimedOpenCrossMidnightWindow(t *testing.T) {
	spec := makeTimedOpenSpec(TimedOpenScheduleModeManual)
	spec.ManualRule.DefaultWindows = []TimedOpenTimeRange{{Start: "23:00", End: "02:00"}}
	loc, err := spec.Location()
	require.NoError(t, err)
	spec.StartsAt = time.Date(2027, 1, 1, 0, 0, 0, 0, loc).UTC()
	spec.EndsAt = time.Date(2027, 1, 10, 0, 0, 0, 0, loc).UTC()

	day := time.Date(2027, 1, 4, 0, 0, 0, 0, loc)
	prev, err := GenerateDailyWindows(spec, day, nil)
	require.NoError(t, err)
	require.Len(t, prev.Windows, 1)
	w := prev.Windows[0]
	require.Equal(t, "2027-01-04 23:00", w.StartsAt.In(loc).Format("2006-01-02 15:04"))
	require.Equal(t, "2027-01-05 02:00", w.EndsAt.In(loc).Format("2006-01-02 15:04"))
	require.Equal(t, 3*time.Hour, w.EndsAt.Sub(w.StartsAt))

	// Half-open [StartsAt, EndsAt) admission at 01:30 next day succeeds; at 02:00 rejects.
	cache := NewTimedOpenRuntimeCache(nil, nil)
	cache.ReplaceSnapshotForTest(map[int64]TimedOpenCampaignSpec{1: spec}, []TimedOpenWindowDTO{
		{ID: 101, CampaignID: 1, GroupID: 10, StartsAt: w.StartsAt, EndsAt: w.EndsAt, Status: TimedOpenWindowStatusScheduled},
	})
	user := &User{ID: 42, Status: StatusActive}
	resOpen := cache.EvaluateAccess(context.Background(), user, 10, time.Date(2027, 1, 5, 1, 30, 0, 0, loc).UTC(), nil)
	require.Equal(t, TimedOpenDecisionAllowed, resOpen.Decision)
	require.NotNil(t, resOpen.Grant)
	require.EqualValues(t, 101, resOpen.Grant.WindowID)

	resEnd := cache.EvaluateAccess(context.Background(), user, 10, time.Date(2027, 1, 5, 2, 0, 0, 0, loc).UTC(), nil)
	require.Equal(t, TimedOpenDecisionClosedWindow, resEnd.Decision)
}

func TestTimedOpenLocalWindowsAcrossDST(t *testing.T) {
	spec := makeTimedOpenSpec(TimedOpenScheduleModeManual)
	spec.Timezone = "America/New_York"
	loc, err := spec.Location()
	require.NoError(t, err)
	spec.StartsAt = time.Date(2027, 1, 1, 0, 0, 0, 0, loc)
	spec.EndsAt = spec.StartsAt.AddDate(1, 0, 0)
	for _, tc := range []struct {
		date, start, end, startUTC, endUTC string
	}{
		{"2027-03-13", "23:00", "04:00", "2027-03-14T04:00:00Z", "2027-03-14T08:00:00Z"},
		{"2027-03-14", "02:15", "03:30", "2027-03-14T07:00:00Z", "2027-03-14T07:30:00Z"},
		{"2027-03-14", "16:00", "18:00", "2027-03-14T20:00:00Z", "2027-03-14T22:00:00Z"},
		{"2027-11-07", "16:00", "18:00", "2027-11-07T21:00:00Z", "2027-11-07T23:00:00Z"},
	} {
		spec.ManualRule.DefaultWindows = []TimedOpenTimeRange{{Start: tc.start, End: tc.end}}
		days, err := PreviewTimedOpenSchedule(spec, tc.date, 1)
		require.NoError(t, err)
		require.Len(t, days[0].Windows, 1)
		require.Equal(t, tc.startUTC, days[0].Windows[0].StartsAt.Format(time.RFC3339))
		require.Equal(t, tc.endUTC, days[0].Windows[0].EndsAt.Format(time.RFC3339))
	}
	spec.ManualRule.DefaultWindows = []TimedOpenTimeRange{{Start: "02:00", End: "03:00"}}
	days, err := PreviewTimedOpenSchedule(spec, "2027-03-14", 2)
	require.NoError(t, err)
	require.Empty(t, days[0].Windows, "the skipped hour cannot grant access")
	require.Len(t, days[1].Windows, 1)

	// Santiago skips local midnight. The Sunday rule must stay on Sunday.
	spec.Timezone = "America/Santiago"
	spec.ManualRule.WeekdayRules = map[string][]TimedOpenTimeRange{"0": {{Start: "16:00", End: "18:00"}}}
	days, err = PreviewTimedOpenSchedule(spec, "2027-09-05", 2)
	require.NoError(t, err)
	require.Equal(t, "2027-09-05", days[0].ScheduleDate)
	require.Equal(t, "2027-09-06", days[1].ScheduleDate)
	require.Len(t, days[0].Windows, 1)
	require.Equal(t, "2027-09-05T19:00:00Z", days[0].Windows[0].StartsAt.Format(time.RFC3339))
}

// Case 3: Auto-random mathematical feasibility validation + 30-day seed invariants.
func TestTimedOpenRandomFeasibilityAndDistribution(t *testing.T) {
	// Impossible configuration: 3 segments * 60 min + 2 * 30 min gap = 240 min > 180 min range.
	bad := makeTimedOpenSpec(TimedOpenScheduleModeAutoRandom)
	bad.RandomRule.AllowedStart = "10:00"
	bad.RandomRule.AllowedEnd = "13:00"
	bad.RandomRule.SegmentsMin = 3
	bad.RandomRule.SegmentsMax = 3
	bad.RandomRule.DurationMinMinutes = 60
	bad.RandomRule.DurationMaxMinutes = 60
	bad.RandomRule.MinGapMinutes = 30
	require.Error(t, bad.Validate())

	// Impossible total daily minutes cap.
	badCap := makeTimedOpenSpec(TimedOpenScheduleModeAutoRandom)
	badCap.RandomRule.SegmentsMin = 2
	badCap.RandomRule.SegmentsMax = 2
	badCap.RandomRule.DurationMinMinutes = 60
	badCap.RandomRule.DurationMaxMinutes = 90
	badCap.RandomRule.TotalDailyMinutesCap = 90
	require.Error(t, badCap.Validate())

	// Valid 30-day determinism & invariant check.
	okSpec := makeTimedOpenSpec(TimedOpenScheduleModeAutoRandom)
	loc, err := okSpec.Location()
	require.NoError(t, err)
	okSpec.StartsAt = time.Date(2027, 1, 1, 0, 0, 0, 0, loc).UTC()
	okSpec.EndsAt = time.Date(2027, 3, 1, 0, 0, 0, 0, loc).UTC()
	require.NoError(t, okSpec.Validate())

	seed := int64(20261231)
	firstDay := time.Date(2027, 1, 4, 0, 0, 0, 0, loc)
	runA, err := GenerateDailyWindows(okSpec, firstDay, &seed)
	require.NoError(t, err)
	runB, err := GenerateDailyWindows(okSpec, firstDay, &seed)
	require.NoError(t, err)
	require.Equal(t, runA.Windows, runB.Windows)

	distinctPatterns := make(map[string]struct{})
	for i := 0; i < 30; i++ {
		d := firstDay.AddDate(0, 0, i)
		p, genErr := GenerateDailyWindows(okSpec, d, nil)
		require.NoError(t, genErr)
		require.NotNil(t, p.Seed)
		require.GreaterOrEqual(t, len(p.Windows), okSpec.RandomRule.SegmentsMin)
		require.LessOrEqual(t, len(p.Windows), okSpec.RandomRule.SegmentsMax)
		totalMin := 0
		key := ""
		for j, w := range p.Windows {
			dur := int(w.EndsAt.Sub(w.StartsAt).Minutes())
			require.GreaterOrEqual(t, dur, okSpec.RandomRule.DurationMinMinutes)
			require.LessOrEqual(t, dur, okSpec.RandomRule.DurationMaxMinutes)
			require.Zero(t, dur%okSpec.RandomRule.StepMinutes)
			require.Zero(t, w.StartsAt.In(loc).Minute()%okSpec.RandomRule.StepMinutes)
			totalMin += dur
			key += fmt.Sprintf("%s-%s;", w.StartsAt.In(loc).Format("15:04"), w.EndsAt.In(loc).Format("15:04"))
			if j > 0 {
				gap := int(w.StartsAt.Sub(p.Windows[j-1].EndsAt).Minutes())
				require.GreaterOrEqual(t, gap, okSpec.RandomRule.MinGapMinutes)
			}
		}
		require.LessOrEqual(t, totalMin, okSpec.RandomRule.TotalDailyMinutesCap)
		distinctPatterns[key] = struct{}{}
	}
	require.Greater(t, len(distinctPatterns), 10)
}

// Case 6: Blind-box mode hides future window times completely before opening, reveals end once open.
func TestTimedOpenBlindBoxHidesFutureTimes(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	spec := makeTimedOpenSpec(TimedOpenScheduleModeManual)
	spec.VisibilityMode = TimedOpenVisibilityBlindBox
	spec.AllowPrebind = boolPtr(true)
	cache := NewTimedOpenRuntimeCache(nil, nil)
	winStart := now.Add(2 * time.Hour)
	winEnd := now.Add(4 * time.Hour)
	cache.ReplaceSnapshotForTest(map[int64]TimedOpenCampaignSpec{7: spec}, []TimedOpenWindowDTO{
		{ID: 701, CampaignID: 7, GroupID: 10, StartsAt: winStart, EndsAt: winEnd, Status: TimedOpenWindowStatusScheduled},
	})
	user := &User{ID: 55, Status: StatusActive}

	before := cache.EvaluateAccess(context.Background(), user, 10, now, nil)
	require.Equal(t, TimedOpenDecisionClosedWindow, before.Decision)
	require.NotNil(t, before.Info)
	require.True(t, before.Info.BlindBox)
	require.Equal(t, TimedOpenStatusBlindBox, before.Info.Status)
	require.Nil(t, before.Info.CurrentWindowEndsAt)
	require.Nil(t, before.Info.NextWindowStartsAt)
	require.Nil(t, before.Info.NextWindowEndsAt)

	// Pre-bind allowed in blind-box mode before opening, still zero time leakage.
	bindInfo, ok := cache.EvaluateBindableGroup(context.Background(), user, 10, now, nil)
	require.True(t, ok)
	require.True(t, bindInfo.BlindBox)
	require.Nil(t, bindInfo.NextWindowStartsAt)
	require.Nil(t, bindInfo.NextWindowEndsAt)

	// Once open, CurrentWindowEndsAt is exposed.
	during := cache.EvaluateAccess(context.Background(), user, 10, winStart.Add(time.Minute), nil)
	require.Equal(t, TimedOpenDecisionAllowed, during.Decision)
	require.Equal(t, TimedOpenStatusOpen, during.Info.Status)
	require.NotNil(t, during.Info.CurrentWindowEndsAt)
	require.Equal(t, winEnd, *during.Info.CurrentWindowEndsAt)
	require.Nil(t, during.Info.NextWindowStartsAt)
}

// Case 7: Exact second-level [starts_at, ends_at) boundaries.
func TestTimedOpenExactSecondBoundaries(t *testing.T) {
	base := time.Date(2027, 1, 5, 10, 0, 0, 0, time.UTC)
	spec := makeTimedOpenSpec(TimedOpenScheduleModeManual)
	spec.StartsAt = base.Add(-time.Hour)
	spec.EndsAt = base.Add(24 * time.Hour)
	cache := NewTimedOpenRuntimeCache(nil, nil)
	cache.ReplaceSnapshotForTest(map[int64]TimedOpenCampaignSpec{1: spec}, []TimedOpenWindowDTO{
		{ID: 11, CampaignID: 1, GroupID: 10, StartsAt: base, EndsAt: base.Add(60 * time.Second), Status: TimedOpenWindowStatusScheduled},
	})
	user := &User{ID: 1, Status: StatusActive}

	require.Equal(t, TimedOpenDecisionClosedWindow, cache.EvaluateAccess(context.Background(), user, 10, base.Add(-time.Second), nil).Decision)
	require.Equal(t, TimedOpenDecisionAllowed, cache.EvaluateAccess(context.Background(), user, 10, base, nil).Decision)
	require.Equal(t, TimedOpenDecisionAllowed, cache.EvaluateAccess(context.Background(), user, 10, base.Add(59*time.Second), nil).Decision)
	require.Equal(t, TimedOpenDecisionClosedWindow, cache.EvaluateAccess(context.Background(), user, 10, base.Add(60*time.Second), nil).Decision)
}

// Case 9b / Rule 9: Published campaign before campaign.StartsAt blocks binding (prewarm only).
func TestTimedOpenPrewarmBlocksEarlyBinding(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	spec := makeTimedOpenSpec(TimedOpenScheduleModeManual)
	spec.StartsAt = now.Add(2 * time.Hour)
	spec.EndsAt = now.Add(24 * time.Hour)
	spec.PreviewAheadHours = 12
	cache := NewTimedOpenRuntimeCache(nil, nil)
	cache.ReplaceSnapshotForTest(map[int64]TimedOpenCampaignSpec{2: spec}, nil)

	user := &User{ID: 10, Status: StatusActive}
	info, bindable := cache.EvaluateBindableGroup(context.Background(), user, 10, now, nil)
	require.False(t, bindable)
	require.Nil(t, info)
}

// Case 10: High-concurrency cross-window evaluation with zero allocations/DB storms/errors.
func TestTimedOpenHighConcurrencyCrossWindowEvaluation(t *testing.T) {
	base := time.Date(2027, 1, 5, 10, 0, 0, 0, time.UTC)
	spec := makeTimedOpenSpec(TimedOpenScheduleModeManual)
	spec.StartsAt = base.Add(-time.Hour)
	spec.EndsAt = base.Add(24 * time.Hour)
	cache := NewTimedOpenRuntimeCache(nil, nil)
	cache.ReplaceSnapshotForTest(map[int64]TimedOpenCampaignSpec{1: spec}, []TimedOpenWindowDTO{
		{ID: 50, CampaignID: 1, GroupID: 10, StartsAt: base, EndsAt: base.Add(30 * time.Second), Status: TimedOpenWindowStatusScheduled},
	})
	user := &User{ID: 7, Status: StatusActive, CreatedAt: base.Add(-30 * 24 * time.Hour)}

	var allowed, closed atomic.Int64
	var wg sync.WaitGroup
	workers := 20
	perWorker := 200
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				ts := base.Add(time.Duration(i%60) * time.Second)
				res := cache.EvaluateAccess(context.Background(), user, 10, ts, nil)
				switch res.Decision {
				case TimedOpenDecisionAllowed:
					allowed.Add(1)
				case TimedOpenDecisionClosedWindow:
					closed.Add(1)
				default:
					t.Errorf("unexpected decision %v from worker %d", res.Decision, id)
				}
			}
		}(w)
	}
	wg.Wait()
	require.EqualValues(t, workers*perWorker, allowed.Load()+closed.Load())
	require.Greater(t, allowed.Load(), int64(0))
	require.Greater(t, closed.Load(), int64(0))
}

// Case 17 (unit): Audience filtering priority & zero-IO short-circuit checks.
func TestTimedOpenAudienceFilters(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	spec := makeTimedOpenSpec(TimedOpenScheduleModeManual)
	spec.Audience = TimedOpenAudienceRule{
		Mode:                         TimedOpenAudienceModeFiltered,
		IncludeRestrictedPublicUsers: false,
		WhitelistUserIDs:             []int64{200, 300},
		BlacklistUserIDs:             []int64{300},
		MinAccountAgeDays:            7,
		MinTotalRecharged:            10,
		MinBalance:                   5,
		AllowedSignupSources:         []string{"email", "linuxdo"},
		SubscriptionFilter:           TimedOpenSubscriptionFilterAny,
	}
	cache := NewTimedOpenRuntimeCache(nil, nil)
	cache.SetBalanceReader(func(_ context.Context, uid int64) (float64, error) {
		if uid == 400 {
			return 2, nil
		}
		return 20, nil
	})
	cache.ReplaceSnapshotForTest(map[int64]TimedOpenCampaignSpec{1: spec}, []TimedOpenWindowDTO{
		{ID: 1, CampaignID: 1, GroupID: 10, StartsAt: now.Add(-time.Minute), EndsAt: now.Add(time.Hour), Status: TimedOpenWindowStatusScheduled},
	})

	// Blacklist beats whitelist.
	res := cache.EvaluateAccess(context.Background(), &User{ID: 300, CreatedAt: now.Add(-30 * 24 * time.Hour), TotalRecharged: 100, SignupSource: "email"}, 10, now, nil)
	require.Equal(t, TimedOpenDecisionDenied, res.Decision)
	require.Equal(t, "blacklisted", res.Reason)

	// Whitelist bypasses filtered rules.
	res = cache.EvaluateAccess(context.Background(), &User{ID: 200, RestrictPublicGroups: true, CreatedAt: now, TotalRecharged: 0, SignupSource: "other"}, 10, now, nil)
	require.Equal(t, TimedOpenDecisionAllowed, res.Decision)

	// Restricted public user denied when not explicitly included.
	res = cache.EvaluateAccess(context.Background(), &User{ID: 101, RestrictPublicGroups: true, CreatedAt: now.Add(-30 * 24 * time.Hour), TotalRecharged: 100, SignupSource: "email"}, 10, now, nil)
	require.Equal(t, TimedOpenDecisionDenied, res.Decision)
	require.Equal(t, "restricted_public_user", res.Reason)

	// Young account denied via zero-IO check.
	res = cache.EvaluateAccess(context.Background(), &User{ID: 102, CreatedAt: now.Add(-2 * 24 * time.Hour), TotalRecharged: 100, SignupSource: "email"}, 10, now, nil)
	require.Equal(t, TimedOpenDecisionDenied, res.Decision)
	require.Equal(t, "min_account_age_days", res.Reason)

	// Signup source mismatch denied.
	res = cache.EvaluateAccess(context.Background(), &User{ID: 103, CreatedAt: now.Add(-30 * 24 * time.Hour), TotalRecharged: 100, SignupSource: "github"}, 10, now, nil)
	require.Equal(t, TimedOpenDecisionDenied, res.Decision)
	require.Equal(t, "signup_source", res.Reason)

	// Cumulative recharge threshold denied.
	res = cache.EvaluateAccess(context.Background(), &User{ID: 104, CreatedAt: now.Add(-30 * 24 * time.Hour), TotalRecharged: 3, SignupSource: "linuxdo"}, 10, now, nil)
	require.Equal(t, TimedOpenDecisionDenied, res.Decision)
	require.Equal(t, "min_total_recharged", res.Reason)

	// Default balanceReader is consulted when caller passes nil readBalance.
	res = cache.EvaluateAccess(context.Background(), &User{ID: 400, Balance: 99, CreatedAt: now.Add(-30 * 24 * time.Hour), TotalRecharged: 100, SignupSource: "email"}, 10, now, nil)
	require.Equal(t, TimedOpenDecisionDenied, res.Decision)
	require.Equal(t, "min_balance", res.Reason)

	// Eligible user allowed.
	res = cache.EvaluateAccess(context.Background(), &User{ID: 500, CreatedAt: now.Add(-30 * 24 * time.Hour), TotalRecharged: 50, SignupSource: "Email"}, 10, now, nil)
	require.Equal(t, TimedOpenDecisionAllowed, res.Decision)
}

// Case 13: OpenAI ResponsesWebSocket per-turn recheck via IsGrantWindowActive.
func TestTimedOpenIsGrantWindowActiveForWSRecheck(t *testing.T) {
	base := time.Date(2027, 1, 5, 10, 0, 0, 0, time.UTC)
	spec := makeTimedOpenSpec(TimedOpenScheduleModeManual)
	spec.StartsAt = base.Add(-time.Hour)
	spec.EndsAt = base.Add(24 * time.Hour)
	cache := NewTimedOpenRuntimeCache(nil, nil)
	cache.ReplaceSnapshotForTest(map[int64]TimedOpenCampaignSpec{1: spec}, []TimedOpenWindowDTO{
		{ID: 88, CampaignID: 1, GroupID: 10, StartsAt: base, EndsAt: base.Add(5 * time.Minute), Status: TimedOpenWindowStatusScheduled},
	})
	grant := &TimedOpenGrant{CampaignID: 1, WindowID: 88, EndsAt: base.Add(5 * time.Minute)}

	require.True(t, cache.IsGrantWindowActive(grant, base.Add(time.Minute)))
	require.False(t, cache.IsGrantWindowActive(grant, base.Add(5*time.Minute)))
	require.False(t, cache.IsGrantWindowActive(grant, base.Add(6*time.Minute)))

	// Simulate emergency close / window cancellation reloaded into snapshot.
	cache.ReplaceSnapshotForTest(map[int64]TimedOpenCampaignSpec{1: spec}, []TimedOpenWindowDTO{
		{ID: 88, CampaignID: 1, GroupID: 10, StartsAt: base, EndsAt: base.Add(5 * time.Minute), Status: TimedOpenWindowStatusCancelled},
	})
	require.False(t, cache.IsGrantWindowActive(grant, base.Add(time.Minute)))
}

// Case 15: After campaign ends or window closes, existing bound groups can be retained, reordered, or unbound,
// while brand-new binds to that exclusive group are rejected.
func TestTimedOpenPostCloseKeyRetentionAndEdit(t *testing.T) {
	ctx := context.Background()
	user := &User{ID: 77, Status: StatusActive, AllowedGroups: []int64{}}
	groupRepo := &multiGroupGroupRepoStub{groups: map[int64]*Group{
		10: {ID: 10, Name: "VIP Timed", Platform: PlatformOpenAI, Status: StatusActive, IsExclusive: true, SubscriptionType: SubscriptionTypeStandard},
		20: {ID: 20, Name: "Public", Platform: PlatformOpenAI, Status: StatusActive, IsExclusive: false, SubscriptionType: SubscriptionTypeStandard},
	}}
	// Empty runtime cache simulates campaign ended.
	svc := &APIKeyService{groupRepo: groupRepo, timedOpen: NewTimedOpenRuntimeCache(nil, nil)}

	// Brand-new bind fails.
	_, err := svc.validateOrderedAPIKeyGroups(ctx, user, []int64{10}, nil)
	require.ErrorIs(t, err, ErrGroupNotAllowed)

	// Retaining & reordering an already-bound group succeeds.
	groups, err := svc.validateOrderedAPIKeyGroups(ctx, user, []int64{20, 10}, map[int64]bool{10: true, 20: true})
	require.NoError(t, err)
	require.Len(t, groups, 2)
	require.EqualValues(t, 20, groups[0].ID)
	require.EqualValues(t, 10, groups[1].ID)

	// Unbinding timed-open group down to public group succeeds.
	groups, err = svc.validateOrderedAPIKeyGroups(ctx, user, []int64{20}, map[int64]bool{10: true, 20: true})
	require.NoError(t, err)
	require.Len(t, groups, 1)
	require.EqualValues(t, 20, groups[0].ID)
}

func TestTimedOpenStep60And120DurationSupport(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Shanghai")
	require.NoError(t, err)
	day := time.Date(2027, 1, 4, 0, 0, 0, 0, loc)

	makeRule := func(step, durMin, durMax, capMin int) TimedOpenCampaignSpec {
		s := makeTimedOpenSpec(TimedOpenScheduleModeAutoRandom)
		s.StartsAt = day.AddDate(0, 0, -1).UTC()
		s.EndsAt = day.AddDate(0, 0, 10).UTC()
		s.RandomRule.AllowedStart = "09:00"
		s.RandomRule.AllowedEnd = "22:00"
		s.RandomRule.SegmentsMin = 1
		s.RandomRule.SegmentsMax = 2
		s.RandomRule.DurationMinMinutes = durMin
		s.RandomRule.DurationMaxMinutes = durMax
		s.RandomRule.TotalDailyMinutesCap = capMin
		s.RandomRule.MinGapMinutes = 30
		s.RandomRule.StepMinutes = step
		return s
	}

	// 60-minute step with 60–120 min duration and 240 min cap.
	spec60 := makeRule(60, 60, 120, 240)
	require.NoError(t, spec60.Validate())
	seed := int64(42)
	prev60, err := GenerateDailyWindows(spec60, day, &seed)
	require.NoError(t, err)
	require.NotEmpty(t, prev60.Windows)
	for _, w := range prev60.Windows {
		dur := int(w.EndsAt.Sub(w.StartsAt).Minutes())
		require.GreaterOrEqual(t, dur, 60)
		require.LessOrEqual(t, dur, 120)
		require.Zero(t, dur%60)
	}

	// 120-minute step with 60–120 min duration and 240 min cap.
	spec120a := makeRule(120, 60, 120, 240)
	require.NoError(t, spec120a.Validate())
	prev120a, err := GenerateDailyWindows(spec120a, day, &seed)
	require.NoError(t, err)
	require.NotEmpty(t, prev120a.Windows)
	for _, w := range prev120a.Windows {
		dur := int(w.EndsAt.Sub(w.StartsAt).Minutes())
		require.Equal(t, 120, dur)
		require.Zero(t, dur%120)
	}

	// 120-minute step with 120–240 min duration and unlimited daily cap.
	spec120b := makeRule(120, 120, 240, 0)
	require.NoError(t, spec120b.Validate())
	prev120b, err := GenerateDailyWindows(spec120b, day, &seed)
	require.NoError(t, err)
	require.NotEmpty(t, prev120b.Windows)
	for _, w := range prev120b.Windows {
		dur := int(w.EndsAt.Sub(w.StartsAt).Minutes())
		require.GreaterOrEqual(t, dur, 120)
		require.LessOrEqual(t, dur, 240)
		require.Zero(t, dur%120)
	}

	// Legacy steps 15 and 30 continue to validate and generate cleanly.
	for _, legacyStep := range []int{15, 30} {
		legacy := makeRule(legacyStep, 30, 90, 180)
		require.NoError(t, legacy.Validate())
		prev, genErr := GenerateDailyWindows(legacy, day, &seed)
		require.NoError(t, genErr)
		require.NotEmpty(t, prev.Windows)
	}

	// Invalid step 45 rejected.
	invalidStep := makeRule(45, 60, 120, 240)
	require.Error(t, invalidStep.Validate())

	// Infeasible cap for step 120 with 2 segments (capSteps=1 < 2*1) rejected.
	invalidCap := makeRule(120, 60, 120, 180)
	require.Error(t, invalidCap.Validate())
}

func TestTimedOpenBuildStatusTodayEndedVsUpcoming(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Shanghai")
	require.NoError(t, err)

	spec := makeTimedOpenSpec(TimedOpenScheduleModeManual)
	spec.StartsAt = time.Date(2026, 12, 31, 0, 0, 0, 0, loc).UTC()
	spec.EndsAt = time.Date(2027, 1, 7, 0, 0, 0, 0, loc).UTC()

	todayStart := time.Date(2026, 12, 31, 16, 27, 0, 0, loc).UTC()
	todayEnd := time.Date(2026, 12, 31, 17, 0, 0, 0, loc).UTC()
	tomorrowStart := time.Date(2027, 1, 1, 11, 0, 0, 0, loc).UTC()
	tomorrowEnd := time.Date(2027, 1, 1, 12, 0, 0, 0, loc).UTC()

	comp := compileTimedOpenCampaign(1, spec)
	comp.Windows = []timedOpenRuntimeWindow{
		{ID: 1, CampaignID: 1, GroupID: 10, StartsAt: todayStart, EndsAt: todayEnd},
		{ID: 2, CampaignID: 1, GroupID: 10, StartsAt: tomorrowStart, EndsAt: tomorrowEnd},
	}

	// At 17:20:41, today's 16:27-17:00 window has ended and next is tomorrow 11:00.
	nowAfterToday := time.Date(2026, 12, 31, 17, 20, 41, 0, loc).UTC()
	infoAfter := buildGroupTimedOpenInfo(comp, nowAfterToday, true)
	require.Equal(t, TimedOpenStatusClosedToday, infoAfter.Status)
	require.Nil(t, infoAfter.CurrentWindowEndsAt)
	require.NotNil(t, infoAfter.NextWindowStartsAt)
	require.Equal(t, tomorrowStart, *infoAfter.NextWindowStartsAt)
	require.NotNil(t, infoAfter.NextWindowEndsAt)
	require.Equal(t, tomorrowEnd, *infoAfter.NextWindowEndsAt)

	// At 15:00:00, today's 16:27-17:00 window is still upcoming today.
	nowBeforeToday := time.Date(2026, 12, 31, 15, 0, 0, 0, loc).UTC()
	infoBefore := buildGroupTimedOpenInfo(comp, nowBeforeToday, true)
	require.Equal(t, TimedOpenStatusUpcoming, infoBefore.Status)
	require.NotNil(t, infoBefore.NextWindowStartsAt)
	require.Equal(t, todayStart, *infoBefore.NextWindowStartsAt)

	// At 16:30:00, inside today's window -> open.
	nowDuring := time.Date(2026, 12, 31, 16, 30, 0, 0, loc).UTC()
	infoDuring := buildGroupTimedOpenInfo(comp, nowDuring, true)
	require.Equal(t, TimedOpenStatusOpen, infoDuring.Status)
	require.NotNil(t, infoDuring.CurrentWindowEndsAt)
	require.Equal(t, todayEnd, *infoDuring.CurrentWindowEndsAt)

	// Blind-box mode at 17:20:41 must NOT leak tomorrow's timestamp.
	blindSpec := spec
	blindSpec.VisibilityMode = TimedOpenVisibilityBlindBox
	blindComp := compileTimedOpenCampaign(2, blindSpec)
	blindComp.Windows = comp.Windows
	infoBlind := buildGroupTimedOpenInfo(blindComp, nowAfterToday, true)
	require.Equal(t, TimedOpenStatusBlindBox, infoBlind.Status)
	require.Nil(t, infoBlind.CurrentWindowEndsAt)
	require.Nil(t, infoBlind.NextWindowStartsAt)
	require.Nil(t, infoBlind.NextWindowEndsAt)
}

type timedOpenListGroupRepoStub struct {
	GroupRepository
	groups map[int64]*Group
}

func (s *timedOpenListGroupRepoStub) GetByIDLite(_ context.Context, id int64) (*Group, error) {
	if g, ok := s.groups[id]; ok {
		return g, nil
	}
	return nil, ErrGroupNotFound
}

func (s *timedOpenListGroupRepoStub) ListActive(_ context.Context) ([]Group, error) {
	out := make([]Group, 0, len(s.groups))
	for _, g := range s.groups {
		if g != nil && g.IsActive() {
			out = append(out, *g)
		}
	}
	return out, nil
}

type timedOpenListAPIKeyRepoStub struct {
	APIKeyRepository
	keys []APIKey
}

func (s *timedOpenListAPIKeyRepoStub) SearchAPIKeys(_ context.Context, _ int64, _ string, _ int) ([]APIKey, error) {
	return s.keys, nil
}

type timedOpenListSubRepoStub struct {
	UserSubscriptionRepository
	subs []UserSubscription
}

func (s *timedOpenListSubRepoStub) ListActiveByUserID(_ context.Context, _ int64) ([]UserSubscription, error) {
	return s.subs, nil
}

func TestTimedOpenSignupSourceValidation(t *testing.T) {
	spec := makeTimedOpenSpec(TimedOpenScheduleModeManual)
	spec.Audience.Mode = TimedOpenAudienceModeFiltered
	spec.Audience.AllowedSignupSources = []string{
		" Email ", "LINUXDO", "email", "WeChat", "oidc", "GitHub", "google", "dingtalk", "NewAPI",
	}
	require.NoError(t, spec.Validate())
	require.Equal(t, []string{
		"email", "linuxdo", "wechat", "oidc", "github", "google", "dingtalk", "newapi",
	}, spec.Audience.AllowedSignupSources)

	// Invalid / misspelled source rejected.
	bad := makeTimedOpenSpec(TimedOpenScheduleModeManual)
	bad.Audience.Mode = TimedOpenAudienceModeFiltered
	bad.Audience.AllowedSignupSources = []string{"email", "emial"}
	err := bad.Validate()
	require.Error(t, err)
	require.Contains(t, err.Error(), "emial")
}

func TestTimedOpenGatewayHotPathStillShortCircuits(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	mock.ExpectQuery(`SELECT \(\s*EXISTS\(SELECT 1 FROM marketing_first_payments`).
		WithArgs(int64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))

	balanceCalls := 0
	cache := NewTimedOpenRuntimeCache(db, nil)
	cache.SetBalanceReader(func(_ context.Context, _ int64) (float64, error) {
		balanceCalls++
		return 10, nil
	})

	spec := makeTimedOpenSpec(TimedOpenScheduleModeManual)
	spec.Audience = TimedOpenAudienceRule{
		Mode:               TimedOpenAudienceModeFiltered,
		RequireRealPayment: true,
		MinBalance:         900000,
		SubscriptionFilter: TimedOpenSubscriptionFilterHasActive,
	}
	cache.ReplaceSnapshotForTest(map[int64]TimedOpenCampaignSpec{1: spec}, []TimedOpenWindowDTO{
		{ID: 10, CampaignID: 1, GroupID: 10, StartsAt: now.Add(-time.Minute), EndsAt: now.Add(time.Hour), Status: TimedOpenWindowStatusScheduled},
	})

	// Gateway hot path stops at require_real_payment without invoking balanceReader or subscription SQL.
	res := cache.EvaluateAccess(context.Background(), &User{ID: 42, Balance: 99141.57}, 10, now, nil)
	require.Equal(t, TimedOpenDecisionDenied, res.Decision)
	require.Equal(t, "require_real_payment", res.Reason)
	require.Zero(t, balanceCalls)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestTimedOpenListUserCampaignsBlacklistHiddenAndFullChecks(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	// Campaign 2 (filtered) triggers both real payment and subscription DB checks without short-circuiting.
	mock.ExpectQuery(`SELECT \(\s*EXISTS\(SELECT 1 FROM marketing_first_payments`).
		WithArgs(int64(501)).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	mock.ExpectQuery(`SELECT EXISTS\(\s*SELECT 1 FROM user_subscriptions us.*user_subscription_groups usg`).
		WithArgs(int64(501), "{21,22}").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))

	cache := NewTimedOpenRuntimeCache(db, nil)
	cache.SetBalanceReader(func(_ context.Context, _ int64) (float64, error) {
		return 99141.57, nil
	})

	// Campaign 1: user 501 is blacklisted -> MUST be completely hidden from user list.
	blacklistedSpec := makeTimedOpenSpec(TimedOpenScheduleModeManual)
	blacklistedSpec.Name = "Hidden Blacklisted Campaign"
	blacklistedSpec.GroupID = 10
	blacklistedSpec.Audience = TimedOpenAudienceRule{
		Mode:             TimedOpenAudienceModeAll,
		WhitelistUserIDs: []int64{501},
		BlacklistUserIDs: []int64{501},
	}

	// Campaign 2: filtered with all rules enabled -> full non-short-circuiting checks.
	filteredSpec := makeTimedOpenSpec(TimedOpenScheduleModeManual)
	filteredSpec.Name = "Full Filtered Campaign"
	filteredSpec.GroupID = 11
	filteredSpec.Audience = TimedOpenAudienceRule{
		Mode:                         TimedOpenAudienceModeFiltered,
		IncludeRestrictedPublicUsers: false,
		WhitelistUserIDs:             []int64{999},
		BlacklistUserIDs:             []int64{888},
		MinAccountAgeDays:            7,
		AllowedSignupSources:         []string{"email", "linuxdo"},
		MinTotalRecharged:            100,
		RequireRealPayment:           true,
		MinBalance:                   900000,
		SubscriptionFilter:           TimedOpenSubscriptionFilterHasActive,
		SubscriptionGroupIDs:         []int64{21, 22},
	}

	// Campaign 3: whitelist mode where user 501 is not listed.
	wlSpec := makeTimedOpenSpec(TimedOpenScheduleModeManual)
	wlSpec.Name = "Whitelist Only"
	wlSpec.GroupID = 12
	wlSpec.Audience = TimedOpenAudienceRule{
		Mode:             TimedOpenAudienceModeWhitelist,
		WhitelistUserIDs: []int64{777, 778},
	}

	// Campaign 4: filtered mode where user 501 is whitelisted -> bypasses all filters (zero extra DB checks).
	wlBypassSpec := makeTimedOpenSpec(TimedOpenScheduleModeManual)
	wlBypassSpec.Name = "Whitelist Bypass"
	wlBypassSpec.GroupID = 13
	wlBypassSpec.Audience = TimedOpenAudienceRule{
		Mode:               TimedOpenAudienceModeFiltered,
		WhitelistUserIDs:   []int64{501},
		RequireRealPayment: true,
		MinBalance:         999999,
		SubscriptionFilter: TimedOpenSubscriptionFilterHasActive,
	}

	// Campaign 5: user 501 has permanent access to group 14 despite failing min_balance -> already_permanent=true, can_bind_now=true.
	permSpec := makeTimedOpenSpec(TimedOpenScheduleModeManual)
	permSpec.Name = "Permanent Group Campaign"
	permSpec.GroupID = 14
	permSpec.StartsAt = now.Add(2 * time.Hour) // even in prewarm, permanent users can bind
	permSpec.EndsAt = now.Add(48 * time.Hour)
	permSpec.PreviewAheadHours = 24
	permSpec.Audience = TimedOpenAudienceRule{
		Mode:       TimedOpenAudienceModeFiltered,
		MinBalance: 900000,
	}

	cache.ReplaceSnapshotForTest(map[int64]TimedOpenCampaignSpec{
		1: blacklistedSpec,
		2: filteredSpec,
		3: wlSpec,
		4: wlBypassSpec,
		5: permSpec,
	}, []TimedOpenWindowDTO{
		{ID: 101, CampaignID: 1, GroupID: 10, StartsAt: now.Add(-time.Minute), EndsAt: now.Add(time.Hour), Status: TimedOpenWindowStatusScheduled},
		{ID: 102, CampaignID: 2, GroupID: 11, StartsAt: now.Add(-time.Minute), EndsAt: now.Add(time.Hour), Status: TimedOpenWindowStatusScheduled},
		{ID: 103, CampaignID: 3, GroupID: 12, StartsAt: now.Add(-time.Minute), EndsAt: now.Add(time.Hour), Status: TimedOpenWindowStatusScheduled},
		{ID: 104, CampaignID: 4, GroupID: 13, StartsAt: now.Add(-time.Minute), EndsAt: now.Add(time.Hour), Status: TimedOpenWindowStatusScheduled},
	})

	user := &User{
		ID:                   501,
		Status:               StatusActive,
		RestrictPublicGroups: true,
		CreatedAt:            now.Add(-50 * time.Hour), // 2 full days
		SignupSource:         "github",
		TotalRecharged:       25,
		Balance:              10,
		AllowedGroups:        []int64{14}, // permanent access to group 14
	}
	groupRepo := &timedOpenListGroupRepoStub{groups: map[int64]*Group{
		10: {ID: 10, Name: "G10", Platform: PlatformOpenAI, Status: StatusActive, IsExclusive: true, SubscriptionType: SubscriptionTypeStandard, RateMultiplier: 1},
		11: {ID: 11, Name: "G11", Platform: PlatformOpenAI, Status: StatusActive, IsExclusive: true, SubscriptionType: SubscriptionTypeStandard, RateMultiplier: 1},
		12: {ID: 12, Name: "G12", Platform: PlatformOpenAI, Status: StatusActive, IsExclusive: true, SubscriptionType: SubscriptionTypeStandard, RateMultiplier: 1},
		13: {ID: 13, Name: "G13", Platform: PlatformOpenAI, Status: StatusActive, IsExclusive: true, SubscriptionType: SubscriptionTypeStandard, RateMultiplier: 1},
		14: {ID: 14, Name: "G14", Platform: PlatformOpenAI, Status: StatusActive, IsExclusive: true, SubscriptionType: SubscriptionTypeStandard, RateMultiplier: 1},
		21: {ID: 21, Name: "分组A", Platform: PlatformAnthropic, Status: StatusActive, IsExclusive: true, SubscriptionType: SubscriptionTypeSubscription},
		22: {ID: 22, Name: "分组B", Platform: PlatformOpenAI, Status: StatusActive, IsExclusive: true, SubscriptionType: SubscriptionTypeSubscription},
	}}
	userRepo := &multiGroupUserRepoStub{users: map[int64]*User{501: user}}
	apiKeyRepo := &timedOpenListAPIKeyRepoStub{}
	subRepo := &timedOpenListSubRepoStub{}

	m := &MarketingService{
		timedOpen: cache,
		keys: &APIKeyService{
			userRepo:    userRepo,
			groupRepo:   groupRepo,
			apiKeyRepo:  apiKeyRepo,
			userSubRepo: subRepo,
			timedOpen:   cache,
		},
	}

	items, err := m.ListUserTimedOpenCampaigns(ctx, 501, nil)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())

	// Blacklisted campaign 1 MUST be absent; remaining 4 campaigns returned in ID order.
	require.Len(t, items, 4)
	byID := make(map[int64]UserTimedOpenItem, len(items))
	for _, it := range items {
		byID[it.CampaignID] = it
	}
	_, hasBlacklisted := byID[1]
	require.False(t, hasBlacklisted, "blacklisted campaign must be hidden from user list")

	// Blacklisted user is still blocked in ListBindableGroups and EvaluateAccess.
	bindable := cache.ListBindableGroups(ctx, user, now, nil)
	_, bindable10 := bindable[10]
	require.False(t, bindable10)
	require.Equal(t, "blacklisted", cache.EvaluateAccess(ctx, user, 10, now, nil).Reason)

	// Campaign 2: all 7 checks returned without short-circuiting, with thresholds & current values.
	c2 := byID[2]
	require.False(t, c2.Eligible)
	require.Equal(t, "restricted_public_user", c2.IneligibleReason)
	require.False(t, c2.CanBindNow)
	require.Len(t, c2.EligibilityChecks, 7)

	require.Equal(t, "restricted_public_user", c2.EligibilityChecks[0].Code)
	require.False(t, c2.EligibilityChecks[0].Passed)

	require.Equal(t, "min_account_age_days", c2.EligibilityChecks[1].Code)
	require.False(t, c2.EligibilityChecks[1].Passed)
	require.NotNil(t, c2.EligibilityChecks[1].RequiredDays)
	require.Equal(t, 7, *c2.EligibilityChecks[1].RequiredDays)
	require.NotNil(t, c2.EligibilityChecks[1].CurrentDays)
	require.Equal(t, 2, *c2.EligibilityChecks[1].CurrentDays)

	require.Equal(t, "signup_source", c2.EligibilityChecks[2].Code)
	require.False(t, c2.EligibilityChecks[2].Passed)
	require.Equal(t, []string{"email", "linuxdo"}, c2.EligibilityChecks[2].AllowedSources)
	require.Equal(t, "github", c2.EligibilityChecks[2].CurrentSource)

	require.Equal(t, "min_total_recharged", c2.EligibilityChecks[3].Code)
	require.False(t, c2.EligibilityChecks[3].Passed)
	require.InDelta(t, 100.0, *c2.EligibilityChecks[3].RequiredAmount, 1e-9)
	require.InDelta(t, 25.0, *c2.EligibilityChecks[3].CurrentAmount, 1e-9)

	require.Equal(t, "require_real_payment", c2.EligibilityChecks[4].Code)
	require.False(t, c2.EligibilityChecks[4].Passed)

	require.Equal(t, "min_balance", c2.EligibilityChecks[5].Code)
	require.False(t, c2.EligibilityChecks[5].Passed)
	require.InDelta(t, 900000.0, *c2.EligibilityChecks[5].RequiredAmount, 1e-9)
	require.InDelta(t, 99141.57, *c2.EligibilityChecks[5].CurrentAmount, 1e-9)

	require.Equal(t, "subscription_required", c2.EligibilityChecks[6].Code)
	require.False(t, c2.EligibilityChecks[6].Passed)
	require.Equal(t, []string{"分组A", "分组B"}, c2.EligibilityChecks[6].SubscriptionGroupNames)

	// Privacy check: serialized JSON must never leak whitelist/blacklist user IDs (999, 888, 777, 778).
	rawJSON, marshalErr := json.Marshal(items)
	require.NoError(t, marshalErr)
	jsonStr := string(rawJSON)
	require.NotContains(t, jsonStr, "whitelist_user_ids")
	require.NotContains(t, jsonStr, "blacklist_user_ids")
	require.NotContains(t, jsonStr, "777")
	require.NotContains(t, jsonStr, "888")
	require.NotContains(t, jsonStr, "999")

	// Campaign 3: whitelist mode not matched.
	c3 := byID[3]
	require.False(t, c3.Eligible)
	require.Equal(t, "not_in_whitelist", c3.IneligibleReason)
	require.Len(t, c3.EligibilityChecks, 1)
	require.Equal(t, "not_in_whitelist", c3.EligibilityChecks[0].Code)

	// Campaign 4: whitelist bypasses filtered rules.
	c4 := byID[4]
	require.True(t, c4.Eligible)
	require.Empty(t, c4.IneligibleReason)
	require.Empty(t, c4.EligibilityChecks)
	require.True(t, c4.CanBindNow)

	// Campaign 5: permanent access sets already_permanent=true and can_bind_now=true even when ineligible/prewarm.
	c5 := byID[5]
	require.True(t, c5.AlreadyPermanent)
	require.True(t, c5.CanBindNow)
	require.False(t, c5.Eligible)
}

func TestTimedOpenMultiGroupSubscriptionAndSubCacheInvalidation(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	cache := NewTimedOpenRuntimeCache(db, nil)

	// First call: multi-group SQL includes user_subscription_groups EXISTS; returns true (cached for 15s).
	mock.ExpectQuery(`SELECT EXISTS\(\s*SELECT 1 FROM user_subscriptions us.*us\.group_id = ANY\(\$2\).*OR EXISTS \(\s*SELECT 1 FROM user_subscription_groups usg\s*WHERE usg\.subscription_id = us\.id\s*AND usg\.group_id = ANY\(\$2\)`).
		WithArgs(int64(77), "{21,22}").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))

	hasSub, err := cache.hasActiveSubscription(ctx, 77, 1, []int64{21, 22}, now)
	require.NoError(t, err)
	require.True(t, hasSub)

	// Second call within TTL hits subCache (no new SQL expected).
	hasSubCached, err := cache.hasActiveSubscription(ctx, 77, 1, []int64{21, 22}, now.Add(5*time.Second))
	require.NoError(t, err)
	require.True(t, hasSubCached)

	// Changing groupIDs uses a distinct cache key and queries DB immediately.
	mock.ExpectQuery(`SELECT EXISTS\(\s*SELECT 1 FROM user_subscriptions us.*user_subscription_groups usg`).
		WithArgs(int64(77), "{23}").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))

	hasSubOtherGroup, err := cache.hasActiveSubscription(ctx, 77, 1, []int64{23}, now.Add(5*time.Second))
	require.NoError(t, err)
	require.False(t, hasSubOtherGroup)

	// Reload() clears subCache immediately (no stale 15s cache after rule republish).
	mock.ExpectQuery(`SELECT id, published\s*FROM marketing_campaigns`).
		WithArgs(CampaignTypeGroupTimedOpen).
		WillReturnRows(sqlmock.NewRows([]string{"id", "published"}))
	require.NoError(t, cache.Reload(ctx))

	// Re-querying original groupIDs after Reload() hits DB again instead of returning stale true.
	mock.ExpectQuery(`SELECT EXISTS\(\s*SELECT 1 FROM user_subscriptions us.*user_subscription_groups usg`).
		WithArgs(int64(77), "{21,22}").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))

	hasSubAfterReload, err := cache.hasActiveSubscription(ctx, 77, 1, []int64{21, 22}, now.Add(6*time.Second))
	require.NoError(t, err)
	require.False(t, hasSubAfterReload)

	// NotifyChanged() also clears subCache immediately.
	mock.ExpectQuery(`SELECT id, published\s*FROM marketing_campaigns`).
		WithArgs(CampaignTypeGroupTimedOpen).
		WillReturnRows(sqlmock.NewRows([]string{"id", "published"}))
	cache.NotifyChanged(ctx)

	mock.ExpectQuery(`SELECT EXISTS\(\s*SELECT 1 FROM user_subscriptions us.*user_subscription_groups usg`).
		WithArgs(int64(77), "{21,22}").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	hasSubAfterNotify, err := cache.hasActiveSubscription(ctx, 77, 1, []int64{21, 22}, now.Add(7*time.Second))
	require.NoError(t, err)
	require.True(t, hasSubAfterNotify)

	// Verify has_active vs no_active evaluation using the multi-group check.
	specNoActive := makeTimedOpenSpec(TimedOpenScheduleModeManual)
	specNoActive.Audience = TimedOpenAudienceRule{
		Mode:                 TimedOpenAudienceModeFiltered,
		SubscriptionFilter:   TimedOpenSubscriptionFilterNoActive,
		SubscriptionGroupIDs: []int64{21, 22},
	}
	cache.ReplaceSnapshotForTest(map[int64]TimedOpenCampaignSpec{1: specNoActive}, []TimedOpenWindowDTO{
		{ID: 1, CampaignID: 1, GroupID: 10, StartsAt: now.Add(-time.Minute), EndsAt: now.Add(time.Hour), Status: TimedOpenWindowStatusScheduled},
	})
	mock.ExpectQuery(`SELECT EXISTS\(\s*SELECT 1 FROM user_subscriptions us.*user_subscription_groups usg`).
		WithArgs(int64(77), "{21,22}").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	resNoActive := cache.EvaluateAccess(ctx, &User{ID: 77}, 10, now, nil)
	require.Equal(t, TimedOpenDecisionDenied, resNoActive.Decision)
	require.Equal(t, "subscription_excluded", resNoActive.Reason)

	require.NoError(t, mock.ExpectationsWereMet())
}

func TestTimedOpenRealPaymentIncludesSubscriptionAndInvalidateCache(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	cache := NewTimedOpenRuntimeCache(db, nil)

	// Nil receiver safety.
	var nilCache *TimedOpenRuntimeCache
	nilCache.InvalidateRealPaymentCache(42)
	nilCache.InvalidateUserSubscriptionCache(42)

	// Query checks both marketing_first_payments AND payment_orders (balance + subscription external paid).
	realPayPattern := `SELECT \(\s*EXISTS\(SELECT 1 FROM marketing_first_payments WHERE user_id = \$1\)\s*OR EXISTS\(\s*SELECT 1 FROM payment_orders.*order_type IN \('balance', 'subscription'\).*status = 'COMPLETED'.*completed_at IS NOT NULL.*pay_amount > 0.*paid_at IS NOT NULL.*payment_type <> 'balance'.*trim\(payment_trade_no\) <> ''.*trim\(out_trade_no\) <> ''`

	mock.ExpectQuery(realPayPattern).
		WithArgs(int64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	mock.ExpectQuery(realPayPattern).
		WithArgs(int64(99)).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))

	paid42, err := cache.hasRealPayment(ctx, 42, now)
	require.NoError(t, err)
	require.False(t, paid42)

	paid99, err := cache.hasRealPayment(ctx, 99, now)
	require.NoError(t, err)
	require.False(t, paid99)

	// Within 5m TTL, negative result is served from cache.
	paid42Cached, err := cache.hasRealPayment(ctx, 42, now.Add(time.Minute))
	require.NoError(t, err)
	require.False(t, paid42Cached)

	// InvalidateRealPaymentCache(42) immediately evicts user 42 while leaving user 99 cached.
	cache.InvalidateRealPaymentCache(42)

	mock.ExpectQuery(realPayPattern).
		WithArgs(int64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))

	paid42After, err := cache.hasRealPayment(ctx, 42, now.Add(time.Minute))
	require.NoError(t, err)
	require.True(t, paid42After)

	// User 99 still served from cache without DB query.
	paid99StillCached, err := cache.hasRealPayment(ctx, 99, now.Add(time.Minute))
	require.NoError(t, err)
	require.False(t, paid99StillCached)

	require.NoError(t, mock.ExpectationsWereMet())
}

func TestTimedOpenInvalidateAfterPaymentHelper(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	timedOpenCache := NewTimedOpenRuntimeCache(nil, nil)

	// Nil safety.
	var nilSvc *PaymentService
	nilSvc.invalidateTimedOpenAfterPayment(&dbent.PaymentOrder{UserID: 42})
	(&PaymentService{}).invalidateTimedOpenAfterPayment(&dbent.PaymentOrder{UserID: 42})
	(&PaymentService{Marketing: &MarketingService{}}).invalidateTimedOpenAfterPayment(&dbent.PaymentOrder{UserID: 42})
	(&PaymentService{Marketing: &MarketingService{timedOpen: timedOpenCache}}).invalidateTimedOpenAfterPayment(nil)

	svc := &PaymentService{Marketing: &MarketingService{timedOpen: timedOpenCache}}

	// External balance payment invalidates realPayCache immediately.
	timedOpenCache.realPayCache.Store(int64(42), timedOpenBoolCacheEntry{value: false, expiresAt: now.Add(5 * time.Minute)})
	svc.invalidateTimedOpenAfterPayment(&dbent.PaymentOrder{
		UserID:      42,
		OrderType:   payment.OrderTypeBalance,
		PaymentType: payment.TypeAlipay,
	})
	_, stillCached := timedOpenCache.realPayCache.Load(int64(42))
	require.False(t, stillCached)

	// External subscription payment invalidates BOTH realPayCache and subCache.
	timedOpenCache.realPayCache.Store(int64(43), timedOpenBoolCacheEntry{value: false, expiresAt: now.Add(5 * time.Minute)})
	timedOpenCache.subCache.Store(timedOpenSubCacheKey{userID: 43, campaignID: 1}, timedOpenBoolCacheEntry{value: false, expiresAt: now.Add(15 * time.Second)})
	svc.invalidateTimedOpenAfterPayment(&dbent.PaymentOrder{
		UserID:      43,
		OrderType:   payment.OrderTypeSubscription,
		PaymentType: payment.TypeStripe,
	})
	_, realPay43 := timedOpenCache.realPayCache.Load(int64(43))
	_, sub43 := timedOpenCache.subCache.Load(timedOpenSubCacheKey{userID: 43, campaignID: 1})
	require.False(t, realPay43)
	require.False(t, sub43)

	// Balance-paid subscription must NOT evict realPayCache, but DOES evict subCache.
	timedOpenCache.realPayCache.Store(int64(44), timedOpenBoolCacheEntry{value: false, expiresAt: now.Add(5 * time.Minute)})
	timedOpenCache.subCache.Store(timedOpenSubCacheKey{userID: 44, campaignID: 1}, timedOpenBoolCacheEntry{value: false, expiresAt: now.Add(15 * time.Second)})
	svc.invalidateTimedOpenAfterPayment(&dbent.PaymentOrder{
		UserID:      44,
		OrderType:   payment.OrderTypeSubscription,
		PaymentType: payment.TypeBalance,
	})
	_, realPay44 := timedOpenCache.realPayCache.Load(int64(44))
	_, sub44 := timedOpenCache.subCache.Load(timedOpenSubCacheKey{userID: 44, campaignID: 1})
	require.True(t, realPay44)
	require.False(t, sub44)
}
