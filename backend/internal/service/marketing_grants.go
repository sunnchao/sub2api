package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"time"
)

type marketingEvent struct {
	order, uid, paid, refund int64
	first, frozen, reconcile bool
	paidAt, expires          time.Time
	state                    string
	rules                    []MarketingCampaign
}

func loadMarketingEvent(ctx context.Context, tx *sql.Tx, order int64) (marketingEvent, error) {
	var e marketingEvent
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT e.order_id,e.user_id,e.paid_cents,e.refund_cents,e.is_first,e.paid_at,o.expires_at,e.frozen,e.reconcile,e.state,e.snapshot
 FROM marketing_order_events e JOIN payment_orders o ON o.id=e.order_id WHERE order_id=$1 AND e.paid_at IS NOT NULL FOR UPDATE OF e`, order).Scan(&e.order, &e.uid, &e.paid, &e.refund, &e.first, &e.paidAt, &e.expires, &e.frozen, &e.reconcile, &e.state, &raw)
	if err != nil {
		return e, err
	}
	return e, json.Unmarshal(raw, &e.rules)
}
func (e marketingEvent) finish(ctx context.Context, tx *sql.Tx, status, detail string) error {
	_, err := tx.ExecContext(ctx, `UPDATE marketing_order_events SET state=$2,detail=$3,reconcile=false,frozen=($2='review'),attempts=0 WHERE order_id=$1`, e.order, status, detail)
	return err
}
func (m *MarketingService) process(ctx context.Context, order int64) error {
	return benefitTx(ctx, m.db, func(tx *sql.Tx) error {
		e, err := loadMarketingEvent(ctx, tx, order)
		if err != nil {
			return err
		}
		if e.reconcile {
			// A refund cannot reopen a prior inventory rejection or a review
			// closed by an operator without granting a reward.
			if e.state == "skipped" {
				return e.finish(ctx, tx, "skipped", "refund on previously skipped order")
			}
			err = e.refundGrant(ctx, tx)
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if e.refund >= e.paid {
				return e.finish(ctx, tx, "revoked", "refunded before grant")
			}
		} else if e.frozen || (e.state != "ready" && e.state != "failed") {
			return nil
		}
		if e.paid <= 0 || !e.paidAt.Before(e.expires) {
			return e.finish(ctx, tx, "review", "payment confirmation outside order window")
		}
		// Different snapshots may rank the same campaigns in different orders.
		ids := make([]int64, 0, len(e.rules))
		for _, c := range e.rules {
			ids = append(ids, c.ID)
		}
		slices.Sort(ids)
		for _, id := range ids {
			if _, err = tx.ExecContext(ctx, "SELECT id FROM marketing_campaigns WHERE id=$1 FOR UPDATE", id); err != nil {
				return err
			}
		}
		detail := ""
		for _, c := range e.rules {
			if c.First && !e.first {
				continue
			}
			tier, _ := c.tier(e.paid)
			if len(tier.Rewards) == 0 {
				continue
			}
			if e.paidAt.Before(c.Starts) || !e.paidAt.Before(c.Ends) {
				return e.finish(ctx, tx, "review", "confirmation outside campaign window")
			}
			if e.refund > 0 {
				original := tier
				tier, _ = c.tier(e.paid - e.refund)
				if !compatibleTiers(original, tier) {
					return e.finish(ctx, tx, "review", "refund before grant changes model scope")
				}
				if len(tier.Rewards) == 0 {
					return e.finish(ctx, tx, "revoked", "below threshold after refund")
				}
			}
			n := tier.budget(c.Mode)
			ok, err := c.hasStock(ctx, tx, e.uid, n)
			if err != nil {
				return err
			}
			if !ok {
				detail += fmt.Sprintf("campaign %d: limit reached. ", c.ID)
				continue
			}
			status := "issued"
			var deadline any
			if c.Mode == "choice" {
				status = "choice"
				deadline = time.Now().Add(time.Duration(c.ChooseDays) * 24 * time.Hour)
			}
			var id int64
			err = tx.QueryRowContext(ctx, `INSERT INTO marketing_grants(order_id,user_id,campaign_id,version,mode,tier,budget,status,choose_by)
    VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`, order, e.uid, c.ID, c.Version, c.Mode, benefitJSON(tier), n, status, deadline).Scan(&id)
			if err != nil {
				return err
			}
			if status == "issued" {
				for i, r := range tier.Rewards {
					if err = issuePack(ctx, tx, id, e.uid, i, r); err != nil {
						return err
					}
				}
			}
			return e.finish(ctx, tx, "granted", detail)
		}
		return e.finish(ctx, tx, "skipped", detail)
	})
}
func issuePack(ctx context.Context, tx *sql.Tx, grant, uid int64, item int, r BenefitTemplate) error {
	_, err := tx.ExecContext(ctx, `WITH added AS (INSERT INTO token_packs(grant_id,item,user_id,scope,total,available,expires_at)
 VALUES($1,$2,$3,$4,$5,$5,now()+$6*interval '24 hours') RETURNING id)
 INSERT INTO token_ledger(pack_id,event,action,amount) SELECT id,'grant','issue',$5 FROM added`, grant, item, uid, benefitJSON(r), r.Tokens, r.Days)
	return err
}
func (m *MarketingService) Choose(ctx context.Context, uid, id int64, item int) error {
	return benefitTx(ctx, m.db, func(tx *sql.Tx) error {
		var frozen bool
		err := tx.QueryRowContext(ctx, `SELECT frozen FROM marketing_order_events WHERE order_id=(SELECT order_id FROM marketing_grants WHERE id=$1 AND user_id=$2) FOR UPDATE`, id, uid).Scan(&frozen)
		if err != nil {
			return err
		}
		if frozen {
			return benefitConflict()
		}
		var choice sql.NullInt64
		var valid bool
		var raw []byte
		err = tx.QueryRowContext(ctx, `SELECT choice,status='choice' AND choose_by>clock_timestamp(),tier FROM marketing_grants WHERE id=$1 AND user_id=$2 AND mode='choice' FOR UPDATE`, id, uid).Scan(&choice, &valid, &raw)
		if err != nil {
			return err
		}
		if choice.Valid && int(choice.Int64) == item {
			return nil
		}
		if !valid {
			return benefitConflict()
		}
		var t BenefitTier
		if err = json.Unmarshal(raw, &t); err != nil {
			return err
		}
		if item < 0 || item >= len(t.Rewards) {
			return invalidBenefit("Invalid reward option")
		}
		r := t.Rewards[item]
		if err = issuePack(ctx, tx, id, uid, item, r); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE marketing_grants SET status='issued',choice=$2,budget=$3 WHERE id=$1", id, item, r.Tokens)
		return err
	})
}

// Re-price the original campaign only. Pending authorizations retain their
// holds until settlement and trigger another pass when the last hold clears.
func compatibleTiers(old, next BenefitTier) bool {
	if next.Cents == 0 {
		return true
	}
	if len(next.Rewards) != len(old.Rewards) {
		return false
	}
	for i, r := range next.Rewards {
		if !reflect.DeepEqual(r.Routes, old.Rewards[i].Routes) || r.Tokens > old.Rewards[i].Tokens {
			return false
		}
	}
	return true
}
func (e marketingEvent) refundGrant(ctx context.Context, tx *sql.Tx) error {
	var id, cid int64
	var raw []byte
	var choice sql.NullInt64
	var status, mode string
	err := tx.QueryRowContext(ctx, "SELECT id,campaign_id,tier,choice,status,mode FROM marketing_grants WHERE order_id=$1 FOR UPDATE", e.order).Scan(&id, &cid, &raw, &choice, &status, &mode)
	if err != nil {
		return err
	}
	var old, next BenefitTier
	if err = json.Unmarshal(raw, &old); err != nil {
		return err
	}
	for _, c := range e.rules {
		if c.ID == cid {
			next, _ = c.tier(e.paid - e.refund)
		}
	}
	if !compatibleTiers(old, next) {
		return e.finish(ctx, tx, "review", "refund changes reward options or model scope")
	}
	if status == "choice" {
		if next.Cents == 0 {
			status = "revoked"
		}
		_, err = tx.ExecContext(ctx, "UPDATE marketing_grants SET status=$2,tier=$3,budget=$4 WHERE id=$1", id, status, benefitJSON(next), next.budget(mode))
		if err != nil {
			return err
		}
		return e.finish(ctx, tx, "granted", "refund before choice")
	}
	rows, err := tx.QueryContext(ctx, "SELECT id,item,used,held,available FROM token_packs WHERE grant_id=$1 ORDER BY expires_at,created_at,id FOR UPDATE", id)
	if err != nil {
		return err
	}
	type balance struct {
		id, used, held, available int64
		item                      int
	}
	var packs []balance
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var b balance
		if err = rows.Scan(&b.id, &b.item, &b.used, &b.held, &b.available); err != nil {
			return err
		}
		packs = append(packs, b)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	var loss, held int64
	for _, p := range packs {
		var cap int64
		if next.Cents > 0 {
			cap = next.Rewards[p.item].Tokens
		}
		loss += max(0, p.used-cap)
		held += p.held
		remove := max(0, p.available-max(0, cap-p.used-p.held))
		if remove > 0 {
			_, err = tx.ExecContext(ctx, `WITH changed AS (UPDATE token_packs SET revoked=revoked+$2,available=available-$2 WHERE id=$1 RETURNING id,revoked)
   INSERT INTO token_ledger(pack_id,event,action,amount) SELECT id,'refund-'||revoked,'revoke',$2 FROM changed`, p.id, remove)
			if err != nil {
				return err
			}
		}
	}
	if next.Cents == 0 {
		status = "revoked"
	}
	if _, err = tx.ExecContext(ctx, "UPDATE marketing_grants SET status=$2,loss=$3 WHERE id=$1", id, status, loss); err != nil {
		return err
	}
	if held > 0 {
		_, err = tx.ExecContext(ctx, "UPDATE marketing_order_events SET state='refund_hold',retry_at=now()+interval '5 seconds' WHERE order_id=$1", e.order)
		return err
	}
	if loss > 0 && e.paid > e.refund {
		return e.finish(ctx, tx, "review", "usage exceeds revised entitlement")
	}
	return e.finish(ctx, tx, "granted", "refund reconciled")
}
func (m *MarketingService) Run(stop <-chan struct{}) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	var lastScheduleSweep time.Time
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			if err := m.sweep(ctx); err != nil {
				slog.Error("marketing recovery", "error", err)
			}
			if time.Since(lastScheduleSweep) >= 30*time.Second {
				if _, err := m.SweepTimedOpenSchedules(ctx, time.Now().UTC()); err != nil {
					slog.Warn("timed_open.schedule_sweep_failed", "error", err)
				}
				lastScheduleSweep = time.Now()
			}
			cancel()
		}
	}
}
func (m *MarketingService) sweep(ctx context.Context) error {
	if _, err := m.db.ExecContext(ctx, `UPDATE marketing_grants SET status='expired',budget=0 WHERE status='choice' AND choose_by<=now()`); err != nil {
		return err
	}
	// Operators can extend a previously expired pack and add new tokens.
	// Each sweep increases the cumulative expired count for that pack.
	if _, err := m.db.ExecContext(ctx, `WITH due AS (SELECT id,available FROM token_packs WHERE available>0 AND expires_at<=now() ORDER BY expires_at,created_at,id LIMIT 500 FOR UPDATE SKIP LOCKED),
 changed AS (UPDATE token_packs p SET expired=expired+p.available,available=0 FROM due WHERE p.id=due.id RETURNING p.id,p.expired,due.available)
 INSERT INTO token_ledger(pack_id,event,action,amount) SELECT id,'expiry-'||expired,'expire',available FROM changed`); err != nil {
		return err
	}
	rows, err := m.db.QueryContext(ctx, `SELECT order_id FROM marketing_order_events WHERE retry_at<=now() AND attempts<10 AND (reconcile OR (NOT frozen AND state IN ('ready','failed'))) ORDER BY retry_at,order_id LIMIT 100`)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	var ids []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		if err = m.process(ctx, id); err != nil {
			slog.Error("marketing grant failed", "order", id, "error", err)
			if _, err = m.db.ExecContext(ctx, `UPDATE marketing_order_events SET state='failed',attempts=attempts+1,retry_at=now()+interval '5 seconds'*power(2,attempts),detail='grant or reconciliation failed' WHERE order_id=$1 AND (state IN ('ready','failed') OR reconcile)`, id); err != nil {
				return err
			}
		}
	}
	return m.replay(ctx)
}
