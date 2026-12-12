package auth

// The embedded Bloom filter (common_passwords.bloom, ~1M entries) is rebuilt with:
//
//	scripts/update-common-passwords.sh        (downloads SecLists, then runs go generate)
//
// or, with a list you already have: WEBKIT_PASSWORD_LIST=/path/list.txt go generate ./go/internal/core/auth
//
//go:generate sh scripts/generate-bloom.sh
