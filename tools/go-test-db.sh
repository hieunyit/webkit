#!/usr/bin/env bash
# `go test -exec tools/go-test-db.sh`: runs each test binary on its own new, empty database, so packages that share
# PostgreSQL can run in parallel (go test -p N). The database is dropped afterwards, unless the tests failed.
#   WEBKIT_TEST_DB  URL of any database of the server; the user must be allowed to create databases (CI: superuser).
#   Needs psql. Without WEBKIT_TEST_DB the binary runs as is (the tests that need a database skip).
set -uo pipefail
if [ -z "${WEBKIT_TEST_DB:-}" ]; then exec "$@"; fi
db="wkt_$(head -c 6 /dev/urandom | od -An -tx1 | tr -d ' \n')"
admin=$(printf '%s' "$WEBKIT_TEST_DB" | sed -E 's#^([^?]*/)[^/?]*#\1postgres#')
own=$(printf '%s' "$WEBKIT_TEST_DB" | sed -E "s#^([^?]*/)[^/?]*#\1$db#")
psql "$admin" -qX -v ON_ERROR_STOP=1 -c "CREATE DATABASE $db" >/dev/null || exit 1
WEBKIT_TEST_DB=$own WEBKIT_TEST_DB_URL=$own "$@"
rc=$?
if [ $rc -eq 0 ]; then psql "$admin" -qX -c "DROP DATABASE IF EXISTS $db WITH (FORCE)" >/dev/null; else echo "kept database $db for inspection" >&2; fi
exit $rc
