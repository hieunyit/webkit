# G1a - sqlc cho auth/sso/me + quyen router + reactivation link

## Mau sqlc (G1b/G1c chep theo): go/core/auth/sqlc.yaml
- engine postgresql; schema ../../migrations/core; queries queries; out store; package store; sql_package pgx/v5.
- gen.go: emit_pointers_for_null_types: true, emit_empty_slices: true.
- overrides: uuid -> github.com/google/uuid.UUID (nullable -> *uuid.UUID); ltree, citext -> string (citext nullable -> *string);
  timestamptz -> time.Time (nullable -> *time.Time).
- Sinh: docker run --rm -v "$PWD":/src -w /src/go/core/<comp> sqlc/sqlc:1.27.0 generate
## Meo (loi hay gap)
- Viet tham so dang `col = @name` CO KHOANG TRANG (`=@`, `>@`, `<@` bi parser Postgres coi la toan tu -> syntax error / mat tham so).
- Bieu thuc tra ve (`x IS NOT NULL`) can ep kieu `(...)::boolean AS ten`, neu khong sinh interface{}.
- Tham so tuy chon/NULL: `sqlc.narg('x')::bytea`; float: `@secs::float8`; NULLIF(@x::text,'') de nhan string thuong.
- :execrows thay cho ct.RowsAffected(). Service giu pool; `s.q()` = store.New(s.DB); trong tx dung store.New(tx) (dbq = store.DBTX).

## Ket qua
- auth (queries/{sessions,tokens,throttle,users,onetime,mfa}.sql), sso ({sso,admin,scim}.sql), me (me.sql): moi SQL tinh di qua <comp>/store.
- me/dynamic.go: chi con 2 truy van keyset (sessions, login-history) vi ORDER BY/seek sinh theo pagination.SortCol luc chay.
- sso: bo SQL dong cua SCIM filter (thay bang narg), gom parse phan trang vao scimPage (kep int32). Giu cac guard to_regclass (test chi ap migration mot phan).
- me: dung platform/etag thay etag/ifMatch tu viet; load() khong con nuot loi DB thanh 404.
- Xoa: pgxTx alias, errInvalidToken, `var _ = errors.New`, scimQ interface, dbq (nay = store.DBTX).
## Quyen router
- Cac route trong knownGaps thuoc vung (auth /sessions/current*, sso :confirmLink) giu Public: phien MFA/link do dang
  khong co Actor (middleware chi tao Actor cho phien active), handler doi dung state. Da ghi ly do o auth.Routes, sso.Routes, knownGaps.
- Route /meta, /privacy-notice, /client-errors va nhom iam/rbac/audit khong thuoc vung G1a nen khong dung vao.
## Reactivation
- Link kich hoat lai nay tro /reactivate/<token>: go/core/iam/users.go (handleResetMFA) va go/webkit/cli.go (reset-mfa) - sua nho ngoai vung.
- Link password reset thuong van la /reset.
