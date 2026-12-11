# G1c - sqlc cho notify/jobs/dataio/search/settings/privacy/system + inventory, quyen router

## sqlc (mau chep tu go/core/auth/sqlc.yaml)
- Co sqlc.yaml + queries/ + store/ cho: notify, jobs, dataio, search, settings, privacy (go/core/<c>/), va examples/inventory.
- inventory: sqlc.yaml o examples/inventory; schema = sqlc/prelude.sql (CREATE SCHEMA inventory/core + core.users de sqlc doc duoc FK) + migrations/.
  labels jsonb -> map[string]string; SQL dong cua danh sach (platform/query) nam o examples/inventory/dynamic.go.
- system: khong co sqlc (chi 1 cau doc core.goose_db_version, bang do goose tao, khong nam trong migrations) -> system/dynamic.go.
- Moi SQL tinh cua cac component tren di qua store; khong con SQL dong nao (notify/jobs/dataio list dung cau tinh voi tham so NULL/rong).
## Keyset
- dataio: imports, import rows (line), exports chuyen OFFSET -> keyset (pagination.KeysetParams/EncodeKeyset).
- notify, jobs list: bo cursor HMAC tu viet, dung pagination.KeysetParams/EncodeKeyset (cursor created_at+id).
## Quyen router
- inventory: GET /resources = Require(resource:read)+AnyScope(customer); POST /resources = Require(resource:write)+Scoped(createScope doc scope_id tu body).
  Bo check trung trong handler (Authz.Check/m.check, nhanh "khong co scope -> 403"); ScopeFilter trong handleList van thu hep theo scope.
- Them module.AnyScope(kind) (go/module/router.go) + xu ly trong go/webkit/router.go (ScopeFilter, 403 neu khong co scope nao).
- Xoa GET/POST /api/v1/resources khoi knownGaps (go/testkit/xpermission_test.go). Cac gap con lai trong vung (meta, privacy-notice, client-errors) la pre-login/Public, giu nguyen.
## Don dep
- Them httpx.RequireActor (go/platform/httpx/actor.go), thay 4 ban requireActor.
- Bo etag()/checkIfMatch() cuc bo (dataio, settings, search, notify, privacy) -> platform/etag.
- settings.ElevatedSession dung chung voi privacy (bo ban sao truy van sessions).
- Bo to_regclass/tableExists (jobs, privacy, search): bang luon co trong migrations core. Bo nhanh create/upsert trung nhau trong dataio.ValidateImport.
- Loi: bao qua apierr nhu cu; cac buoc tuy chon (privacy bundle/anonymize) ghi chu ro "best effort".
## Ghi chu
- Chua chay duoc staticcheck (cai dat bi chan) nen quet code chet bang go vet + doc tay.
