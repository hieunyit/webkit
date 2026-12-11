#!/bin/sh
# Downloads the SecLists top-1M list (MIT licence), rebuilds common_passwords.bloom and records the source hash.
set -eu
cd "$(dirname "$0")/.."
URL="https://raw.githubusercontent.com/danielmiessler/SecLists/master/Passwords/Common-Credentials/xato-net-10-million-passwords-1000000.txt"
TMP="$(mktemp -d)"; trap 'rm -rf "$TMP"' EXIT
curl -fsSL "$URL" -o "$TMP/list.txt"
WEBKIT_PASSWORD_LIST="$TMP/list.txt" go generate .
printf 'source: %s\nsha256: %s\nlines: %s\n' "$URL" "$(sha256sum "$TMP/list.txt" | cut -d' ' -f1)" "$(wc -l < "$TMP/list.txt")" > common_passwords.SOURCE
