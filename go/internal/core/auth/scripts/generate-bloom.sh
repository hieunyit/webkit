#!/bin/sh
# Builds common_passwords.bloom from $WEBKIT_PASSWORD_LIST (newline-separated, ~1M lines) plus common_passwords_extra.txt.
# Offline: it never downloads anything. Run from go/internal/core/auth (go generate does that).
set -eu
: "${WEBKIT_PASSWORD_LIST:?set WEBKIT_PASSWORD_LIST to a ~1M password list, or run scripts/update-common-passwords.sh}"
go run ./internal/genbloom -out common_passwords.bloom -n 1000000 "$WEBKIT_PASSWORD_LIST" common_passwords_extra.txt
