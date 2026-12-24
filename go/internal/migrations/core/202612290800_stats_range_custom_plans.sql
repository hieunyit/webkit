-- +goose Up
-- B8: the date-range aggregates of core_api plan their audit query for the range of each call. Since PR #159 the
-- pools no longer send plan_cache_mode=force_custom_plan, so a plpgsql statement may switch to its generic plan after
-- 5 calls in one session. For stats_logins_range that generic plan reads every audit event of the range through the
-- occurred_at index and filters the login actions (cost grows with all audit volume, not with logins): 2-3x slower
-- than the custom plan on the action index from a 5-day range up, measured in docs/PERF.md ("plan_cache_mode và
-- xác thực máy"). stats_audit_range keeps its access path but loses plan-time partition pruning (~10-15 %). Planning
-- costs under 2 % of either call, so both always plan with their arguments. Other core_api functions are keyed
-- lookups whose generic plans were measured faster and keep the server default.
ALTER FUNCTION core_api.stats_logins_range(date, date) SET plan_cache_mode = force_custom_plan;
ALTER FUNCTION core_api.stats_audit_range(date, date) SET plan_cache_mode = force_custom_plan;

-- +goose Down
ALTER FUNCTION core_api.stats_logins_range(date, date) RESET plan_cache_mode;
ALTER FUNCTION core_api.stats_audit_range(date, date) RESET plan_cache_mode;
