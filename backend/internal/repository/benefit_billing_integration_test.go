//go:build integration

package repository

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestBenefitBillingRollsBackAndReplaysOnce(t *testing.T) {
	ctx := context.Background()
	client := testEntClient(t)
	repo := NewUsageBillingRepository(client, integrationDB)
	logs := newUsageLogRepositoryWithSQL(client, integrationDB)
	user := mustCreateUser(t, client, &service.User{Email: uuid.NewString() + "@example.com", Balance: 1})
	account := mustCreateAccount(t, client, &service.Account{Name: uuid.NewString(), Type: service.AccountTypeAPIKey, Platform: service.PlatformDeepseek})
	// Apply commits its own transactions, so the harness cannot use testEntTx.
	// Remove this user's fixtures before the scheduler and dashboard suites.
	t.Cleanup(func() {
		for _, query := range []string{
			"DELETE FROM usage_billing_dedup WHERE api_key_id IN (SELECT id FROM api_keys WHERE user_id=$1)",
			"DELETE FROM usage_logs WHERE user_id=$1",
			"DELETE FROM token_reservations WHERE user_id=$1",
			"DELETE FROM token_ledger WHERE pack_id IN (SELECT id FROM token_packs WHERE user_id=$1)",
			"DELETE FROM token_packs WHERE user_id=$1",
			"WITH removed AS (DELETE FROM marketing_grants WHERE user_id=$1 RETURNING campaign_id) DELETE FROM marketing_campaigns WHERE id IN (SELECT campaign_id FROM removed)",
			"DELETE FROM marketing_order_events WHERE user_id=$1",
			"DELETE FROM api_keys WHERE user_id=$1",
			"DELETE FROM users WHERE id=$1",
		} {
			_, err := integrationDB.Exec(query, user.ID)
			require.NoError(t, err)
		}
		_, err := integrationDB.Exec("DELETE FROM accounts WHERE id=$1", account.ID)
		require.NoError(t, err)
	})
	for _, source := range []string{"balance", "benefit"} {
		t.Run(source, func(t *testing.T) {
			key := mustCreateApiKey(t, client, &service.APIKey{UserID: user.ID, Key: uuid.NewString()})
			only := source == "benefit"
			if only {
				_, err := integrationDB.Exec("UPDATE api_keys SET benefit_mode='benefit_only' WHERE id=$1", key.ID)
				require.NoError(t, err)
			}
			var pack int64
			err := integrationDB.QueryRow(`WITH campaign AS (INSERT INTO marketing_campaigns(spec) VALUES('{}') RETURNING id),
				event AS (INSERT INTO marketing_order_events(order_id,user_id,snapshot,quote_cents) VALUES($1,$2,'[]',10000) RETURNING order_id),
				issued AS (INSERT INTO marketing_grants(order_id,user_id,campaign_id,version,tier,mode,status,budget)
				 SELECT event.order_id,$2,campaign.id,1,'{}','shared','issued',5000 FROM event,campaign RETURNING id)
				INSERT INTO token_packs(grant_id,item,user_id,scope,total,available,held,expires_at)
				 SELECT id,0,$2,'{}',5000,0,5000,now()+interval '1 day' FROM issued RETURNING id`, -key.ID, user.ID).Scan(&pack)
			require.NoError(t, err)
			request := uuid.NewString()
			log := &service.UsageLog{RequestID: request, UserID: user.ID, APIKeyID: key.ID, AccountID: account.ID,
				Model: "local-chat", InputTokens: 3000, OutputTokens: 2000, TotalCost: .011, CreatedAt: time.Now()}
			bound := 5000
			if !only {
				log.OutputTokens = 5000
				log.TotalCost = .023
				log.ActualCost = .012
				bound = 8000
			}
			cmd := &service.UsageBillingCommand{RequestID: request, APIKeyID: key.ID, UserID: user.ID, AccountID: account.ID,
				BenefitOnly: only, BalanceCost: log.ActualCost, Model: log.Model, InputTokens: log.InputTokens, OutputTokens: log.OutputTokens,
				Benefit: &service.BenefitCharge{Log: log, Covered: 5000, Original: log.TotalCost, Parts: []service.BenefitPart{
					{Category: "input", Tokens: 3000, Saved: .003}, {Category: "output", Tokens: 2000, Saved: .008},
				}}}
			cmd.Normalize()
			payload, err := json.Marshal(cmd)
			require.NoError(t, err)
			_, err = integrationDB.Exec(`INSERT INTO token_reservations(request_id,api_key_id,user_id,benefit_only,group_id,platform,model,
				fingerprint,account_id,requested_model,input_limit,bound,reserved,allocations,source,state,command)
				VALUES($1,$2,$3,$4,1,'deepseek',$5,'fixture',$6,$5,3000,$7,5000,
				 jsonb_build_array(jsonb_build_object('Pack',$8::bigint,'Amount',5000)),$9,'metered',$10)`,
				request, key.ID, user.ID, only, log.Model, account.ID, bound, pack, source, string(payload))
			require.NoError(t, err)

			// Force an insert conflict after the pack debit. All writes, including
			// the dedup claim, must roll back. A new process only has the JSON job.
			inserted, err := logs.createSingle(ctx, integrationDB, log)
			require.NoError(t, err)
			require.True(t, inserted)
			_, err = repo.Apply(ctx, cmd)
			require.ErrorIs(t, err, service.ErrBenefitCharge)
			var held int64
			var saved []byte
			require.NoError(t, integrationDB.QueryRow(`SELECT p.held,r.command FROM token_packs p,token_reservations r
				WHERE p.id=$1 AND r.request_id=$2 AND r.state='metered'`, pack, request).Scan(&held, &saved))
			require.EqualValues(t, 5000, held)
			_, err = integrationDB.Exec("DELETE FROM usage_logs WHERE id=$1", log.ID)
			require.NoError(t, err)
			for i := 0; i < 2; i++ {
				var replay service.UsageBillingCommand
				require.NoError(t, json.Unmarshal(saved, &replay))
				result, err := repo.Apply(ctx, &replay)
				require.NoError(t, err)
				require.Equal(t, i == 0, result.Applied)
			}
			var consumed, successful int64
			require.NoError(t, integrationDB.QueryRow("SELECT sum(amount) FROM token_ledger WHERE event=$1 AND action='consume'", request).Scan(&consumed))
			require.EqualValues(t, 5000, consumed)
			require.NoError(t, integrationDB.QueryRow("SELECT count(*) FROM usage_logs ul WHERE ul.request_id=$1 AND "+usageLogSuccessFilterUL, request).Scan(&successful))
			require.EqualValues(t, 1, successful)
		})
	}
	var balance float64
	require.NoError(t, integrationDB.QueryRow("SELECT balance FROM users WHERE id=$1", user.ID).Scan(&balance))
	require.InDelta(t, .988, balance, 1e-9)
	stats, err := logs.GetUserDashboardStats(ctx, user.ID)
	require.NoError(t, err)
	require.EqualValues(t, 2, stats.TotalRequests)
	require.InDelta(t, .012, stats.TotalActualCost, 1e-9)
}
