-- 订阅套餐展示分组（充值订阅页二级 Tab 分类）及多对多绑定旁路表迁移
-- 设计目标：遵循迁移 256/268 的旁路表规范，不向 subscription_plans 追加列、不触发 ent 代码重新生成。

-- 1. 订阅套餐展示分组字典表（与底层计费渠道 groups 完全解耦）
CREATE TABLE IF NOT EXISTS subscription_plan_display_groups (
    id         BIGSERIAL PRIMARY KEY,
    name       VARCHAR(64) NOT NULL,
    sort_order INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_subscription_plan_display_groups_name_lower
    ON subscription_plan_display_groups (LOWER(name));

CREATE INDEX IF NOT EXISTS idx_subscription_plan_display_groups_sort
    ON subscription_plan_display_groups (sort_order ASC, id ASC);

COMMENT ON TABLE subscription_plan_display_groups IS '订阅套餐展示分组字典表（用于充值订阅页二级 Tab 分类，与底层计费渠道 groups 解耦）';

-- 2. 订阅套餐 -> 展示分组 多对多绑定旁路表（支持 0/1/N 归属）
CREATE TABLE IF NOT EXISTS subscription_plan_display_group_bindings (
    plan_id          BIGINT NOT NULL REFERENCES subscription_plans(id) ON DELETE CASCADE,
    display_group_id BIGINT NOT NULL REFERENCES subscription_plan_display_groups(id) ON DELETE CASCADE,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (plan_id, display_group_id)
);

CREATE INDEX IF NOT EXISTS idx_subscription_plan_display_group_bindings_group_id
    ON subscription_plan_display_group_bindings (display_group_id);

COMMENT ON TABLE subscription_plan_display_group_bindings IS '订阅套餐与展示分组的多对多绑定旁路表（一个套餐可归属多个前台 Tab）';
