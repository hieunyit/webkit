#!/usr/bin/env bash
# Re-vendors the self-hosted Redoc bundle served at /api/docs (go/internal/core/system/docsui).
# Pinned version + sha256 of the unpacked bundles/redoc.standalone.js; bump both together and update
# redocVersion in go/internal/core/system/docs.go. Usage: tools/vendor-redoc.sh
set -euo pipefail
VERSION=3.2.0
SHA256=c82174cbccc3a141f8d8fc7722dbb9e73cc70716b46ba3c897bc4bce06ece1b6
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
DST="$ROOT/go/internal/core/system/docsui"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
(cd "$TMP" && npm pack "redoc@$VERSION" --silent >/dev/null && tar xzf "redoc-$VERSION.tgz")
echo "$SHA256  $TMP/package/bundles/redoc.standalone.js" | sha256sum -c -
rm -f "$DST"/redoc-*.standalone.js.gz
gzip -9 -n -c "$TMP/package/bundles/redoc.standalone.js" >"$DST/redoc-$VERSION.standalone.js.gz"
cp "$TMP/package/LICENSE" "$DST/LICENSE.redoc"
echo "vendored redoc $VERSION into $DST"
