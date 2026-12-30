-- Keep immutable order snapshots and separate token accounting from dollar balances.
ALTER TABLE usage_logs ADD COLUMN IF NOT EXISTS benefit_settled boolean NOT NULL DEFAULT false;
ALTER TABLE api_keys ADD COLUMN IF NOT EXISTS benefit_mode text NOT NULL DEFAULT 'auto'
    CHECK (benefit_mode IN ('auto','benefit_only'));
CREATE TABLE IF NOT EXISTS benefit_templates (
    id bigserial PRIMARY KEY, version integer NOT NULL DEFAULT 1, spec jsonb NOT NULL
);
CREATE TABLE IF NOT EXISTS marketing_campaigns (
    id bigserial PRIMARY KEY, version integer NOT NULL DEFAULT 1, spec jsonb NOT NULL,
    status text NOT NULL DEFAULT 'draft', published jsonb, published_version int
);
CREATE TABLE IF NOT EXISTS marketing_audit (
    id bigserial PRIMARY KEY, actor bigint NOT NULL, action text NOT NULL, target bigint NOT NULL,
    reason text NOT NULL, before_value jsonb, after_value jsonb, created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS marketing_first_payments (user_id bigint PRIMARY KEY, order_id bigint UNIQUE NOT NULL);
CREATE TABLE IF NOT EXISTS marketing_order_events (
    order_id bigint PRIMARY KEY, user_id bigint NOT NULL, snapshot jsonb NOT NULL,
    quote_cents bigint NOT NULL, paid_cents bigint NOT NULL DEFAULT 0, refund_cents bigint NOT NULL DEFAULT 0,
    paid_at timestamptz, is_first boolean NOT NULL DEFAULT false, state text NOT NULL DEFAULT 'pending',
    frozen boolean NOT NULL DEFAULT false, reconcile boolean NOT NULL DEFAULT false,
    attempts integer NOT NULL DEFAULT 0, retry_at timestamptz NOT NULL DEFAULT now(), detail text NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS marketing_event_queue ON marketing_order_events(retry_at,order_id)
    WHERE state IN ('ready','failed') OR reconcile;
CREATE INDEX IF NOT EXISTS marketing_user_orders ON marketing_order_events(user_id,order_id DESC);
CREATE TABLE IF NOT EXISTS marketing_grants (
    id bigserial PRIMARY KEY, order_id bigint UNIQUE NOT NULL REFERENCES marketing_order_events,
    user_id bigint NOT NULL, campaign_id bigint NOT NULL REFERENCES marketing_campaigns,
    version int NOT NULL, tier jsonb NOT NULL, mode text NOT NULL, status text NOT NULL,
    budget bigint NOT NULL CHECK (budget >= 0), choice int, choose_by timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(), loss bigint NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS marketing_grant_limits ON marketing_grants(campaign_id,created_at,user_id) INCLUDE (budget);
CREATE INDEX IF NOT EXISTS marketing_grant_choice ON marketing_grants(choose_by) WHERE status='choice';
CREATE INDEX IF NOT EXISTS marketing_user_grants ON marketing_grants(user_id,id DESC);
CREATE TABLE IF NOT EXISTS token_packs (
    id bigserial PRIMARY KEY, grant_id bigint NOT NULL REFERENCES marketing_grants, item int NOT NULL,
    user_id bigint NOT NULL, scope jsonb NOT NULL, total bigint NOT NULL, used bigint NOT NULL DEFAULT 0,
    held bigint NOT NULL DEFAULT 0, available bigint NOT NULL, revoked bigint NOT NULL DEFAULT 0,
    expired bigint NOT NULL DEFAULT 0, frozen boolean NOT NULL DEFAULT false,
    expires_at timestamptz NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(grant_id,item),
    CHECK (least(used,held,available,revoked,expired) >= 0 AND total = used+held+available+revoked+expired)
);
CREATE INDEX IF NOT EXISTS token_pack_fifo ON token_packs(user_id,expires_at,created_at,id) WHERE available > 0;
CREATE INDEX IF NOT EXISTS token_pack_expiry ON token_packs(expires_at) WHERE available > 0;
CREATE TABLE IF NOT EXISTS token_reservations (
    request_id text PRIMARY KEY, api_key_id bigint NOT NULL, user_id bigint NOT NULL, benefit_only boolean NOT NULL,
    group_id bigint NOT NULL, platform text NOT NULL, model text NOT NULL, fingerprint text NOT NULL,
    account_id bigint NOT NULL, requested_model text NOT NULL, input_limit bigint NOT NULL,
    bound bigint NOT NULL, reserved bigint NOT NULL CHECK(reserved>0), allocations jsonb NOT NULL,
    source text NOT NULL, subscription_id bigint, state text NOT NULL DEFAULT 'sent', command jsonb,
    consumed bigint NOT NULL DEFAULT 0, loss bigint NOT NULL DEFAULT 0,
    original_usd numeric(24,12) NOT NULL DEFAULT 0, saved_usd numeric(24,12) NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS token_reservation_replay ON token_reservations(updated_at) WHERE state IN ('sent','metered','review');
CREATE INDEX IF NOT EXISTS token_user_usage ON token_reservations(user_id,created_at DESC);
CREATE TABLE IF NOT EXISTS token_disabled_routes (
    group_id bigint, platform text, model text, reason text NOT NULL, request_id text NOT NULL UNIQUE,
    PRIMARY KEY(group_id,platform,model)
);
CREATE INDEX IF NOT EXISTS token_pack_user_history ON token_packs(user_id,expires_at,id);
CREATE TABLE IF NOT EXISTS token_ledger (
    id bigserial PRIMARY KEY, pack_id bigint NOT NULL REFERENCES token_packs, event text NOT NULL,
    action text NOT NULL, category text NOT NULL DEFAULT '', amount bigint NOT NULL, saved_usd numeric(24,12) NOT NULL DEFAULT 0,
    estimated_usd numeric(24,12), created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(pack_id,event,action,category)
);
CREATE INDEX IF NOT EXISTS token_ledger_pack ON token_ledger(pack_id,id DESC);
CREATE INDEX IF NOT EXISTS token_ledger_request ON token_ledger(event);

-- Serialize first completion, including old in-flight orders and below-threshold payments.
-- Registration is part of the existing compare-and-swap, never a second fulfillment.
CREATE OR REPLACE FUNCTION marketing_payment_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.order_type <> 'balance' OR NEW.status = OLD.status THEN RETURN NEW; END IF;
    IF NEW.status='COMPLETED' AND OLD.completed_at IS NULL AND NEW.pay_amount>0 AND NEW.paid_at IS NOT NULL
       AND NEW.payment_type <> 'balance' AND trim(NEW.payment_trade_no) <> '' AND trim(NEW.out_trade_no) <> '' THEN
        PERFORM id FROM users WHERE id=NEW.user_id FOR UPDATE;
        INSERT INTO marketing_first_payments VALUES (NEW.user_id,NEW.id) ON CONFLICT DO NOTHING;
        UPDATE marketing_order_events SET state='ready',paid_at=NEW.paid_at,paid_cents=round(NEW.pay_amount*100),
            is_first=EXISTS(SELECT FROM marketing_first_payments WHERE order_id=NEW.id), retry_at=now()
            WHERE order_id=NEW.id AND state='pending';
    ELSIF NEW.status='COMPLETED' AND OLD.completed_at IS NULL THEN
        UPDATE marketing_order_events SET state='review',frozen=true,detail='missing external payment evidence'
            WHERE order_id=NEW.id AND state='pending';
    ELSIF NEW.status IN ('REFUND_REQUESTED','REFUNDING','REFUND_PENDING','REFUND_FAILED') THEN
        UPDATE marketing_order_events SET frozen=true WHERE order_id=NEW.id;
    ELSIF NEW.status IN ('REFUNDED','PARTIALLY_REFUNDED') THEN
        UPDATE marketing_order_events SET frozen=true,reconcile=paid_at IS NOT NULL,attempts=0,retry_at=now(),
            refund_cents=CASE WHEN NEW.status='REFUNDED' OR abs(NEW.amount-NEW.refund_amount)<=0.01 THEN paid_cents ELSE
                least(paid_cents,round(NEW.pay_amount*100*NEW.refund_amount/nullif(NEW.amount,0))) END
            WHERE order_id=NEW.id;
    ELSIF NEW.status='COMPLETED' THEN
        UPDATE marketing_order_events SET frozen=(state='review') WHERE order_id=NEW.id AND refund_cents=0;
    END IF;
    RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS marketing_payment_change ON payment_orders;
CREATE TRIGGER marketing_payment_change AFTER UPDATE OF status ON payment_orders
    FOR EACH ROW EXECUTE FUNCTION marketing_payment_change();
INSERT INTO marketing_first_payments(user_id,order_id)
    SELECT DISTINCT ON (user_id) user_id,id FROM payment_orders
    WHERE order_type='balance' AND payment_type <> 'balance' AND pay_amount>0 AND paid_at IS NOT NULL
      AND completed_at IS NOT NULL AND trim(payment_trade_no) <> '' AND trim(out_trade_no) <> ''
    ORDER BY user_id,completed_at,id ON CONFLICT DO NOTHING;
