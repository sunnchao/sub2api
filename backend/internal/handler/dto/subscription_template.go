package dto

import (
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// SubscriptionTemplate is the admin DTO for reusable subscription templates.
type SubscriptionTemplate struct {
	ID                  int64     `json:"id"`
	Name                string    `json:"name"`
	Description         string    `json:"description"`
	GroupID             int64     `json:"group_id"`
	GroupIDs            []int64   `json:"group_ids,omitempty"`
	DailyLimitUSD       *float64  `json:"daily_limit_usd"`
	WeeklyLimitUSD      *float64  `json:"weekly_limit_usd"`
	MonthlyLimitUSD     *float64  `json:"monthly_limit_usd"`
	HourlyLimitUSD      *float64  `json:"hourly_limit_usd"`
	HourlyWindowHours   int       `json:"hourly_window_hours"`
	DefaultValidityDays int       `json:"default_validity_days"`
	Status              string    `json:"status"`
	SortOrder           int       `json:"sort_order"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`

	Group  *Group  `json:"group,omitempty"`
	Groups []Group `json:"groups,omitempty"`
}

// SubscriptionTemplateFromService converts a service SubscriptionTemplate into a DTO.
func SubscriptionTemplateFromService(tpl *service.SubscriptionTemplate) *SubscriptionTemplate {
	if tpl == nil {
		return nil
	}
	out := &SubscriptionTemplate{
		ID:                  tpl.ID,
		Name:                tpl.Name,
		Description:         tpl.Description,
		GroupID:             tpl.GroupID,
		GroupIDs:            tpl.BoundGroupIDs(),
		DailyLimitUSD:       tpl.DailyLimitUSD,
		WeeklyLimitUSD:      tpl.WeeklyLimitUSD,
		MonthlyLimitUSD:     tpl.MonthlyLimitUSD,
		HourlyLimitUSD:      tpl.HourlyLimitUSD,
		HourlyWindowHours:   tpl.HourlyWindowHours,
		DefaultValidityDays: tpl.DefaultValidityDays,
		Status:              tpl.Status,
		SortOrder:           tpl.SortOrder,
		CreatedAt:           tpl.CreatedAt,
		UpdatedAt:           tpl.UpdatedAt,
		Group:               GroupFromServiceShallow(tpl.Group),
	}
	if bound := tpl.BoundGroups(); len(bound) > 0 {
		out.Groups = make([]Group, 0, len(bound))
		for _, g := range bound {
			if mapped := GroupFromServiceShallow(g); mapped != nil {
				out.Groups = append(out.Groups, *mapped)
			}
		}
	}
	return out
}
