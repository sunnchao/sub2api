-- 订阅模板、直绑订阅套餐、用户订阅实例 多分组旁路关联表迁移
-- 设计目标：遵循迁移 254/256 的旁路表规范，不向存量主表追加列、不触发 ent 代码重新生成。
-- 主表 group_id 字段保留作为兼容主分组（恒等于 sort_order 最小的第一个绑定分组）。

-- 1. 订阅模板 -> 多分组关联表
CREATE TABLE IF NOT EXISTS subscription_template_groups (
    template_id BIGINT NOT NULL REFERENCES subscription_templates(id) ON DELETE CASCADE,
    group_id    BIGINT NOT NULL REFERENCES groups(id),
    sort_order  INT NOT NULL DEFAULT 0,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (template_id, group_id)
);

CREATE INDEX IF NOT EXISTS idx_subscription_template_groups_tpl_sort
    ON subscription_template_groups (template_id, sort_order ASC, group_id ASC);

CREATE INDEX IF NOT EXISTS idx_subscription_template_groups_group_id
    ON subscription_template_groups (group_id);

INSERT INTO subscription_template_groups (template_id, group_id, sort_order, created_at)
SELECT id, group_id, 0, created_at
FROM subscription_templates
WHERE group_id > 0
ON CONFLICT (template_id, group_id) DO NOTHING;

COMMENT ON TABLE subscription_template_groups IS '订阅模板多分组关联表，sort_order 最小项同步回 subscription_templates.group_id';

-- 2. 订阅套餐 -> 多分组关联表（无模板直绑套餐使用；绑定模板的套餐以模板分组为唯一权威来源）
CREATE TABLE IF NOT EXISTS subscription_plan_groups (
    plan_id    BIGINT NOT NULL REFERENCES subscription_plans(id) ON DELETE CASCADE,
    group_id   BIGINT NOT NULL REFERENCES groups(id),
    sort_order INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (plan_id, group_id)
);

CREATE INDEX IF NOT EXISTS idx_subscription_plan_groups_plan_sort
    ON subscription_plan_groups (plan_id, sort_order ASC, group_id ASC);

CREATE INDEX IF NOT EXISTS idx_subscription_plan_groups_group_id
    ON subscription_plan_groups (group_id);

INSERT INTO subscription_plan_groups (plan_id, group_id, sort_order, created_at)
SELECT id, group_id, 0, created_at
FROM subscription_plans
WHERE group_id > 0
ON CONFLICT (plan_id, group_id) DO NOTHING;

COMMENT ON TABLE subscription_plan_groups IS '无模板直绑订阅套餐的多分组关联表，sort_order 最小项同步回 subscription_plans.group_id';

-- 3. 用户订阅实例 -> 多分组快照关联表（签发时固化，不受后续模板修改影响）
CREATE TABLE IF NOT EXISTS user_subscription_groups (
    subscription_id BIGINT NOT NULL REFERENCES user_subscriptions(id) ON DELETE CASCADE,
    group_id        BIGINT NOT NULL REFERENCES groups(id),
    sort_order      INT NOT NULL DEFAULT 0,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (subscription_id, group_id)
);

CREATE INDEX IF NOT EXISTS idx_user_subscription_groups_sub_sort
    ON user_subscription_groups (subscription_id, sort_order ASC, group_id ASC);

CREATE INDEX IF NOT EXISTS idx_user_subscription_groups_group_id
    ON user_subscription_groups (group_id);

INSERT INTO user_subscription_groups (subscription_id, group_id, sort_order, created_at)
SELECT id, group_id, 0, created_at
FROM user_subscriptions
WHERE group_id > 0
ON CONFLICT (subscription_id, group_id) DO NOTHING;

COMMENT ON TABLE user_subscription_groups IS '用户订阅实例多分组快照关联表（共享额度池单订阅），sort_order 最小项同步回 user_subscriptions.group_id';
