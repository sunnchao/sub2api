package service

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
)

var channelTimePricingLocations sync.Map

const channelDateTimeLayout = "2006-01-02 15:04:05"

type parsedChannelTimePeriod struct {
	ChannelTimePricingPeriod
	start int
	end   int
}

type parsedChannelDatePeriod struct {
	ChannelTimePricingDatePeriod
	start time.Time
	end   time.Time
}

type parsedChannelTimePricing struct {
	location    *time.Location
	periods     []parsedChannelTimePeriod
	datePeriods []parsedChannelDatePeriod
}

func validateChannelTimePricing(config *ChannelTimePricing) error {
	if config.IsEmpty() {
		return nil
	}
	_, err := parseChannelTimePricing(config)
	return err
}

func parseChannelTimePricing(config *ChannelTimePricing) (parsedChannelTimePricing, error) {
	location, err := loadChannelTimePricingLocation(config.Timezone)
	if err != nil {
		return parsedChannelTimePricing{}, fmt.Errorf("timezone: %w", err)
	}
	periods, err := parseChannelTimePeriods(config.Periods)
	if err != nil {
		return parsedChannelTimePricing{}, err
	}
	datePeriods, err := parseChannelDatePeriods(config.DatePeriods, location)
	if err != nil {
		return parsedChannelTimePricing{}, err
	}
	if len(periods) > 0 && len(datePeriods) > 0 {
		maxDailyMultiplier, maxDateMultiplier := 1.0, 1.0
		for _, period := range periods {
			maxDailyMultiplier = math.Max(maxDailyMultiplier, period.Multiplier)
		}
		for _, period := range datePeriods {
			maxDateMultiplier = math.Max(maxDateMultiplier, period.Multiplier)
		}
		if math.IsInf(maxDailyMultiplier*maxDateMultiplier, 0) {
			return parsedChannelTimePricing{}, fmt.Errorf("combined multiplier must be finite")
		}
	}
	return parsedChannelTimePricing{location: location, periods: periods, datePeriods: datePeriods}, nil
}

// MultiplierAt 返回 at 对应的日期阶段与每日分时倍率的乘积。
func (config *ChannelTimePricing) MultiplierAt(at time.Time) float64 {
	if config.IsEmpty() || at.IsZero() {
		return 1.0
	}
	parsed, err := parseChannelTimePricing(config)
	if err != nil {
		return 1.0
	}
	return dateMultiplierAt(parsed.datePeriods, at) * dailyMultiplierAt(parsed.periods, at.In(parsed.location), config.WeekdaysOnly)
}

func (period parsedChannelDatePeriod) contains(at time.Time) bool {
	return (period.StartAt == "" || !at.Before(period.start)) &&
		(period.EndAt == "" || at.Before(period.end))
}

func dateMultiplierAt(periods []parsedChannelDatePeriod, at time.Time) float64 {
	for _, period := range periods {
		if period.contains(at) {
			return period.Multiplier
		}
	}
	return 1.0
}

func dailyMultiplierAt(periods []parsedChannelTimePeriod, local time.Time, weekdaysOnly bool) float64 {
	if weekdaysOnly && (local.Weekday() == time.Saturday || local.Weekday() == time.Sunday) {
		return 1.0
	}
	second := local.Hour()*60*60 + local.Minute()*60 + local.Second()
	for _, period := range periods {
		if second >= period.start && second < period.end {
			return period.Multiplier
		}
	}
	return 1.0
}

func loadChannelTimePricingLocation(name string) (*time.Location, error) {
	if strings.TrimSpace(name) == "" {
		return nil, fmt.Errorf("timezone is required")
	}
	if name == "Local" {
		return nil, fmt.Errorf("local is not a supported timezone")
	}
	if cached, ok := channelTimePricingLocations.Load(name); ok {
		location, valid := cached.(*time.Location)
		if valid && location != nil {
			return location, nil
		}
		channelTimePricingLocations.Delete(name)
	}
	location, err := time.LoadLocation(name)
	if err != nil {
		return nil, err
	}
	actual, _ := channelTimePricingLocations.LoadOrStore(name, location)
	actualLocation, ok := actual.(*time.Location)
	if !ok || actualLocation == nil {
		return nil, fmt.Errorf("invalid cached timezone %q", name)
	}
	return actualLocation, nil
}

func parseChannelTime(value string, end bool) (int, error) {
	if end && (value == "00:00" || value == "00:00:00") {
		return 24 * 60 * 60, nil
	}
	layout := "15:04:05"
	if len(value) == len("15:04") {
		layout = "15:04"
	}
	parsed, err := time.Parse(layout, value)
	if err != nil || parsed.Format(layout) != value {
		return 0, fmt.Errorf("time %q must use HH:mm or HH:mm:ss format", value)
	}
	return parsed.Hour()*60*60 + parsed.Minute()*60 + parsed.Second(), nil
}

func parseChannelTimePeriods(periods []ChannelTimePricingPeriod) ([]parsedChannelTimePeriod, error) {
	parsed := make([]parsedChannelTimePeriod, 0, len(periods))
	for _, period := range periods {
		if err := validateChannelTimeMultiplier(period.Multiplier); err != nil {
			return nil, err
		}

		start, err := parseChannelTime(period.StartTime, false)
		if err != nil {
			return nil, err
		}
		end, err := parseChannelTime(period.EndTime, true)
		if err != nil {
			return nil, err
		}
		if period.StartTime == period.EndTime || start >= end {
			return nil, fmt.Errorf("start time must be before end time")
		}
		parsed = append(parsed, parsedChannelTimePeriod{ChannelTimePricingPeriod: period, start: start, end: end})
	}

	sort.Slice(parsed, func(i, j int) bool {
		return parsed[i].start < parsed[j].start
	})
	for i := 1; i < len(parsed); i++ {
		if parsed[i].start < parsed[i-1].end {
			return nil, fmt.Errorf("time pricing periods overlap")
		}
	}
	return parsed, nil
}

func validateChannelTimeMultiplier(multiplier float64) error {
	if math.IsNaN(multiplier) || math.IsInf(multiplier, 0) || multiplier <= 0 {
		return fmt.Errorf("multiplier must be finite and greater than 0")
	}
	if multiplier < 0.01 {
		return fmt.Errorf("multiplier must be at least 0.01")
	}
	scaled := float64(multiplier * 100)
	if math.IsInf(scaled, 0) {
		return fmt.Errorf("multiplier must remain finite when scaled")
	}
	if math.Abs(scaled-math.Round(scaled)) > 1e-9 {
		return fmt.Errorf("multiplier must have at most two decimal places")
	}
	return nil
}

func parseChannelDateTime(value string, location *time.Location) (time.Time, error) {
	if value == "" {
		return time.Time{}, nil
	}
	parsed, err := time.ParseInLocation(channelDateTimeLayout, value, location)
	if err != nil || parsed.Format(channelDateTimeLayout) != value {
		return time.Time{}, fmt.Errorf("date time %q must be a valid local time in YYYY-MM-DD HH:mm:ss format", value)
	}
	return parsed, nil
}

func parseChannelDatePeriods(periods []ChannelTimePricingDatePeriod, location *time.Location) ([]parsedChannelDatePeriod, error) {
	parsed := make([]parsedChannelDatePeriod, 0, len(periods))
	for _, period := range periods {
		period.StartAt = strings.TrimSpace(period.StartAt)
		period.EndAt = strings.TrimSpace(period.EndAt)
		if period.StartAt == "" && period.EndAt == "" {
			return nil, fmt.Errorf("date period requires start_at or end_at")
		}
		start, err := parseChannelDateTime(period.StartAt, location)
		if err != nil {
			return nil, fmt.Errorf("start_at: %w", err)
		}
		end, err := parseChannelDateTime(period.EndAt, location)
		if err != nil {
			return nil, fmt.Errorf("end_at: %w", err)
		}
		if period.StartAt != "" && period.EndAt != "" && !start.Before(end) {
			return nil, fmt.Errorf("start_at must be before end_at")
		}
		if err := validateChannelTimeMultiplier(period.Multiplier); err != nil {
			return nil, err
		}
		parsed = append(parsed, parsedChannelDatePeriod{ChannelTimePricingDatePeriod: period, start: start, end: end})
	}

	sort.SliceStable(parsed, func(first, second int) bool {
		left, right := parsed[first], parsed[second]
		if (left.StartAt == "") != (right.StartAt == "") {
			return left.StartAt == ""
		}
		if !left.start.Equal(right.start) {
			return left.start.Before(right.start)
		}
		return left.EndAt != "" && (right.EndAt == "" || left.end.Before(right.end))
	})
	for index := 1; index < len(parsed); index++ {
		prev, curr := parsed[index-1], parsed[index]
		if prev.EndAt == "" || curr.StartAt == "" || curr.start.Before(prev.end) {
			return nil, fmt.Errorf("date pricing periods overlap")
		}
	}
	return parsed, nil
}
