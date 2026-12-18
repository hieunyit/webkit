#!/usr/bin/env bash
# PR-15B: write cost of the B1 candidates on the bench database $1, 3 interleaved rounds.
#   write_impact_words.sh <db> pre    before migration 202612281300; needs users_fold_trgm_gin / users_fold_fts_gin built by the
#                                     candidate benchmark: modes baseline (no candidate), trgm, fts
#   write_impact_words.sh <db> post   after the migration: modes words (word tables + triggers), nowords (triggers disabled)
set -euo pipefail
DB=${1:?bench database}; PHASE=${2:?pre|post}
P="docker exec -i webkit-db-1 psql -X -q -U webkit -d $DB"
for r in 1 2 3; do
  echo "round $r:"
  if [ "$PHASE" = pre ]; then modes="baseline trgm fts"; else modes="words nowords"; fi
  for m in $modes; do
    case $m in
      baseline) pre="DROP INDEX core.users_fold_trgm_gin; DROP INDEX core.users_fold_fts_gin" ;;
      trgm)     pre="DROP INDEX core.users_fold_fts_gin" ;;
      fts)      pre="DROP INDEX core.users_fold_trgm_gin" ;;
      words)    pre="DROP INDEX IF EXISTS core.users_fold_trgm_gin; DROP INDEX IF EXISTS core.users_fold_fts_gin" ;;
      nowords)  pre="DROP INDEX IF EXISTS core.users_fold_trgm_gin; DROP INDEX IF EXISTS core.users_fold_fts_gin; ALTER TABLE core.users DISABLE TRIGGER user_name_words_ins; ALTER TABLE core.users DISABLE TRIGGER user_name_words_upd" ;;
    esac
    $P -v mode="'$m'" -v prelude="'$pre'" < "$(dirname "$0")/write_impact_words.sql" 2>&1 | grep NOTICE || true
  done
done
