-- 用户订阅无限期旁路标记表迁移
-- 设计目标：遵循迁移 256/268/269 的旁路表规范，不修改存量主表结构、不触发 ent 代码重新生成。
-- 存在记录代表该订阅为无限期（同时主表 user_subscriptions.expires_at 写入远期锚点 9999-12-31 23:59:59+00 以兼容 FEFO 排序与活跃查询）。

CREATE TABLE IF NOT EXISTS user_subscription_unlimited (
    subscription_id BIGINT PRIMARY KEY REFERENCES user_subscriptions(id) ON DELETE CASCADE,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

COMMENT ON TABLE user_subscription_unlimited IS '用户订阅无限期标记旁路表（1:1 对应 user_subscriptions）';
