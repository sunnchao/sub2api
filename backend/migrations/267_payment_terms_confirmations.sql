-- 充值购前服务条款确认记录旁路表
-- 设计目标：严格遵循零侵入旁路表模式，不向存量 users / payment_orders 表追加列、
-- 不触发 ent 代码重新生成，最大化降低后续同步上游仓库时的合并冲突。

CREATE TABLE IF NOT EXISTS user_payment_terms_confirmations (
    id           BIGSERIAL PRIMARY KEY,
    user_id      BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    confirmed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    client_ip    VARCHAR(64) NOT NULL DEFAULT '',
    user_agent   VARCHAR(512) NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_user_payment_terms_confirmations_user_id
    ON user_payment_terms_confirmations (user_id);

COMMENT ON TABLE user_payment_terms_confirmations IS '用户购前充值服务条款确认存证旁路表（每用户保留首次确认记录）';
