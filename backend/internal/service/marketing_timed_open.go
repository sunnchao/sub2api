package service

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"fmt"
	mathrand "math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	CampaignTypeRechargeTokenBenefit = "recharge_token_benefit"
	CampaignTypeGroupTimedOpen       = "group_timed_open"

	TimedOpenVisibilityAdvancePreview = "advance_preview"
	TimedOpenVisibilityBlindBox       = "blind_box"

	TimedOpenScheduleModeManual     = "manual"
	TimedOpenScheduleModeAutoRandom = "auto_random"

	TimedOpenScheduleSourceManual      = "manual"
	TimedOpenScheduleSourceWeekdayRule = "weekday_rule"
	TimedOpenScheduleSourceAutoRandom  = "auto_random"
	TimedOpenScheduleSourceOverride    = "override"

	TimedOpenWindowStatusScheduled = "scheduled"
	TimedOpenWindowStatusCancelled = "cancelled"

	TimedOpenAudienceModeAll       = "all"
	TimedOpenAudienceModeFiltered  = "filtered"
	TimedOpenAudienceModeWhitelist = "whitelist"

	TimedOpenSubscriptionFilterAny       = "any"
	TimedOpenSubscriptionFilterHasActive = "has_active"
	TimedOpenSubscriptionFilterNoActive  = "no_active"

	TimedOpenStatusOpen        = "open"
	TimedOpenStatusUpcoming    = "upcoming"
	TimedOpenStatusClosedToday = "closed_today"
	TimedOpenStatusBlindBox    = "blind_box"
	TimedOpenStatusPrewarm     = "prewarm"
	TimedOpenStatusEnded       = "ended"
)

var allowedTimedOpenSteps = []int{1, 5, 10, 15, 30, 60, 120}

// validTimedOpenSignupSources mirrors the users.signup_source DB CHECK constraint.
var validTimedOpenSignupSources = []string{
	"email",
	"linuxdo",
	"wechat",
	"oidc",
	"github",
	"google",
	"dingtalk",
	"newapi",
}

// IsValidTimedOpenSignupSource reports whether s (after lowercasing/trimming) is a supported signup source.
func IsValidTimedOpenSignupSource(s string) bool {
	return slices.Contains(validTimedOpenSignupSources, strings.ToLower(strings.TrimSpace(s)))
}

// TimedOpenEligibilityCheck describes a single audience eligibility rule evaluated
// for user-facing display (carrying threshold and current values without leaking
// whitelist/blacklist user IDs).
type TimedOpenEligibilityCheck struct {
	Code                   string   `json:"code"`
	Passed                 bool     `json:"passed"`
	RequiredAmount         *float64 `json:"required_amount,omitempty"`
	CurrentAmount          *float64 `json:"current_amount,omitempty"`
	RequiredDays           *int     `json:"required_days,omitempty"`
	CurrentDays            *int     `json:"current_days,omitempty"`
	AllowedSources         []string `json:"allowed_sources,omitempty"`
	CurrentSource          string   `json:"current_source,omitempty"`
	SubscriptionGroupNames []string `json:"subscription_group_names,omitempty"`
}

// TimedOpenGrant is transient request metadata attached only when a user without
// permanent or subscription access is admitted by a group_timed_open campaign.
type TimedOpenGrant struct {
	CampaignID int64
	WindowID   int64
	EndsAt     time.Time
}

// GroupTimedOpenInfo exposes user-facing timed-open metadata on group DTOs.
// For blind_box campaigns before a window opens, future timestamps MUST remain nil.
type GroupTimedOpenInfo struct {
	GrantOnly           bool           `json:"grant_only"`
	CampaignID          int64          `json:"campaign_id"`
	CampaignName        string         `json:"campaign_name"`
	Status              string         `json:"status"`
	BlindBox            bool           `json:"blind_box"`
	CurrentWindowEndsAt *time.Time     `json:"current_window_ends_at"`
	NextWindowStartsAt  *time.Time     `json:"next_window_starts_at"`
	NextWindowEndsAt    *time.Time     `json:"next_window_ends_at"`
	WindowLocation      *time.Location `json:"-"`
}

// TimedOpenTimeRange represents a local wall-clock interval [Start, End) in HH:MM.
// End <= Start denotes a cross-midnight interval ending on the next local date.
type TimedOpenTimeRange struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

type TimedOpenManualRule struct {
	DefaultWindows []TimedOpenTimeRange            `json:"default_windows"`
	WeekdayRules   map[string][]TimedOpenTimeRange `json:"weekday_rules,omitempty"`
}

type TimedOpenRandomRule struct {
	AllowedStart         string `json:"allowed_start"`
	AllowedEnd           string `json:"allowed_end"`
	SegmentsMin          int    `json:"segments_min"`
	SegmentsMax          int    `json:"segments_max"`
	DurationMinMinutes   int    `json:"duration_min_minutes"`
	DurationMaxMinutes   int    `json:"duration_max_minutes"`
	TotalDailyMinutesCap int    `json:"total_daily_minutes_cap"`
	MinGapMinutes        int    `json:"min_gap_minutes"`
	StepMinutes          int    `json:"step_minutes"`
	ActiveWeekdays       []int  `json:"active_weekdays"`
	GenerateAheadDays    int    `json:"generate_ahead_days"`
}

type TimedOpenAudienceRule struct {
	Mode                         string   `json:"mode"`
	IncludeRestrictedPublicUsers bool     `json:"include_restricted_public_users"`
	WhitelistUserIDs             []int64  `json:"whitelist_user_ids,omitempty"`
	BlacklistUserIDs             []int64  `json:"blacklist_user_ids,omitempty"`
	MinAccountAgeDays            int      `json:"min_account_age_days"`
	MinTotalRecharged            float64  `json:"min_total_recharged"`
	RequireRealPayment           bool     `json:"require_real_payment"`
	MinBalance                   float64  `json:"min_balance"`
	AllowedSignupSources         []string `json:"allowed_signup_sources,omitempty"`
	SubscriptionFilter           string   `json:"subscription_filter"`
	SubscriptionGroupIDs         []int64  `json:"subscription_group_ids,omitempty"`
}

type TimedOpenCampaignSpec struct {
	Name              string                `json:"name"`
	Description       string                `json:"description,omitempty"`
	GroupID           int64                 `json:"group_id"`
	StartsAt          time.Time             `json:"starts_at"`
	EndsAt            time.Time             `json:"ends_at"`
	Timezone          string                `json:"timezone"`
	VisibilityMode    string                `json:"visibility_mode"`
	AllowPrebind      *bool                 `json:"allow_prebind,omitempty"`
	PreviewAheadHours int                   `json:"preview_ahead_hours"`
	ScheduleMode      string                `json:"schedule_mode"`
	ManualRule        TimedOpenManualRule   `json:"manual_rule"`
	RandomRule        TimedOpenRandomRule   `json:"random_rule"`
	Audience          TimedOpenAudienceRule `json:"audience"`
}

func (s *TimedOpenCampaignSpec) PrebindAllowed() bool {
	if s == nil || s.AllowPrebind == nil {
		return true
	}
	return *s.AllowPrebind
}

func (s *TimedOpenCampaignSpec) Location() (*time.Location, error) {
	tz := strings.TrimSpace(s.Timezone)
	if tz == "" {
		tz = "Asia/Shanghai"
	}
	return time.LoadLocation(tz)
}

func (s *TimedOpenCampaignSpec) Normalize() {
	if strings.TrimSpace(s.Timezone) == "" {
		s.Timezone = "Asia/Shanghai"
	}
	if strings.TrimSpace(s.VisibilityMode) == "" {
		s.VisibilityMode = TimedOpenVisibilityAdvancePreview
	}
	if s.AllowPrebind == nil {
		t := true
		s.AllowPrebind = &t
	}
	if strings.TrimSpace(s.ScheduleMode) == "" {
		s.ScheduleMode = TimedOpenScheduleModeManual
	}
	if strings.TrimSpace(s.Audience.Mode) == "" {
		s.Audience.Mode = TimedOpenAudienceModeAll
	}
	if strings.TrimSpace(s.Audience.SubscriptionFilter) == "" {
		s.Audience.SubscriptionFilter = TimedOpenSubscriptionFilterAny
	}
	if s.ScheduleMode == TimedOpenScheduleModeAutoRandom {
		if s.RandomRule.StepMinutes == 0 {
			s.RandomRule.StepMinutes = 15
		}
		if s.RandomRule.SegmentsMin == 0 {
			s.RandomRule.SegmentsMin = 1
		}
		if s.RandomRule.SegmentsMax == 0 {
			s.RandomRule.SegmentsMax = s.RandomRule.SegmentsMin
		}
		if len(s.RandomRule.ActiveWeekdays) == 0 {
			s.RandomRule.ActiveWeekdays = []int{1, 2, 3, 4, 5, 6, 0}
		}
		if s.RandomRule.GenerateAheadDays < 0 {
			s.RandomRule.GenerateAheadDays = 0
		}
	}
	for i := range s.Audience.AllowedSignupSources {
		s.Audience.AllowedSignupSources[i] = strings.ToLower(strings.TrimSpace(s.Audience.AllowedSignupSources[i]))
	}
	s.Audience.WhitelistUserIDs = dedupePositiveIDs(s.Audience.WhitelistUserIDs)
	s.Audience.BlacklistUserIDs = dedupePositiveIDs(s.Audience.BlacklistUserIDs)
	s.Audience.SubscriptionGroupIDs = dedupePositiveIDs(s.Audience.SubscriptionGroupIDs)
	s.Audience.AllowedSignupSources = dedupeNonEmptyStrings(s.Audience.AllowedSignupSources)
}

func (s *TimedOpenCampaignSpec) Validate() error {
	if s == nil {
		return invalidTimedOpen("Timed open campaign spec is required")
	}
	s.Normalize()
	if strings.TrimSpace(s.Name) == "" {
		return invalidTimedOpen("Campaign name is required")
	}
	if s.GroupID <= 0 {
		return invalidTimedOpen("Target group_id is required")
	}
	if s.StartsAt.IsZero() || s.EndsAt.IsZero() || !s.EndsAt.After(s.StartsAt) {
		return invalidTimedOpen("Valid starts_at and ends_at (ends_at > starts_at) are required")
	}
	if _, err := s.Location(); err != nil {
		return invalidTimedOpen(fmt.Sprintf("Invalid timezone %q", s.Timezone))
	}
	if s.VisibilityMode != TimedOpenVisibilityAdvancePreview && s.VisibilityMode != TimedOpenVisibilityBlindBox {
		return invalidTimedOpen("visibility_mode must be advance_preview or blind_box")
	}
	if s.PreviewAheadHours < 0 || s.PreviewAheadHours > 720 {
		return invalidTimedOpen("preview_ahead_hours must be between 0 and 720")
	}
	switch s.ScheduleMode {
	case TimedOpenScheduleModeManual:
		if err := validateManualRule(s.ManualRule); err != nil {
			return err
		}
	case TimedOpenScheduleModeAutoRandom:
		if err := validateRandomRule(s.RandomRule); err != nil {
			return err
		}
	default:
		return invalidTimedOpen("schedule_mode must be manual or auto_random")
	}
	return validateAudienceRule(s.Audience)
}

func invalidTimedOpen(msg string) error {
	return infraerrors.BadRequest("INVALID_TIMED_OPEN_CAMPAIGN", msg)
}

func parseStrictHHMM(raw string) (int, bool) {
	s := strings.TrimSpace(raw)
	if len(s) != 5 || s[2] != ':' {
		return 0, false
	}
	return parseMinutes(s)
}

func parseTimeRangeSpan(r TimedOpenTimeRange) (startMin, endMin int, err error) {
	st, ok := parseStrictHHMM(r.Start)
	if !ok {
		return 0, 0, invalidTimedOpen(fmt.Sprintf("Invalid start time %q (expected HH:MM)", r.Start))
	}
	en, ok := parseStrictHHMM(r.End)
	if !ok {
		return 0, 0, invalidTimedOpen(fmt.Sprintf("Invalid end time %q (expected HH:MM)", r.End))
	}
	// End <= Start represents a cross-midnight span ending on the next local date.
	// 00:00 -> 00:00 is ambiguous and rejected.
	if st == en {
		return 0, 0, invalidTimedOpen(fmt.Sprintf("Window start and end cannot be identical (%s-%s)", r.Start, r.End))
	}
	if en < st {
		en += 1440
	}
	return st, en, nil
}

func validateTimeRanges(ranges []TimedOpenTimeRange) error {
	type span struct{ s, e int }
	spans := make([]span, 0, len(ranges))
	for _, r := range ranges {
		st, en, err := parseTimeRangeSpan(r)
		if err != nil {
			return err
		}
		spans = append(spans, span{s: st, e: en})
	}
	slices.SortFunc(spans, func(a, b span) int {
		if a.s != b.s {
			return a.s - b.s
		}
		return a.e - b.e
	})
	for i := 1; i < len(spans); i++ {
		if spans[i].s < spans[i-1].e {
			return invalidTimedOpen("Configured time windows must not overlap")
		}
	}
	return nil
}

func validateManualRule(rule TimedOpenManualRule) error {
	if len(rule.DefaultWindows) == 0 && len(rule.WeekdayRules) == 0 {
		return invalidTimedOpen("Manual rule requires default_windows or weekday_rules")
	}
	if len(rule.DefaultWindows) > 12 {
		return invalidTimedOpen("Too many default windows (max 12)")
	}
	if err := validateTimeRanges(rule.DefaultWindows); err != nil {
		return err
	}
	for dayKey, ranges := range rule.WeekdayRules {
		d, err := strconv.Atoi(strings.TrimSpace(dayKey))
		if err != nil || d < 0 || d > 6 {
			return invalidTimedOpen(fmt.Sprintf("Invalid weekday rule key %q (expected 0-6)", dayKey))
		}
		if len(ranges) > 12 {
			return invalidTimedOpen("Too many windows in weekday rule (max 12)")
		}
		if err := validateTimeRanges(ranges); err != nil {
			return err
		}
	}
	return nil
}

func validateRandomRule(rule TimedOpenRandomRule) error {
	st, en, err := parseTimeRangeSpan(TimedOpenTimeRange{Start: rule.AllowedStart, End: rule.AllowedEnd})
	if err != nil {
		return invalidTimedOpen("Invalid random_rule allowed_start / allowed_end: " + err.Error())
	}
	rangeMinutes := en - st
	if !slices.Contains(allowedTimedOpenSteps, rule.StepMinutes) {
		return invalidTimedOpen("step_minutes must be one of 1, 5, 10, 15, 30, 60, 120")
	}
	if rule.SegmentsMin < 1 || rule.SegmentsMax < rule.SegmentsMin || rule.SegmentsMax > 8 {
		return invalidTimedOpen("segments_min must be >= 1 and segments_max in [segments_min, 8]")
	}
	if rule.DurationMinMinutes < 1 || rule.DurationMaxMinutes < rule.DurationMinMinutes || rule.DurationMaxMinutes > rangeMinutes {
		return invalidTimedOpen("Invalid duration_min_minutes / duration_max_minutes for allowed range")
	}
	if rule.MinGapMinutes < 0 || rule.MinGapMinutes > 1440 {
		return invalidTimedOpen("min_gap_minutes must be between 0 and 1440")
	}
	if rule.GenerateAheadDays < 0 || rule.GenerateAheadDays > 7 {
		return invalidTimedOpen("generate_ahead_days must be between 0 and 7")
	}
	for _, wd := range rule.ActiveWeekdays {
		if wd < 0 || wd > 6 {
			return invalidTimedOpen("active_weekdays entries must be between 0 (Sunday) and 6 (Saturday)")
		}
	}

	step := rule.StepMinutes
	rangeSteps := rangeMinutes / step
	minDurSteps := ceilDiv(rule.DurationMinMinutes, step)
	maxDurSteps := rule.DurationMaxMinutes / step
	gapSteps := ceilDiv(rule.MinGapMinutes, step)
	if minDurSteps <= 0 || maxDurSteps < minDurSteps {
		return invalidTimedOpen("Duration range contains no valid multiple of step_minutes")
	}
	requiredSteps := rule.SegmentsMax*minDurSteps + (rule.SegmentsMax-1)*gapSteps
	if requiredSteps > rangeSteps {
		return invalidTimedOpen("Allowed time range is too short for segments_max, duration_min_minutes, and min_gap_minutes")
	}
	if rule.TotalDailyMinutesCap > 0 {
		capSteps := rule.TotalDailyMinutesCap / step
		if capSteps < rule.SegmentsMin*minDurSteps {
			return invalidTimedOpen("total_daily_minutes_cap is smaller than segments_min * aligned duration_min_minutes")
		}
		if capSteps < rule.SegmentsMax*minDurSteps {
			return invalidTimedOpen("total_daily_minutes_cap is smaller than segments_max * aligned duration_min_minutes")
		}
	}
	return nil
}

func validateAudienceRule(rule TimedOpenAudienceRule) error {
	switch rule.Mode {
	case TimedOpenAudienceModeAll, TimedOpenAudienceModeFiltered, TimedOpenAudienceModeWhitelist:
	default:
		return invalidTimedOpen("audience.mode must be all, filtered, or whitelist")
	}
	if rule.MinAccountAgeDays < 0 || rule.MinAccountAgeDays > 36500 {
		return invalidTimedOpen("min_account_age_days must be between 0 and 36500")
	}
	if rule.MinTotalRecharged < 0 || rule.MinBalance < 0 {
		return invalidTimedOpen("min_total_recharged and min_balance must be non-negative")
	}
	switch rule.SubscriptionFilter {
	case TimedOpenSubscriptionFilterAny, TimedOpenSubscriptionFilterHasActive, TimedOpenSubscriptionFilterNoActive:
	default:
		return invalidTimedOpen("subscription_filter must be any, has_active, or no_active")
	}
	if rule.Mode == TimedOpenAudienceModeWhitelist && len(rule.WhitelistUserIDs) == 0 {
		return invalidTimedOpen("whitelist mode requires at least one whitelist user ID")
	}
	for _, src := range rule.AllowedSignupSources {
		if !IsValidTimedOpenSignupSource(src) {
			return invalidTimedOpen(fmt.Sprintf("Invalid signup source %q (allowed: %s)", src, strings.Join(validTimedOpenSignupSources, ", ")))
		}
	}
	return nil
}

// TimedOpenMaterializedWindow is a single UTC interval produced for a local schedule date.
type TimedOpenMaterializedWindow struct {
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
}

// TimedOpenDayPreview is the output of GenerateDailyWindows / PreviewTimedOpenSchedule.
type TimedOpenDayPreview struct {
	ScheduleDate string                        `json:"schedule_date"`
	Weekday      int                           `json:"weekday"`
	Timezone     string                        `json:"timezone"`
	Source       string                        `json:"source"`
	Seed         *int64                        `json:"seed,omitempty"`
	IsClosed     bool                          `json:"is_closed"`
	Windows      []TimedOpenMaterializedWindow `json:"windows"`
}

func cryptoSeed() int64 {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return time.Now().UnixNano()
	}
	return int64(binary.LittleEndian.Uint64(buf[:]) & 0x7fffffffffffffff)
}

func ceilDiv(a, b int) int {
	if a <= 0 {
		return 0
	}
	return (a + b - 1) / b
}

// Store a local calendar date as a date-only value for weekday selection and
// arithmetic. Some timezones skip midnight, which can normalize to yesterday.
func timedOpenCalendarDate(local time.Time) time.Time {
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
}

func localWindowToUTC(day time.Time, loc *time.Location, startMin, endMin int) TimedOpenMaterializedWindow {
	// Each endpoint is a wall clock reading, including on 23/25-hour days.
	// Try the earlier offset first so a repeated time resolves consistently.
	at := func(minute int) time.Time {
		wall := time.Date(day.Year(), day.Month(), day.Day(), 0, minute, 0, 0, time.UTC)
		_, before := wall.Add(-24 * time.Hour).In(loc).Zone()
		first := wall.Add(-time.Duration(before) * time.Second)
		_, offset := first.In(loc).Zone()
		if offset == before {
			return first
		}
		adjusted := wall.Add(-time.Duration(offset) * time.Second)
		if _, actual := adjusted.In(loc).Zone(); actual == offset {
			return adjusted
		}
		// A skipped local time maps to the transition itself. Windows entirely
		// inside the gap collapse to zero and are omitted by clipToCampaignBounds.
		transition, _ := first.In(loc).ZoneBounds()
		return transition.UTC()
	}
	return TimedOpenMaterializedWindow{StartsAt: at(startMin), EndsAt: at(endMin)}
}

func clipToCampaignBounds(win TimedOpenMaterializedWindow, campaignStart, campaignEnd time.Time) (TimedOpenMaterializedWindow, bool) {
	if !campaignStart.IsZero() && win.StartsAt.Before(campaignStart.UTC()) {
		win.StartsAt = campaignStart.UTC()
	}
	if !campaignEnd.IsZero() && win.EndsAt.After(campaignEnd.UTC()) {
		win.EndsAt = campaignEnd.UTC()
	}
	if !win.EndsAt.After(win.StartsAt) {
		return TimedOpenMaterializedWindow{}, false
	}
	return win, true
}

// GenerateDailyWindows deterministically produces the materialized UTC windows for
// the campaign-local calendar date `localDay`. When seed is nil in auto_random mode,
// a fresh crypto/rand seed is generated and returned.
func GenerateDailyWindows(spec TimedOpenCampaignSpec, localDay time.Time, providedSeed *int64) (TimedOpenDayPreview, error) {
	if err := spec.Validate(); err != nil {
		return TimedOpenDayPreview{}, err
	}
	loc, err := spec.Location()
	if err != nil {
		return TimedOpenDayPreview{}, err
	}
	day := timedOpenCalendarDate(localDay)
	wd := int(day.Weekday())
	preview := TimedOpenDayPreview{
		ScheduleDate: day.Format("2006-01-02"),
		Weekday:      wd,
		Timezone:     spec.Timezone,
		Windows:      []TimedOpenMaterializedWindow{},
	}

	switch spec.ScheduleMode {
	case TimedOpenScheduleModeManual:
		ranges := spec.ManualRule.DefaultWindows
		source := TimedOpenScheduleSourceManual
		if spec.ManualRule.WeekdayRules != nil {
			if override, ok := spec.ManualRule.WeekdayRules[strconv.Itoa(wd)]; ok {
				ranges = override
				source = TimedOpenScheduleSourceWeekdayRule
			}
		}
		preview.Source = source
		if len(ranges) == 0 {
			preview.IsClosed = true
			return preview, nil
		}
		for _, r := range ranges {
			st, en, parseErr := parseTimeRangeSpan(r)
			if parseErr != nil {
				return TimedOpenDayPreview{}, parseErr
			}
			w := localWindowToUTC(day, loc, st, en)
			if clipped, ok := clipToCampaignBounds(w, spec.StartsAt, spec.EndsAt); ok {
				preview.Windows = append(preview.Windows, clipped)
			}
		}
		slices.SortFunc(preview.Windows, func(a, b TimedOpenMaterializedWindow) int {
			return a.StartsAt.Compare(b.StartsAt)
		})
		return preview, nil

	case TimedOpenScheduleModeAutoRandom:
		preview.Source = TimedOpenScheduleSourceAutoRandom
		if len(spec.RandomRule.ActiveWeekdays) > 0 && !slices.Contains(spec.RandomRule.ActiveWeekdays, wd) {
			preview.IsClosed = true
			return preview, nil
		}
		seed := cryptoSeed()
		if providedSeed != nil {
			seed = *providedSeed
		}
		preview.Seed = &seed
		spans := generateRandomSpansOneShot(spec.RandomRule, seed)
		for _, sp := range spans {
			w := localWindowToUTC(day, loc, sp[0], sp[1])
			if clipped, ok := clipToCampaignBounds(w, spec.StartsAt, spec.EndsAt); ok {
				preview.Windows = append(preview.Windows, clipped)
			}
		}
		return preview, nil
	default:
		return TimedOpenDayPreview{}, invalidTimedOpen("unsupported schedule_mode")
	}
}

// generateRandomSpansOneShot constructs k strictly non-overlapping, step-aligned
// intervals in a single pass using stars-and-bars gap allocation (no retry loop).
func generateRandomSpansOneShot(rule TimedOpenRandomRule, seed int64) [][2]int {
	st, en, _ := parseTimeRangeSpan(TimedOpenTimeRange{Start: rule.AllowedStart, End: rule.AllowedEnd})
	step := rule.StepMinutes
	rangeSteps := (en - st) / step
	minDurSteps := ceilDiv(rule.DurationMinMinutes, step)
	maxDurSteps := rule.DurationMaxMinutes / step
	gapSteps := ceilDiv(rule.MinGapMinutes, step)

	rng := mathrand.New(mathrand.NewPCG(uint64(seed), uint64(seed)^0x9e3779b97f4a7c15))
	k := rule.SegmentsMin
	if rule.SegmentsMax > rule.SegmentsMin {
		k += rng.IntN(rule.SegmentsMax - rule.SegmentsMin + 1)
	}

	budgetSteps := rangeSteps - (k-1)*gapSteps
	if rule.TotalDailyMinutesCap > 0 {
		capSteps := rule.TotalDailyMinutesCap / step
		if capSteps < budgetSteps {
			budgetSteps = capSteps
		}
	}

	durations := make([]int, k)
	totalDur := 0
	for i := 0; i < k; i++ {
		remainingMin := (k - 1 - i) * minDurSteps
		hi := maxDurSteps
		maxAllowedHere := budgetSteps - totalDur - remainingMin
		if maxAllowedHere < hi {
			hi = maxAllowedHere
		}
		if hi < minDurSteps {
			hi = minDurSteps
		}
		d := minDurSteps
		if hi > minDurSteps {
			d += rng.IntN(hi - minDurSteps + 1)
		}
		durations[i] = d
		totalDur += d
	}

	slack := rangeSteps - totalDur - (k-1)*gapSteps
	if slack < 0 {
		slack = 0
	}

	// Partition slack across (k + 1) buckets: leading, (k - 1) inter-segment extras, trailing.
	// Using k sorted cuts in [0, slack] is uniform over integer compositions.
	cuts := make([]int, k)
	for i := 0; i < k; i++ {
		cuts[i] = rng.IntN(slack + 1)
	}
	slices.Sort(cuts)

	extraGaps := make([]int, k+1)
	prev := 0
	for i := 0; i < k; i++ {
		extraGaps[i] = cuts[i] - prev
		prev = cuts[i]
	}
	extraGaps[k] = slack - prev

	spans := make([][2]int, 0, k)
	cursor := st + extraGaps[0]*step
	for i := 0; i < k; i++ {
		winStart := cursor
		winEnd := cursor + durations[i]*step
		spans = append(spans, [2]int{winStart, winEnd})
		cursor = winEnd
		if i < k-1 {
			cursor += (gapSteps + extraGaps[i+1]) * step
		}
	}
	return spans
}

// PreviewTimedOpenSchedule simulates `days` (1..31) consecutive local days starting at fromDate without writing to DB.
func PreviewTimedOpenSchedule(spec TimedOpenCampaignSpec, fromDate string, days int) ([]TimedOpenDayPreview, error) {
	if err := spec.Validate(); err != nil {
		return nil, err
	}
	if days <= 0 {
		days = 7
	}
	if days > 31 {
		days = 31
	}
	loc, err := spec.Location()
	if err != nil {
		return nil, err
	}
	var startDay time.Time
	if strings.TrimSpace(fromDate) == "" {
		startDay = timedOpenCalendarDate(time.Now().In(loc))
	} else {
		parsed, parseErr := time.Parse(time.DateOnly, strings.TrimSpace(fromDate))
		if parseErr != nil {
			return nil, invalidTimedOpen("from must be YYYY-MM-DD")
		}
		startDay = parsed
	}
	out := make([]TimedOpenDayPreview, 0, days)
	for i := 0; i < days; i++ {
		day := startDay.AddDate(0, 0, i)
		preview, genErr := GenerateDailyWindows(spec, day, nil)
		if genErr != nil {
			return nil, genErr
		}
		out = append(out, preview)
	}
	return out, nil
}

func dedupePositiveIDs(in []int64) []int64 {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[int64]struct{}, len(in))
	out := make([]int64, 0, len(in))
	for _, id := range in {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func dedupeNonEmptyStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, v := range in {
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

func marshalTimedOpenSpec(spec TimedOpenCampaignSpec) (string, error) {
	b, err := json.Marshal(spec)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
