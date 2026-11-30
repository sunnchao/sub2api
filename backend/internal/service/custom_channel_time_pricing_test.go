//go:build unit

package service

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const testDatePricingCutoff = "2027-01-01 00:00:00"

func timeConfig(periods ...ChannelTimePricingPeriod) *ChannelTimePricing {
	return &ChannelTimePricing{Timezone: "Asia/Shanghai", Periods: periods}
}

func onePeriod() []ChannelTimePricingPeriod {
	return []ChannelTimePricingPeriod{{StartTime: "09:00", EndTime: "12:00", Multiplier: 2}}
}

func TestValidateChannelTimePricing(t *testing.T) {
	tests := []struct {
		name    string
		config  *ChannelTimePricing
		wantErr string
	}{
		{name: "nil disabled", config: nil},
		{name: "empty disabled", config: &ChannelTimePricing{Timezone: "Asia/Shanghai"}},
		{name: "adjacent", config: timeConfig(
			ChannelTimePricingPeriod{StartTime: "09:00", EndTime: "12:00", Multiplier: 2},
			ChannelTimePricingPeriod{StartTime: "12:00", EndTime: "14:00", Multiplier: 1.5})},
		{name: "midnight split", config: timeConfig(
			ChannelTimePricingPeriod{StartTime: "22:00", EndTime: "00:00", Multiplier: 2},
			ChannelTimePricingPeriod{StartTime: "00:00", EndTime: "02:00", Multiplier: 2})},
		{name: "second precision", config: timeConfig(
			ChannelTimePricingPeriod{StartTime: "09:00:00", EndTime: "12:00:00", Multiplier: 2},
			ChannelTimePricingPeriod{StartTime: "14:00:00", EndTime: "18:00:00", Multiplier: 2})},
		{name: "second precision overlap", config: timeConfig(
			ChannelTimePricingPeriod{StartTime: "09:00:00", EndTime: "12:00:00", Multiplier: 2},
			ChannelTimePricingPeriod{StartTime: "11:59:59", EndTime: "14:00:00", Multiplier: 2}), wantErr: "overlap"},
		{name: "empty timezone", config: &ChannelTimePricing{Periods: onePeriod()}, wantErr: "timezone"},
		{name: "whitespace timezone", config: &ChannelTimePricing{Timezone: "  ", Periods: onePeriod()}, wantErr: "timezone"},
		{name: "timezone", config: &ChannelTimePricing{Timezone: "UTC+8", Periods: onePeriod()}, wantErr: "timezone"},
		{name: "format", config: timeConfig(ChannelTimePricingPeriod{StartTime: "9:00", EndTime: "12:00", Multiplier: 2}), wantErr: "HH:mm"},
		{name: "equal midnight", config: timeConfig(ChannelTimePricingPeriod{StartTime: "00:00", EndTime: "00:00", Multiplier: 2}), wantErr: "before"},
		{name: "cross midnight", config: timeConfig(ChannelTimePricingPeriod{StartTime: "22:00", EndTime: "02:00", Multiplier: 2}), wantErr: "before"},
		{name: "overlap", config: timeConfig(
			ChannelTimePricingPeriod{StartTime: "09:00", EndTime: "12:00", Multiplier: 2},
			ChannelTimePricingPeriod{StartTime: "11:59", EndTime: "14:00", Multiplier: 2}), wantErr: "overlap"},
		{name: "zero", config: timeConfig(ChannelTimePricingPeriod{StartTime: "09:00", EndTime: "12:00", Multiplier: 0}), wantErr: "greater than 0"},
		{name: "minimum positive", config: timeConfig(ChannelTimePricingPeriod{StartTime: "09:00", EndTime: "12:00", Multiplier: 0.01})},
		{name: "tiny positive", config: timeConfig(ChannelTimePricingPeriod{StartTime: "09:00", EndTime: "12:00", Multiplier: 1e-12}), wantErr: "at least 0.01"},
		{name: "below minimum", config: timeConfig(ChannelTimePricingPeriod{StartTime: "09:00", EndTime: "12:00", Multiplier: 0.001}), wantErr: "at least 0.01"},
		{name: "three decimals", config: timeConfig(ChannelTimePricingPeriod{StartTime: "09:00", EndTime: "12:00", Multiplier: 1.001}), wantErr: "decimal"},
		{name: "scaled overflow", config: timeConfig(ChannelTimePricingPeriod{StartTime: "09:00", EndTime: "12:00", Multiplier: math.MaxFloat64}), wantErr: "finite"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateChannelTimePricing(tt.config)
			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			require.True(t, strings.Contains(err.Error(), tt.wantErr), "error %q does not contain %q", err, tt.wantErr)
		})
	}
}

func TestValidateChannelTimePricingDatePeriods(t *testing.T) {
	promotion := ChannelTimePricingDatePeriod{EndAt: testDatePricingCutoff, Multiplier: 0.5}
	standard := ChannelTimePricingDatePeriod{StartAt: testDatePricingCutoff, Multiplier: 2}
	tests := []struct {
		name    string
		periods []ChannelTimePricingDatePeriod
		wantErr string
	}{
		{name: "open start", periods: []ChannelTimePricingDatePeriod{promotion}},
		{name: "open end", periods: []ChannelTimePricingDatePeriod{standard}},
		{name: "adjacent", periods: []ChannelTimePricingDatePeriod{promotion, standard}},
		{name: "adjacent out of order", periods: []ChannelTimePricingDatePeriod{standard, promotion}},
		{name: "three stages", periods: []ChannelTimePricingDatePeriod{
			{EndAt: "2026-12-01 00:00:00", Multiplier: 0.5},
			{StartAt: "2026-12-01 00:00:00", EndAt: testDatePricingCutoff, Multiplier: 0.75},
			standard,
		}},
		{name: "expired stage", periods: []ChannelTimePricingDatePeriod{
			{StartAt: "2025-01-01 00:00:00", EndAt: "2025-12-31 00:00:00", Multiplier: 0.5},
		}},
		{name: "both bounds empty", periods: []ChannelTimePricingDatePeriod{
			{StartAt: "  ", Multiplier: 0.5},
		}, wantErr: "requires start_at or end_at"},
		{name: "equal bounds", periods: []ChannelTimePricingDatePeriod{
			{StartAt: testDatePricingCutoff, EndAt: testDatePricingCutoff, Multiplier: 0.5},
		}, wantErr: "before"},
		{name: "reversed bounds", periods: []ChannelTimePricingDatePeriod{
			{StartAt: testDatePricingCutoff, EndAt: "2026-12-31 00:00:00", Multiplier: 0.5},
		}, wantErr: "before"},
		{name: "two open starts", periods: []ChannelTimePricingDatePeriod{promotion, promotion}, wantErr: "overlap"},
		{name: "two open ends", periods: []ChannelTimePricingDatePeriod{standard, standard}, wantErr: "overlap"},
		{name: "bounded after open end", periods: []ChannelTimePricingDatePeriod{standard,
			{StartAt: "2027-01-02 00:00:00", EndAt: "2027-01-03 00:00:00", Multiplier: 0.5},
		}, wantErr: "overlap"},
		{name: "one second overlap", periods: []ChannelTimePricingDatePeriod{standard,
			{EndAt: "2027-01-01 00:00:01", Multiplier: 0.5},
		}, wantErr: "overlap"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateChannelTimePricing(&ChannelTimePricing{Timezone: "Asia/Shanghai", DatePeriods: tt.periods})
			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tt.wantErr)
		})
	}

	for _, end := range []string{
		"2026-12-31", "2026-12-31 00:00", "2026-02-30 00:00:00", "2026-1-01 00:00:00",
		"2026-12-31T00:00:00", "2026-12-31 00:00:00.1", "2026-03-08 02:30:00",
	} {
		t.Run("invalid end "+end, func(t *testing.T) {
			require.ErrorContains(t, validateChannelTimePricing(&ChannelTimePricing{
				Timezone:    "America/Los_Angeles",
				DatePeriods: []ChannelTimePricingDatePeriod{{EndAt: end, Multiplier: 0.5}},
			}), "end_at")
		})
	}
	for _, multiplier := range []float64{0, -1, 0.001, 1.005, math.NaN(), math.Inf(1), math.MaxFloat64} {
		require.ErrorContains(t, validateChannelTimePricing(&ChannelTimePricing{
			Timezone:    "UTC",
			DatePeriods: []ChannelTimePricingDatePeriod{{EndAt: testDatePricingCutoff, Multiplier: multiplier}},
		}), "multiplier")
	}
	for _, zone := range []string{"", "Local", "UTC+8"} {
		require.ErrorContains(t, validateChannelTimePricing(&ChannelTimePricing{
			Timezone: zone, DatePeriods: []ChannelTimePricingDatePeriod{promotion},
		}), "timezone")
	}
}

func TestChannelTimePricingClonePreservesIndependentDatePeriods(t *testing.T) {
	pricing := ChannelModelPricing{TimePricing: &ChannelTimePricing{
		Timezone:    "Asia/Shanghai",
		DatePeriods: []ChannelTimePricingDatePeriod{{EndAt: testDatePricingCutoff, Multiplier: 0.5}},
	}}

	require.False(t, pricing.TimePricing.IsEmpty())
	cloned := pricing.Clone()
	require.Equal(t, pricing.TimePricing, cloned.TimePricing)
	cloned.TimePricing.DatePeriods[0].Multiplier = 2
	require.Equal(t, 0.5, pricing.TimePricing.DatePeriods[0].Multiplier)
}

func TestChannelTimePricingMultiplierAtDateStages(t *testing.T) {
	stages := []ChannelTimePricingDatePeriod{
		{EndAt: testDatePricingCutoff, Multiplier: 0.5},
		{StartAt: testDatePricingCutoff, Multiplier: 2},
	}
	shanghai := &ChannelTimePricing{Timezone: "Asia/Shanghai", DatePeriods: stages}
	pacific := &ChannelTimePricing{Timezone: "America/Los_Angeles", DatePeriods: stages}
	bounded := &ChannelTimePricing{Timezone: "UTC", DatePeriods: []ChannelTimePricingDatePeriod{{
		StartAt: "2026-12-01 00:00:00", EndAt: testDatePricingCutoff, Multiplier: 0.5,
	}}}
	tests := []struct {
		name   string
		config *ChannelTimePricing
		at     string
		want   float64
	}{
		{"Shanghai before cutoff", shanghai, "2026-12-31T23:59:59.999999999+08:00", 0.5},
		{"Shanghai at cutoff", shanghai, "2027-01-01T00:00:00+08:00", 2},
		{"Pacific before cutoff", pacific, "2027-01-01T07:59:59Z", 0.5},
		{"Pacific at cutoff", pacific, "2027-01-01T08:00:00Z", 2},
		{"before bounded period", bounded, "2026-11-30T23:59:59Z", 1},
		{"at bounded start", bounded, "2026-12-01T00:00:00Z", 0.5},
		{"at bounded end", bounded, "2027-01-01T00:00:00Z", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			at, err := time.Parse(time.RFC3339Nano, tt.at)
			require.NoError(t, err)
			require.Equal(t, tt.want, tt.config.MultiplierAt(at))
		})
	}
	require.Equal(t, 1.0, shanghai.MultiplierAt(time.Time{}))
}

func TestChannelTimePricingMultiplierAtDateAndDailyStages(t *testing.T) {
	config := &ChannelTimePricing{
		Timezone:     "Asia/Shanghai",
		WeekdaysOnly: true,
		Periods:      onePeriod(),
		DatePeriods:  []ChannelTimePricingDatePeriod{{EndAt: testDatePricingCutoff, Multiplier: 0.5}},
	}
	tests := []struct {
		at   string
		want float64
	}{
		{"2026-11-30T10:00:00+08:00", 1},
		{"2026-11-30T14:00:00+08:00", 0.5},
		{"2026-11-29T10:00:00+08:00", 0.5},
		{"2027-01-04T10:00:00+08:00", 2},
	}
	for _, tt := range tests {
		t.Run(tt.at, func(t *testing.T) {
			at, err := time.Parse(time.RFC3339, tt.at)
			require.NoError(t, err)
			require.Equal(t, tt.want, config.MultiplierAt(at))
		})
	}

	at := time.Date(2026, 11, 30, 2, 0, 0, 0, time.UTC)
	config.DatePeriods = []ChannelTimePricingDatePeriod{{Multiplier: 0.5}}
	require.Equal(t, 1.0, config.MultiplierAt(at))
	config.DatePeriods[0].EndAt = testDatePricingCutoff
	config.Periods[0].EndTime = "08:00"
	require.Equal(t, 1.0, config.MultiplierAt(at))
}

func TestChannelTimePricingRejectsOverflowingCombinedMultiplier(t *testing.T) {
	const multiplier = 1e160
	daily := timeConfig(ChannelTimePricingPeriod{StartTime: "09:00", EndTime: "12:00", Multiplier: multiplier})
	date := &ChannelTimePricing{
		Timezone:    daily.Timezone,
		DatePeriods: []ChannelTimePricingDatePeriod{{EndAt: testDatePricingCutoff, Multiplier: multiplier}},
	}
	require.NoError(t, validateChannelTimePricing(daily))
	require.NoError(t, validateChannelTimePricing(date))

	daily.DatePeriods = date.DatePeriods
	at := time.Date(2026, 11, 30, 2, 0, 0, 0, time.UTC)
	require.ErrorContains(t, validateChannelTimePricing(daily), "combined multiplier")
	require.Equal(t, 1.0, daily.MultiplierAt(at))
}

func TestChannelTimePricingMultiplierAt(t *testing.T) {
	config := timeConfig(ChannelTimePricingPeriod{StartTime: "09:00", EndTime: "12:00", Multiplier: 2})
	tests := []struct {
		name string
		at   time.Time
		want float64
	}{
		{name: "Shanghai 08:59", at: time.Date(2026, 6, 29, 0, 59, 0, 0, time.UTC), want: 1},
		{name: "Shanghai 09:00", at: time.Date(2026, 6, 29, 1, 0, 0, 0, time.UTC), want: 2},
		{name: "Shanghai 11:59", at: time.Date(2026, 6, 29, 3, 59, 0, 0, time.UTC), want: 2},
		{name: "Shanghai 12:00", at: time.Date(2026, 6, 29, 4, 0, 0, 0, time.UTC), want: 1},
		{name: "Shanghai 14:00", at: time.Date(2026, 6, 29, 6, 0, 0, 0, time.UTC), want: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, config.MultiplierAt(tt.at))
		})
	}

	newYork := &ChannelTimePricing{Timezone: "America/New_York", Periods: onePeriod()}
	at := time.Date(2026, 6, 29, 14, 0, 0, 0, time.UTC)
	require.Equal(t, 1.0, config.MultiplierAt(at))
	require.Equal(t, 2.0, newYork.MultiplierAt(at))
}

func TestChannelTimePricingMultiplierAtWeekdaysOnly(t *testing.T) {
	config := &ChannelTimePricing{
		Timezone:     "Asia/Shanghai",
		WeekdaysOnly: true,
		Periods:      onePeriod(),
	}

	tests := []struct {
		name string
		at   time.Time
		want float64
	}{
		{name: "Monday in configured timezone", at: time.Date(2026, 6, 29, 1, 0, 0, 0, time.UTC), want: 2},
		{name: "Saturday in configured timezone", at: time.Date(2026, 7, 4, 1, 0, 0, 0, time.UTC), want: 1},
		{name: "Sunday in configured timezone", at: time.Date(2026, 7, 5, 1, 0, 0, 0, time.UTC), want: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, config.MultiplierAt(tt.at))
		})
	}
}

func TestChannelTimePricingMultiplierAtSecondPrecision(t *testing.T) {
	config := timeConfig(ChannelTimePricingPeriod{StartTime: "09:00:30", EndTime: "09:00:45", Multiplier: 2})
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	require.NoError(t, err)

	tests := []struct {
		name string
		at   time.Time
		want float64
	}{
		{name: "before", at: time.Date(2026, 6, 29, 9, 0, 29, 0, shanghai), want: 1},
		{name: "start", at: time.Date(2026, 6, 29, 9, 0, 30, 0, shanghai), want: 2},
		{name: "last matching second", at: time.Date(2026, 6, 29, 9, 0, 44, 999_999_999, shanghai), want: 2},
		{name: "end", at: time.Date(2026, 6, 29, 9, 0, 45, 0, shanghai), want: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, config.MultiplierAt(tt.at))
		})
	}
}

func TestChannelTimePricingMultiplierAtMidnightSplit(t *testing.T) {
	config := timeConfig(
		ChannelTimePricingPeriod{StartTime: "22:00", EndTime: "00:00", Multiplier: 2},
		ChannelTimePricingPeriod{StartTime: "00:00", EndTime: "02:00", Multiplier: 3},
	)
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	require.NoError(t, err)
	tests := []struct {
		name string
		at   time.Time
		want float64
	}{
		{name: "23:59", at: time.Date(2026, 6, 29, 23, 59, 0, 0, shanghai), want: 2},
		{name: "next day 00:00", at: time.Date(2026, 6, 30, 0, 0, 0, 0, shanghai), want: 3},
		{name: "02:00", at: time.Date(2026, 6, 30, 2, 0, 0, 0, shanghai), want: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, config.MultiplierAt(tt.at))
		})
	}
}

func TestChannelTimePricingMultiplierAtDegradesForInvalidConfigurations(t *testing.T) {
	var nilConfig *ChannelTimePricing
	zeroTime := time.Time{}
	validAt := time.Date(2026, 6, 29, 1, 0, 0, 0, time.UTC)

	require.Equal(t, 1.0, nilConfig.MultiplierAt(validAt))
	require.Equal(t, 1.0, timeConfig().MultiplierAt(validAt))
	require.Equal(t, 1.0, timeConfig(ChannelTimePricingPeriod{StartTime: "09:00", EndTime: "12:00", Multiplier: 2}).MultiplierAt(zeroTime))
	require.Equal(t, 1.0, (&ChannelTimePricing{Periods: onePeriod()}).MultiplierAt(validAt))
	require.Equal(t, 1.0, (&ChannelTimePricing{Timezone: "  ", Periods: onePeriod()}).MultiplierAt(validAt))
	require.Equal(t, 1.0, (&ChannelTimePricing{Timezone: "UTC+8", Periods: onePeriod()}).MultiplierAt(validAt))
	require.Equal(t, 1.0, timeConfig(ChannelTimePricingPeriod{StartTime: "22:00", EndTime: "02:00", Multiplier: 2}).MultiplierAt(validAt))
}

func TestChannelTimePricingRejectsLocalTimezone(t *testing.T) {
	config := &ChannelTimePricing{Timezone: "Local", Periods: onePeriod()}

	err := validateChannelTimePricing(config)
	require.Error(t, err)
	require.Contains(t, err.Error(), "timezone")
	require.Equal(t, 1.0, config.MultiplierAt(time.Date(2026, 6, 29, 1, 0, 0, 0, time.UTC)))
}
