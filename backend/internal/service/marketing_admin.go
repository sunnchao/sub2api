package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
)

type MarketingEdit struct {
	ID           int64                  `json:"id"`
	Version      int                    `json:"version"`
	Reason       string                 `json:"reason,omitempty"`
	CampaignType string                 `json:"campaign_type,omitempty"`
	Campaign     MarketingCampaign      `json:"campaign"`
	TimedOpen    *TimedOpenCampaignSpec `json:"timed_open,omitempty"`
	Template     BenefitTemplate        `json:"template"`
	Cents        int64                  `json:"cents"`
	Delta        int64                  `json:"delta"`
	Expires      *time.Time             `json:"expires"`
	Receipt      string                 `json:"receipt"`
	Usage        string                 `json:"usage"`
	Request      string                 `json:"request"`
	ConfirmedAt  *time.Time             `json:"confirmed_at"`
}

// Older clients can still supply an audit note. New clients only send the
// action, which also provides a non-empty detail for review resolutions.
func marketingAuditReason(reason, action string) string {
	if strings.TrimSpace(reason) == "" {
		return action
	}
	return reason
}

func (m *MarketingService) Edit(ctx context.Context, actor int64, action string, in MarketingEdit) (any, error) {
	if action == "refund-preview" {
		return m.refundPreview(ctx, in.ID, in.Cents)
	}
	if action == "simulate" {
		c := in.Campaign
		if err := c.validate(); err != nil {
			return nil, err
		}
		t, gap := c.tier(in.Cents)
		return map[string]any{"tier": t, "gap": gap, "budget": t.budget(c.Mode)}, nil
	}
	if actor <= 0 {
		return nil, invalidBenefit("An administrator is required")
	}
	in.Reason = marketingAuditReason(in.Reason, action)
	if (action == "meter" || action == "release" || action == "verify" || action == "resume") && strings.TrimSpace(in.Receipt) == "" {
		return nil, invalidBenefit("A provider receipt reference is required")
	}
	if action == "meter" {
		return m.correctMeter(ctx, actor, in)
	}
	if action == "release" || action == "verify" || action == "resume" {
		in.Reason += " | " + in.Receipt
	}
	var result json.RawMessage
	notifyTimedOpen := false
	err := benefitTx(ctx, m.db, func(tx *sql.Tx) error {
		id := in.ID
		var before json.RawMessage
		var table string
		switch action {
		case "campaigns", "publish", "pause", "end":
			table = "marketing_campaigns"
		case "templates":
			table = "benefit_templates"
		case "retry", "resolve", "verify":
			table = "marketing_order_events"
		case "adjust", "freeze", "unfreeze", "revoke":
			table = "token_packs"
		case "release", "resume":
			table = "token_reservations"
		default:
			return invalidBenefit("Unknown marketing action")
		}
		read := func(dst *json.RawMessage) error {
			field := "id"
			var key any = id
			if table == "marketing_order_events" {
				field = "order_id"
			}
			if table == "token_reservations" {
				field = "request_id"
				key = in.Request
			}
			return tx.QueryRowContext(ctx, "SELECT to_jsonb(a) FROM "+table+" a WHERE "+field+"=$1 FOR UPDATE", key).Scan(dst)
		}
		if table == "token_packs" {
			if _, err := tx.ExecContext(ctx, `SELECT c.id FROM marketing_campaigns c JOIN marketing_grants g ON c.id=g.campaign_id JOIN token_packs p ON p.grant_id=g.id WHERE p.id=$1 FOR UPDATE OF c,g`, id); err != nil {
				return err
			}
		}
		if id != 0 || action == "release" || action == "resume" {
			if err := read(&before); err != nil {
				return err
			}
		}
		var err error
		switch action {
		case "campaigns", "templates":
			var spec string
			campaignType := CampaignTypeRechargeTokenBenefit
			if action == "templates" {
				if err = in.Template.validate(); err != nil {
					return err
				}
				spec = benefitJSON(in.Template)
			} else {
				reqType := strings.TrimSpace(in.CampaignType)
				if reqType == "" {
					if in.TimedOpen != nil {
						reqType = CampaignTypeGroupTimedOpen
					} else {
						reqType = CampaignTypeRechargeTokenBenefit
					}
				}
				if reqType != CampaignTypeRechargeTokenBenefit && reqType != CampaignTypeGroupTimedOpen {
					return invalidBenefit("Unknown campaign_type")
				}
				if id != 0 {
					var existing struct {
						CampaignType string `json:"campaign_type"`
					}
					if err = json.Unmarshal(before, &existing); err != nil {
						return err
					}
					if existing.CampaignType == "" {
						existing.CampaignType = CampaignTypeRechargeTokenBenefit
					}
					if existing.CampaignType != reqType {
						return invalidBenefit("campaign_type cannot be changed after creation")
					}
				}
				campaignType = reqType
				if campaignType == CampaignTypeGroupTimedOpen {
					if in.TimedOpen == nil {
						return invalidTimedOpen("timed_open spec is required")
					}
					if err = in.TimedOpen.Validate(); err != nil {
						return err
					}
					if err = validateTimedOpenTargetGroupTx(ctx, tx, in.TimedOpen.GroupID); err != nil {
						return err
					}
					spec, err = marshalTimedOpenSpec(*in.TimedOpen)
					if err != nil {
						return err
					}
				} else {
					if err = in.Campaign.validate(); err != nil {
						return err
					}
					spec = benefitJSON(in.Campaign)
				}
			}
			if id == 0 {
				if action == "campaigns" {
					err = tx.QueryRowContext(ctx, "INSERT INTO marketing_campaigns (campaign_type,spec) VALUES($1,$2) RETURNING id", campaignType, spec).Scan(&id)
				} else {
					err = tx.QueryRowContext(ctx, "INSERT INTO "+table+" (spec) VALUES($1) RETURNING id", spec).Scan(&id)
				}
			} else {
				if action == "campaigns" {
					err = tx.QueryRowContext(ctx, "UPDATE marketing_campaigns SET spec=$1,version=version+1,updated_at=now() WHERE id=$2 AND version=$3 RETURNING id", spec, id, in.Version).Scan(&id)
				} else {
					err = tx.QueryRowContext(ctx, "UPDATE "+table+" SET spec=$1,version=version+1 WHERE id=$2 AND version=$3 RETURNING id", spec, id, in.Version).Scan(&id)
				}
			}
		case "publish", "pause", "end":
			status := map[string]string{"publish": "published", "pause": "paused", "end": "ended"}[action]
			var meta struct {
				CampaignType string `json:"campaign_type"`
			}
			if err = json.Unmarshal(before, &meta); err != nil {
				return err
			}
			if meta.CampaignType == "" {
				meta.CampaignType = CampaignTypeRechargeTokenBenefit
			}
			var timedRow struct {
				Spec      TimedOpenCampaignSpec `json:"spec"`
				Published TimedOpenCampaignSpec `json:"published"`
			}
			if action == "publish" {
				if meta.CampaignType == CampaignTypeGroupTimedOpen {
					if err = json.Unmarshal(before, &timedRow); err != nil {
						return err
					}
					if err = timedRow.Spec.Validate(); err != nil {
						return err
					}
					if !timedRow.Spec.EndsAt.After(time.Now()) {
						return invalidTimedOpen("Campaign has ended")
					}
					if err = validateTimedOpenTargetGroupTx(ctx, tx, timedRow.Spec.GroupID); err != nil {
						return err
					}
				} else {
					var row struct{ Spec MarketingCampaign }
					if err = json.Unmarshal(before, &row); err != nil {
						return err
					}
					if err = row.Spec.validate(); err != nil {
						return err
					}
					if !row.Spec.Ends.After(time.Now()) {
						return invalidBenefit("Campaign has ended")
					}
					for _, tier := range row.Spec.Tiers {
						for _, pack := range tier.Rewards {
							for _, r := range pack.Routes {
								var active bool
								if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM groups WHERE id=$1 AND status='active' AND deleted_at IS NULL)", r.Group).Scan(&active); err != nil {
									return err
								}
								if !active {
									return invalidBenefit("Unknown or disabled billing group")
								}
							}
						}
					}
				}
			}
			err = tx.QueryRowContext(ctx, `UPDATE marketing_campaigns SET status=$2,published=CASE WHEN $2='published' THEN spec ELSE published END,
    published_version=CASE WHEN $2='published' THEN version ELSE published_version END,updated_at=now() WHERE id=$1 AND version=$3 AND status<>'ended' RETURNING id`, id, status, in.Version).Scan(&id)
			if err == nil && meta.CampaignType == CampaignTypeGroupTimedOpen {
				if action == "publish" {
					if _, err = ensureTimedOpenSchedulesTx(ctx, tx, id, timedRow.Spec, time.Now().UTC(), &timedRow.Published); err != nil {
						return err
					}
				}
				notifyTimedOpen = true
			}
		case "retry":
			err = tx.QueryRowContext(ctx, "UPDATE marketing_order_events SET attempts=0,retry_at=now() WHERE order_id=$1 AND state='failed' RETURNING order_id", id).Scan(&id)
		case "verify":
			// Only allow a provider-documented correction to confirmation time.
			// The worker still checks the original rules, first payment and limits.
			if in.ConfirmedAt == nil {
				return invalidBenefit("Payment confirmation time is required")
			}
			err = tx.QueryRowContext(ctx, `UPDATE marketing_order_events e SET paid_at=$2,frozen=false,state='ready',retry_at=now(),attempts=0
            FROM payment_orders o WHERE e.order_id=$1 AND o.id=e.order_id AND o.status='COMPLETED'
              AND e.state='review' AND e.detail IN ('payment confirmation outside order window','confirmation outside campaign window')
              AND $2>=o.created_at AND $2<o.expires_at AND $2<=now() AND e.refund_cents=0 AND NOT e.reconcile
              AND NOT EXISTS (SELECT FROM marketing_grants WHERE order_id=e.order_id) RETURNING e.order_id`, id, in.ConfirmedAt).Scan(&id)
		case "resolve":
			// A review decision accepts the loss / denies an ambiguous grant. It
			// cannot invent a payment or retry the balance fulfillment path.
			err = tx.QueryRowContext(ctx, `UPDATE marketing_order_events SET state=CASE WHEN EXISTS(SELECT FROM marketing_grants WHERE order_id=$1) THEN 'granted' ELSE 'skipped' END,
   detail=$2,frozen=false WHERE order_id=$1 AND state='review' AND NOT EXISTS (SELECT FROM payment_orders WHERE id=$1 AND status IN ('REFUNDING','REFUND_PENDING','REFUND_REQUESTED','REFUND_FAILED')) RETURNING order_id`, id, in.Reason).Scan(&id)
		case "resume":
			// Only the incident which most recently disabled the route may clear it.
			err = tx.QueryRowContext(ctx, "DELETE FROM token_disabled_routes WHERE request_id=$1 RETURNING group_id", in.Request).Scan(&id)
		case "release":
			err = releaseBenefitReview(ctx, tx, in.Request)
		default:
			err = editPack(ctx, tx, action, in)
		}
		if err != nil {
			return err
		}
		if action == "resume" {
			result = json.RawMessage(benefitJSON(map[string]any{"request_id": in.Request, "disabled": false}))
		} else if err = read(&result); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO marketing_audit(actor,action,target,reason,before_value,after_value) VALUES($1,$2,$3,$4,$5,$6)`, actor, action, id, in.Reason, benefitJSON(before), string(result))
		return err
	})
	if err == nil && notifyTimedOpen {
		m.notifyTimedOpenChanged(ctx)
	}
	return result, err
}

func validateTimedOpenTargetGroupTx(ctx context.Context, tx *sql.Tx, groupID int64) error {
	var status, subType string
	err := tx.QueryRowContext(ctx,
		`SELECT status, subscription_type FROM groups WHERE id=$1 AND deleted_at IS NULL`,
		groupID,
	).Scan(&status, &subType)
	if err != nil {
		return invalidTimedOpen("Target group not found")
	}
	if status != StatusActive {
		return invalidTimedOpen("Target group must be active")
	}
	if subType != SubscriptionTypeStandard {
		return invalidTimedOpen("Only standard balance groups are supported for timed open campaigns")
	}
	return nil
}
func editPack(ctx context.Context, tx *sql.Tx, action string, in MarketingEdit) error {
	var available, held, grant int64
	var frozen bool
	var expires time.Time
	err := tx.QueryRowContext(ctx, `SELECT p.available,p.held,p.grant_id,e.frozen,p.expires_at FROM token_packs p JOIN marketing_grants g ON p.grant_id=g.id JOIN marketing_order_events e USING(order_id) WHERE p.id=$1`, in.ID).Scan(&available, &held, &grant, &frozen, &expires)
	if err != nil {
		return err
	}
	delta := in.Delta
	switch action {
	case "freeze", "unfreeze":
		_, err = tx.ExecContext(ctx, "UPDATE token_packs SET frozen=$2 WHERE id=$1", in.ID, action == "freeze")
		return err
	case "revoke":
		if held != 0 {
			return invalidBenefit("Freeze the pack and wait for outstanding reservations to settle before revoking")
		}
		delta = -available
	case "adjust":
		if in.Expires != nil {
			expires = *in.Expires
		}
		if frozen || !expires.After(time.Now()) || delta < -available || delta > 1e13 {
			return invalidBenefit("Invalid adjustment")
		}
		if delta > 0 {
			err = tx.QueryRowContext(ctx, `UPDATE marketing_grants g SET budget=budget+$2 FROM marketing_campaigns c WHERE g.id=$1 AND c.id=g.campaign_id
   AND g.status='issued' AND ((published->>'budget')::bigint=0 OR (SELECT sum(budget) FROM marketing_grants WHERE campaign_id=c.id)+$2 <= (published->>'budget')::bigint) RETURNING g.id`, grant, delta).Scan(&grant)
			if err != nil {
				return err
			}
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE token_packs SET available=available+$2,total=total+greatest($2::bigint,0),revoked=revoked-least($2::bigint,0),expires_at=$3 WHERE id=$1`, in.ID, delta, expires); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO token_ledger(pack_id,event,action,amount) VALUES($1,$2,$3,$4)", in.ID, uuid.NewString(), action, delta)
	return err
}

const marketingPacksSQL = `SELECT p.*,g.order_id,e.frozen OR p.frozen AS blocked,g.campaign_id FROM token_packs p JOIN marketing_grants g ON g.id=p.grant_id JOIN marketing_order_events e USING(order_id)`
const marketingStatsSQL = `WITH grants AS (
 SELECT g.campaign_id,count(*) AS orders,sum(e.paid_cents) AS paid,sum(e.refund_cents) AS refunded,sum(g.budget) AS committed,
 sum(g.budget) FILTER(WHERE g.status='choice') AS pending,sum(g.loss) AS loss FROM marketing_grants g JOIN marketing_order_events e USING(order_id) GROUP BY 1),
 packs AS (SELECT g.campaign_id,sum(p.total) issued,sum(p.available) available,sum(p.used) used,sum(p.held) held,sum(p.revoked) revoked,sum(p.expired) expired,
 sum((SELECT sum(l.saved_usd) FROM token_ledger l WHERE l.pack_id=p.id)) saved,
 CASE WHEN bool_or(EXISTS(SELECT FROM token_ledger l WHERE l.pack_id=p.id AND action='consume' AND estimated_usd IS NULL)) THEN NULL ELSE coalesce(sum((SELECT sum(l.estimated_usd) FROM token_ledger l WHERE l.pack_id=p.id)),0) END estimated FROM token_packs p JOIN marketing_grants g ON g.id=p.grant_id GROUP BY 1),
 overruns AS (
 SELECT g.campaign_id,sum(r.loss) AS tokens FROM token_reservations r
 JOIN token_packs p ON p.id=(r.allocations->-1->>'Pack')::bigint JOIN marketing_grants g ON g.id=p.grant_id
 WHERE r.loss>0 GROUP BY g.campaign_id)
 SELECT c.id,c.spec->>'name' AS name,orders,paid,refunded,committed,pending,coalesce(g.loss,0)+coalesce(o.tokens,0) AS loss,
 issued,available,used,held,revoked,expired,saved,estimated FROM marketing_campaigns c
 LEFT JOIN grants g ON g.campaign_id=c.id LEFT JOIN packs p ON p.campaign_id=c.id
 LEFT JOIN overruns o ON o.campaign_id=c.id WHERE c.campaign_type='recharge_token_benefit' ORDER BY c.id DESC`

func (m *MarketingService) List(ctx context.Context, kind string, uid, filter int64, offset int) ([]json.RawMessage, error) {
	var q string
	var args []any
	if uid > 0 {
		args = []any{uid}
		switch kind {
		case "packs":
			q = marketingPacksSQL + " WHERE p.user_id=$1 ORDER BY p.expires_at,p.id"
		case "grants":
			q = `SELECT g.id,g.order_id,g.status,g.mode,g.tier,g.choice,g.choose_by,g.created_at,e.frozen,e.state
 FROM marketing_grants g JOIN marketing_order_events e USING(order_id) WHERE g.user_id=$1 ORDER BY g.id DESC`
		case "orders":
			q = `SELECT e.order_id,CASE WHEN e.state='pending' AND o.paid_at IS NOT NULL THEN 'processing' ELSE e.state END AS state,e.frozen,g.status,g.id AS grant_id FROM marketing_order_events e JOIN payment_orders o ON o.id=e.order_id LEFT JOIN marketing_grants g USING(order_id) WHERE e.user_id=$1 AND (e.state<>'pending' OR o.paid_at IS NOT NULL) AND ($2::bigint=0 OR e.order_id=$2) ORDER BY e.order_id DESC`
			args = append(args, filter)
		case "usage":
			// Prefer the exact billed cost while the request log is retained. The
			// independent ledger survives log cleanup and preserves both amounts.
			q = `SELECT r.request_id, r.api_key_id, r.group_id, r.platform, r.model, r.state, r.reserved, r.consumed,
    r.source, r.original_usd, r.saved_usd, r.created_at, r.input, r.output, r.cache_read, r.cache_write,
    r.benefit_funding_source, COALESCE(ul.actual_cost, (r.original_usd - r.saved_usd)::numeric(20,10)) AS actual_cost
 FROM token_benefit_usage r LEFT JOIN usage_logs ul ON ul.request_id=r.request_id
    AND ul.api_key_id=r.api_key_id AND ul.user_id=r.user_id AND ul.benefit_settled
 WHERE r.user_id=$1 ORDER BY r.created_at DESC, r.request_id`
		case "ledger":
			q = `SELECT l.id,l.pack_id,l.event,l.action,l.category,l.amount,l.saved_usd,l.created_at
 FROM token_ledger l JOIN token_packs p ON p.id=l.pack_id WHERE p.user_id=$1 AND ($2::bigint=0 OR p.id=$2) ORDER BY l.id DESC`
			args = append(args, filter)
		case "summary":
			q = `SELECT sum(available) FILTER (WHERE NOT blocked AND expires_at>now()) available,sum(used) used,sum(held) held,(SELECT sum(saved_usd) FROM token_reservations WHERE user_id=$1) saved FROM (` + marketingPacksSQL + `) a WHERE user_id=$1`
		}
	} else {
		switch kind {
		case "templates":
			q = "SELECT * FROM benefit_templates ORDER BY id DESC"
		case "campaigns":
			switch filter {
			case 1:
				q = "SELECT * FROM marketing_campaigns WHERE campaign_type='recharge_token_benefit' ORDER BY id DESC"
			case 2:
				q = "SELECT * FROM marketing_campaigns WHERE campaign_type='group_timed_open' ORDER BY id DESC"
			default:
				q = "SELECT * FROM marketing_campaigns ORDER BY id DESC"
			}
		case "grants":
			q = `SELECT e.order_id,e.user_id,e.paid_cents,e.refund_cents,e.is_first,e.state,e.frozen,e.attempts,e.detail,g.id,g.status,g.budget,g.campaign_id,g.version,g.loss,g.choice,g.choose_by FROM marketing_order_events e LEFT JOIN marketing_grants g USING(order_id) WHERE e.state<>'pending' AND ($1::bigint=0 OR e.order_id=$1) ORDER BY e.order_id DESC`
			args = []any{filter}
		case "packs":
			q = marketingPacksSQL + " WHERE ($1::bigint=0 OR g.order_id=$1) ORDER BY p.id DESC"
			args = []any{filter}
		case "stats":
			q = marketingStatsSQL
		case "audit":
			q = "SELECT * FROM marketing_audit ORDER BY id DESC"
		case "exceptions":
			q = "SELECT request_id,api_key_id,user_id,model,group_id,state,reserved,loss,created_at,source,EXISTS(SELECT FROM token_disabled_routes d WHERE d.request_id=r.request_id) AS disabled FROM token_reservations r WHERE state IN ('review','metered') OR loss>0 OR (state='settled' AND (command->'Benefit'->>'Exceeded')::boolean) ORDER BY created_at DESC"
		}
	}
	if q == "" || offset < 0 {
		return nil, invalidBenefit("Invalid list")
	}
	rows, err := m.db.QueryContext(ctx, "SELECT to_jsonb(a) FROM ("+q+" LIMIT 100 OFFSET "+fmt.Sprint(offset)+") a", args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	list := []json.RawMessage{}
	for rows.Next() {
		var item json.RawMessage
		if err = rows.Scan(&item); err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, rows.Err()
}

// Preview the same entitlement caps used by refundGrant without taking locks.
func (m *MarketingService) refundPreview(ctx context.Context, order, balanceCents int64) (map[string]any, error) {
	var raw, previous []byte
	var campaign, paid, pending int64
	var amount float64
	var status string
	err := m.db.QueryRowContext(ctx, `SELECT e.snapshot,g.tier,g.campaign_id,e.paid_cents,o.amount,g.status,g.budget
 FROM marketing_order_events e JOIN payment_orders o ON o.id=e.order_id JOIN marketing_grants g USING(order_id) WHERE e.order_id=$1`, order).Scan(&raw, &previous, &campaign, &paid, &amount, &status, &pending)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var rules []MarketingCampaign
	var old, next BenefitTier
	if err = json.Unmarshal(raw, &rules); err != nil {
		return nil, err
	}
	if err = json.Unmarshal(previous, &old); err != nil {
		return nil, err
	}
	refund := int64(math.Round(100 * calculateGatewayRefundAmount(amount, float64(paid)/100, float64(balanceCents)/100, "CNY")))
	for _, c := range rules {
		if c.ID == campaign {
			next, _ = c.tier(paid - refund)
		}
	}
	if status == "choice" {
		return map[string]any{"pending": pending, "revoke": max(0, pending-next.budget("choice")), "review": !compatibleTiers(old, next)}, nil
	}
	rows, err := m.db.QueryContext(ctx, `SELECT p.item,p.available,p.used,p.held FROM token_packs p JOIN marketing_grants g ON g.id=p.grant_id WHERE g.order_id=$1`, order)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var used, held, remove int64
	review := !compatibleTiers(old, next)
	for rows.Next() {
		var item int
		var available, u, h, cap int64
		if err = rows.Scan(&item, &available, &u, &h); err != nil {
			return nil, err
		}
		if item < len(next.Rewards) {
			cap = next.Rewards[item].Tokens
		}
		used += u
		held += h
		remove += max(0, available-max(0, cap-u-h))
		review = review || (u > cap && paid > refund)
	}
	return map[string]any{"used": used, "held": held, "revoke": remove, "review": review}, rows.Err()
}
