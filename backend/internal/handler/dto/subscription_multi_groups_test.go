//go:build unit

package dto

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestUserSubscriptionDTO_LocalizesMultiGroups(t *testing.T) {
	sub := &service.UserSubscription{
		ID:      101,
		UserID:  7,
		GroupID: 10,
		Group: &service.Group{
			ID:               10,
			Name:             "Claude Primary",
			Platform:         service.PlatformAnthropic,
			SubscriptionType: service.SubscriptionTypeSubscription,
			Status:           service.StatusActive,
			RateMultiplier:   1.2,
			I18n: service.GroupI18n{
				"zh": {Name: "Claude 主组", Description: "主组描述"},
				"en": {Name: "Claude Main", Description: "Main desc"},
			},
		},
		GroupIDs: []int64{10, 20},
		Groups: []*service.Group{
			{
				ID:               10,
				Name:             "Claude Primary",
				Platform:         service.PlatformAnthropic,
				SubscriptionType: service.SubscriptionTypeSubscription,
				Status:           service.StatusActive,
				RateMultiplier:   1.2,
				I18n: service.GroupI18n{
					"zh": {Name: "Claude 主组", Description: "主组描述"},
					"en": {Name: "Claude Main", Description: "Main desc"},
				},
			},
			{
				ID:               20,
				Name:             "OpenAI Extra",
				Platform:         service.PlatformOpenAI,
				SubscriptionType: service.SubscriptionTypeStandard,
				Status:           service.StatusActive,
				RateMultiplier:   0.8,
				I18n: service.GroupI18n{
					"zh": {Name: "OpenAI 扩展组", Description: "扩展描述"},
					"en": {Name: "OpenAI Addon", Description: "Addon desc"},
				},
			},
		},
	}

	got := UserSubscriptionFromService(sub).Localized("zh-CN")
	require.NotNil(t, got)
	require.Equal(t, int64(10), got.GroupID)
	require.Equal(t, []int64{10, 20}, got.GroupIDs)
	require.Equal(t, "Claude 主组", got.Group.Name)
	require.Nil(t, got.Group.I18n)
	require.Len(t, got.Groups, 2)
	require.Equal(t, "Claude 主组", got.Groups[0].Name)
	require.Equal(t, "OpenAI 扩展组", got.Groups[1].Name)
	require.Nil(t, got.Groups[0].I18n)
	require.Nil(t, got.Groups[1].I18n)
}

func TestRedeemCodeDTO_LocalizesTemplateMultiGroups(t *testing.T) {
	gid := int64(10)
	rc := &service.RedeemCode{
		ID:       9,
		Code:     "MULTI-TPL",
		Type:     service.RedeemTypeSubscription,
		GroupID:  &gid,
		GroupIDs: []int64{10, 20},
		Group: &service.Group{
			ID:   10,
			Name: "G1",
			I18n: service.GroupI18n{"en": {Name: "Group One"}},
		},
		Groups: []*service.Group{
			{
				ID:   10,
				Name: "G1",
				I18n: service.GroupI18n{"en": {Name: "Group One"}},
			},
			{
				ID:   20,
				Name: "G2",
				I18n: service.GroupI18n{"en": {Name: "Group Two"}},
			},
		},
	}

	got := RedeemCodeFromService(rc).Localized("en-US")
	require.NotNil(t, got)
	require.Equal(t, []int64{10, 20}, got.GroupIDs)
	require.Equal(t, "Group One", got.Group.Name)
	require.Len(t, got.Groups, 2)
	require.Equal(t, "Group One", got.Groups[0].Name)
	require.Equal(t, "Group Two", got.Groups[1].Name)
	require.Nil(t, got.Groups[1].I18n)
}
