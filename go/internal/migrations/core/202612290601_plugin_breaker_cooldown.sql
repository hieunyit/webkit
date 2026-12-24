-- +goose Up
-- Plugin circuit breaker with automatic recovery (docs/DECISIONS.md "2026-12-23: cầu dao plugin tự phục hồi").
-- A trip now carries a cooldown deadline: tripped_until is when the plugin may return to service on its own (NULL on a
-- tripped row = no automatic recovery, an operator must :enable it - rows tripped by an older binary, a breaker that
-- exhausted its recoveries, or plugins.breaker.auto_recover=false). trip_streak counts consecutive trips and drives the
-- exponential backoff; recovered_at is when the last automatic recovery happened (a trip within
-- plugins.breaker.reset_after of it extends the streak, a later one starts over). Expand-only: nullable or defaulted
-- columns, no rewrite, older binaries ignore them.
ALTER TABLE core.plugins
  ADD COLUMN tripped_until timestamptz,
  ADD COLUMN trip_streak   integer NOT NULL DEFAULT 0,
  ADD COLUMN recovered_at  timestamptz;

-- +goose Down
ALTER TABLE core.plugins
  DROP COLUMN recovered_at,
  DROP COLUMN trip_streak,
  DROP COLUMN tripped_until;
