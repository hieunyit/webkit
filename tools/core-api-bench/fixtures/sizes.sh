# Dataset sizes of plan v2 §8.2 (sourced by runner/run.sh). Plugin records are inventory.resources rows. jobs is not in
# §8.2: it is sized at users (Small/Standard) so stats_jobs has a realistic table to aggregate.
# shellcheck shell=bash
case "$1" in
  small)    USERS=5000;   NGROUPS=500;   MEMBERSHIPS=20000;   RESOURCES=50000;   AUDIT_ROWS=100000;   AUDIT_MONTHS=3;  JOBS=5000 ;;
  standard) USERS=50000;  NGROUPS=5000;  MEMBERSHIPS=200000;  RESOURCES=500000;  AUDIT_ROWS=1000000;  AUDIT_MONTHS=12; JOBS=50000 ;;
  large)    USERS=500000; NGROUPS=50000; MEMBERSHIPS=2000000; RESOURCES=5000000; AUDIT_ROWS=10000000; AUDIT_MONTHS=24; JOBS=500000 ;;
  largelite) USERS=500000; NGROUPS=50000; MEMBERSHIPS=200000; RESOURCES=50000; AUDIT_ROWS=10000000; AUDIT_MONTHS=24; JOBS=50000 ;; # PR-15B: Large users/groups/audit, small memberships/resources/jobs (seeds faster)
  *) echo "size must be small, standard or large" >&2; return 2 ;;
esac
