//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestBenefitThresholdUsesPaidAmount(t *testing.T) {
	c := MarketingCampaign{Tiers: []BenefitTier{{Cents: 10000}, {Cents: 20000}}}
	for _, tc := range []struct {
		amount, fee, discount, multiplier float64
		cents, gap                        int64
	}{
		{99.99, 0, 0, 1, 0, 1}, {100, 0, 0, 3, 10000, 10000}, {240, 0, 0, .14, 20000, 0}, {100, 2, 10, 1, 0, 820}, {99, 2, 0, 2, 10000, 9902},
	} {
		q := quoteRechargeBonus(&PaymentConfig{BalanceRechargeMultiplier: tc.multiplier, RechargeBonusMode: RechargeBonusModeDiscount, RechargeBonusTiers: []RechargeBonusTier{{MinAmount: 1, BonusPercent: tc.discount}}}, tc.amount, "CNY")
		_, pay, err := calculateCreateOrderPayAmountForOrderType(q.PayBase, tc.fee, "CNY", "balance", 1)
		require.NoError(t, err)
		hit, gap := c.tier(int64(pay*100 + .5))
		require.Equal(t, tc.cents, hit.Cents)
		require.Equal(t, tc.gap, gap)
	}
}

func TestBenefitRevisionTracksCreditAndPublishedRules(t *testing.T) {
	rules := []MarketingCampaign{{ID: 8, Version: 2}, {ID: 9, Version: 1}}
	confirmed := benefitRevision(99, rules)
	require.Equal(t, confirmed, benefitRevision(99, rules))
	require.NotEqual(t, confirmed, benefitRevision(100, rules))
	require.NotEqual(t, confirmed, benefitRevision(99, nil))
	rules[0].Version++
	require.NotEqual(t, confirmed, benefitRevision(99, rules))
}

func TestBenefitPartialChargePreservesTiersAndAccountBase(t *testing.T) {
	for _, source := range []string{"balance", "subscription", "benefit"} {
		log := &UsageLog{InputTokens: 3000, OutputTokens: 5000, RequestID: "example"}
		r := &BenefitReservation{Source: source, Reserved: 5000, Bound: 8000, InputLimit: 3000, OutputLimit: 5000}
		cost := &CostBreakdown{InputCost: .003, OutputCost: .02, TotalCost: .023, ActualCost: .023}
		if source == "benefit" {
			r.OutputLimit = 2000
			r.Bound = 5000
		}
		b, err := priceBenefit(r, log, cost)
		require.NoError(t, err)
		require.EqualValues(t, 5000, b.Covered)
		require.EqualValues(t, 2000, b.Parts[1].Tokens)
		sub := &UserSubscription{ID: 11}
		cmd := buildUsageBillingCommand(log.RequestID, log, &postUsageBillingParams{Benefit: b, Cost: cost, APIKey: &APIKey{ID: 8}, User: &User{ID: 1}, Account: &Account{ID: 2}, Subscription: sub, IsSubscriptionBill: source == "subscription"})
		require.InDelta(t, .023, cost.TotalCost, 1e-12)
		switch source {
		case "benefit":
			require.EqualValues(t, 3000, b.Loss)
			require.Zero(t, cmd.BalanceCost+cmd.SubscriptionCost)
		case "balance":
			require.InDelta(t, .012, cmd.BalanceCost, 1e-12)
			require.Zero(t, cmd.SubscriptionCost)
		case "subscription":
			require.InDelta(t, .012, cmd.SubscriptionCost, 1e-12)
			require.Zero(t, cmd.BalanceCost)
			require.Equal(t, sub.ID, *cmd.SubscriptionID)
		}
	}
	log := &UsageLog{InputTokens: 3, CacheCreationTokens: 2, CacheReadTokens: 5, OutputTokens: 1}
	r := &BenefitReservation{Reserved: 7, Bound: 15, InputLimit: 10, OutputLimit: 5, Source: "balance"}
	cost := &CostBreakdown{InputCost: 3, CacheCreationCost: 6, CacheReadCost: 1, OutputCost: 5, TotalCost: 15, ActualCost: 30}
	b, err := priceBenefit(r, log, cost)
	require.NoError(t, err)
	require.Len(t, b.Parts, 3)
	require.Equal(t, "cache_read", b.Parts[2].Category)
	require.InDelta(t, 11.2, log.ActualCost, 1e-12)
	b, err = priceBenefit(r, log, &CostBreakdown{})
	require.NoError(t, err)
	require.Zero(t, b.Covered)
}

func TestBenefitProviderOverrunCannotExpandPaidAuthorization(t *testing.T) {
	for _, source := range []string{"balance", "subscription", "benefit"} {
		log := &UsageLog{InputTokens: 4000, OutputTokens: 6000}
		cost := &CostBreakdown{InputCost: .004, OutputCost: .024, TotalCost: .028, ActualCost: .028}
		r := &BenefitReservation{Source: source, Reserved: 5000, Bound: 8000, InputLimit: 3000, OutputLimit: 5000}
		if source == "benefit" {
			r.Reserved = r.Bound
		}
		b, err := priceBenefit(r, log, cost)
		require.NoError(t, err)
		require.True(t, b.Exceeded)
		require.EqualValues(t, 2000, b.Loss)
		require.Equal(t, r.Reserved, b.Covered)
		require.InDelta(t, float64(r.Bound-r.Reserved)*.000004, log.ActualCost, 1e-12)
	}
}

func TestBenefitTextBounds(t *testing.T) {
	route := BenefitRoute{InputLimit: 3000, OutputLimit: 5000}
	prefix := `{"model":"chat","messages":[{"role":"user","content":"Hi"}],`
	for _, extra := range []string{`"n":2,`, `"tools":[],`, `"max_tokens":100000,`, `"other":1,`, `"model":"other",`} {
		_, ok := benefitTextRequest([]byte(prefix+extra+`"max_tokens":2000}`), "chat", route)
		require.False(t, ok)
	}
	for _, suffix := range []string{`"max_tokens":5001}`, `"max_tokens":2.2}`, `"max_tokens":-1}`, `"max_tokens":18446744073709551617}`, `"stream":true}`} {
		_, ok := benefitTextRequest([]byte(prefix+suffix), "chat", route)
		require.False(t, ok)
	}
	_, ok := benefitTextRequest([]byte(prefix+`"max_tokens":1,"user":"`+strings.Repeat("a", 3100)+`"}`), "chat", route)
	require.False(t, ok)
	n, ok := benefitTextRequest([]byte(prefix+`"max_tokens":2000}`), "chat", route)
	require.True(t, ok)
	require.EqualValues(t, 5000, n)
}

func TestBenefitIncludesDeepSeekProtocolFieldsInBound(t *testing.T) {
	before := []byte(`{"model":"chat","messages":[{"role":"assistant","content":"previous"}],"max_tokens":20}`)
	account := &Account{Platform: PlatformDeepseek, Type: AccountTypeAPIKey}
	final := finalCCUpstreamBody(account, before)
	require.Greater(t, len(final), len(before))
	route := BenefitRoute{Platform: account.Platform, InputLimit: int64(len(before)), OutputLimit: 20}
	_, ok := benefitTextRequest(final, "chat", route)
	require.False(t, ok)
	route.InputLimit = int64(len(final))
	bound, ok := benefitTextRequest(final, "chat", route)
	require.True(t, ok)
	require.Equal(t, route.InputLimit+20, bound)
}

func TestBenefitChatProtocolFixtures(t *testing.T) {
	for _, platform := range []string{PlatformDeepseek, PlatformKimi} {
		t.Run(platform, func(t *testing.T) {
			account := &Account{ID: 1, Type: AccountTypeAPIKey, Platform: platform}
			require.True(t, verifiedBenefitAccount(account))
			s := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig()}
			usage := `{"prompt_tokens":17,"completion_tokens":8,"total_tokens":25,"completion_tokens_details":{"reasoning_tokens":3},"prompt_tokens_details":{"cached_tokens":6}}`
			if platform == PlatformDeepseek {
				usage = `{"prompt_tokens":17,"completion_tokens":8,"prompt_cache_hit_tokens":6,"prompt_cache_miss_tokens":11,"completion_tokens_details":{"reasoning_tokens":3}}`
			}
			head := `data: {"id":"local","object":"chat.completion.chunk","model":"chat","choices":[{"index":0,"delta":{"content":"ok"}}]}` + "\n\n"
			tail := `data: {"id":"local","object":"chat.completion.chunk","choices":[],"usage":` + usage + "}\n\n"
			for _, tc := range []struct {
				stream, metered bool
				body            string
			}{
				{false, true, `{"model":"chat","choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":` + usage + "}"},
				{false, false, `{"model":"chat","choices":[]}`},
				{false, false, `{"model":"other","choices":[],"usage":` + usage + "}"},
				{true, false, strings.Replace(head, `"chat"`, `"other"`, 1) + tail + "data: [DONE]\n\n"},
				{true, false, tail + "data: [DONE]\n\n"},
				{true, false, head + tail + head + "data: [DONE]\n\n"},
				{true, false, head + tail},
				{true, false, head + tail + `data: {"choices":[],"usage":"unknown"}` + "\n\ndata: [DONE]\n\n"},
				{true, true, head + tail + tail + "data: [DONE]\n\n"}, {true, false, head + "data: [DONE]\n\n"}, {true, false, head},
			} {
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
				resp := &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(tc.body))}
				var result *OpenAIForwardResult
				var err error
				if tc.stream {
					result, err = s.streamRawChatCompletions(c, resp, account, "chat", "chat", "chat", nil, nil, time.Now(), 100)
				} else {
					result, err = s.bufferRawChatCompletions(c, resp, account, "chat", "chat", "chat", nil, nil, time.Now())
				}
				if tc.metered {
					require.NoError(t, err)
					require.NotNil(t, result)
					tokens := result.Usage.billingUsageTokens()
					require.Equal(t, 11, tokens.InputTokens)
					require.Equal(t, 6, tokens.CacheReadTokens)
					require.Equal(t, 8, tokens.OutputTokens)
				}
				require.Equal(t, tc.metered, result != nil && result.benefitMetered)
			}
		})
	}
}
func TestBenefitKeyCacheAndRebinding(t *testing.T) {
	service := &APIKeyService{}
	key := &APIKey{ID: 11, UserID: 42, User: &User{ID: 42}, BenefitMode: "benefit_only"}
	snapshot := service.snapshotFromAPIKey(context.Background(), key)
	entry := &APIKeyAuthCacheEntry{Snapshot: snapshot}
	restored, hit, err := service.applyAuthCacheEntry("fixture", entry)
	require.NoError(t, err)
	require.True(t, hit)
	require.True(t, restored.CloneWithGroup(&Group{ID: 4}).BenefitOnly())
	snapshot.BenefitMode = ""
	_, hit, err = service.applyAuthCacheEntry("fixture", entry)
	require.NoError(t, err)
	require.False(t, hit)
	snapshot.Version--
	snapshot.BenefitMode = "auto"
	_, hit, err = service.applyAuthCacheEntry("fixture", entry)
	require.NoError(t, err)
	require.False(t, hit)
}

func TestBenefitRejectsInconsistentMetering(t *testing.T) {
	u := OpenAIUsage{InputTokens: 5, OutputTokens: 4, CacheReadInputTokens: 3}
	for _, field := range []string{
		`"total_tokens":8`, `"prompt_cache_hit_tokens":9`, `"prompt_cache_miss_tokens":3`,
		`"completion_tokens_details":{"reasoning_tokens":5}`, `"output_tokens_details":{"reasoning_tokens":-1}`,
		`"cache_read_input_tokens":1`, `"cache_write_tokens":-2`, `"prompt_tokens_details":{"cache_write_tokens":0.5}`,
	} {
		require.False(t, validBenefitUsage(gjson.Parse(`{"prompt_tokens":5,"completion_tokens":4,`+field+"}"), u))
	}
}

func TestBenefitKeepsResourceCostsAndNetKeyQuotas(t *testing.T) {
	log := &UsageLog{InputTokens: 3000, OutputTokens: 5000}
	cost := &CostBreakdown{InputCost: .003, OutputCost: .02, TotalCost: .023, ActualCost: .046}
	b, err := priceBenefit(&BenefitReservation{Source: "balance", Bound: 8000, InputLimit: 3000, OutputLimit: 5000, Reserved: 5000}, log, cost)
	require.NoError(t, err)
	p := &postUsageBillingParams{Benefit: b, Cost: cost, APIKey: &APIKey{ID: 5, Quota: 1, RateLimit5h: 10}, APIKeyService: &APIKeyService{}, User: &User{ID: 1}, Account: &Account{ID: 2, Type: AccountTypeAPIKey, Extra: map[string]any{"quota_limit": 100.0}}, AccountRateMultiplier: 1.5}
	cmd := buildUsageBillingCommand("resource-test", log, p)
	require.InDelta(t, .024, cmd.APIKeyQuotaCost, 1e-9)
	require.InDelta(t, .024, cmd.APIKeyRateLimitCost, 1e-9)
	require.InDelta(t, .0345, cmd.AccountQuotaCost, 1e-9)
}
