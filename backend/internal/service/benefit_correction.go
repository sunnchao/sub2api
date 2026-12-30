package service

import (
	"context"
	"database/sql"
	"time"

	"github.com/tidwall/gjson"
)

type benefitCorrection struct {
	Actor           int64
	Receipt, Reason string
}

// Correcting absent usage never re-dispatches the prompt. Reuse the billing
// pipeline with the original group, source, account and pricing instant.
func (m *MarketingService) correctMeter(ctx context.Context, actor int64, in MarketingEdit) (any, error) {
	if !gjson.Valid(in.Usage) || !gjson.Parse(in.Usage).IsObject() {
		return nil, invalidBenefit("Expected a provider usage object")
	}
	usage, ok := extractOpenAIUsageFromJSONBytes([]byte(`{"usage":` + in.Usage + "}"))
	if !ok || !validBenefitUsage(gjson.Parse(in.Usage), usage) {
		return nil, invalidBenefit("Incomplete token counts")
	}
	r := &BenefitReservation{Request: in.Request, Correction: &benefitCorrection{Actor: actor, Receipt: in.Receipt, Reason: in.Reason}}
	var userID, keyID, accountID int64
	var requested, hash string
	var subID sql.NullInt64
	var at time.Time
	err := m.db.QueryRowContext(ctx, `SELECT user_id,api_key_id,account_id,group_id,platform,model,requested_model,source,subscription_id,bound,reserved,input_limit,fingerprint,created_at
 FROM token_reservations WHERE request_id=$1 AND state='review'`, r.Request).Scan(&userID, &keyID, &accountID, &r.Group, &r.Platform, &r.Model, &requested, &r.Source, &subID, &r.Bound, &r.Reserved, &r.InputLimit, &hash, &at)
	if err == sql.ErrNoRows {
		return nil, benefitConflict()
	}
	if err != nil {
		return nil, err
	}
	r.OutputLimit = r.Bound - r.InputLimit
	key, err := m.keys.GetByID(ctx, keyID)
	if err != nil {
		return nil, err
	}
	group, err := m.keys.groupRepo.GetByID(ctx, r.Group)
	if err != nil {
		return nil, err
	}
	user, err := m.keys.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	account, err := m.gateway.accountRepo.GetByID(ctx, accountID)
	if err != nil {
		return nil, err
	}
	if account.Platform != r.Platform || key.UserID != userID {
		return nil, benefitConflict()
	}
	var sub *UserSubscription
	if subID.Valid {
		sub, err = m.keys.userSubRepo.GetByID(ctx, subID.Int64)
		if err != nil {
			return nil, err
		}
		if sub.UserID != userID {
			return nil, benefitConflict()
		}
	}
	result := &OpenAIForwardResult{RequestID: r.Request, Model: requested, UpstreamModel: r.Model, BillingModel: r.Model, Usage: usage, Benefit: r, benefitMetered: true}
	err = m.gateway.RecordUsage(ctx, &OpenAIRecordUsageInput{Result: result, APIKey: key.CloneWithGroup(group), APIKeyService: m.keys, Account: account, User: user, Subscription: sub, PricingAt: at, RequestPayloadHash: hash, QuotaPlatform: r.Platform, InboundEndpoint: "/v1/chat/completions"})
	return map[string]string{"request_id": r.Request}, err
}

func (s *BenefitStore) persistCorrection(ctx context.Context, cmd *UsageBillingCommand, raw string) error {
	correction := cmd.Benefit.Correction
	return benefitTx(ctx, s.db, func(tx *sql.Tx) error {
		var id string
		err := tx.QueryRowContext(ctx, `UPDATE token_reservations SET state='metered',command=$4,updated_at=now()
 WHERE request_id=$1 AND api_key_id=$2 AND user_id=$3 AND state='review' RETURNING request_id`, cmd.RequestID, cmd.APIKeyID, cmd.UserID, raw).Scan(&id)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO marketing_audit(actor,action,target,reason,before_value,after_value)
 VALUES($1,'meter',$2,$3,jsonb_build_object('request_id',$4::text,'state','review'),$5::jsonb)`, correction.Actor, cmd.APIKeyID, correction.Reason+" | "+correction.Receipt, id, raw)
		return err
	})
}
