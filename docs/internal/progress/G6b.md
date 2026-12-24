# G6b - hieu nang phan loi
Chi tiet + bang truoc/sau: docs/PERF.md muc "G6b". DB: webkit_g6b (test), webkit_g6bperf (k6).
- app.go: db.ConnectWithOptions{MaxConns, StatementTimeout} + pagination.SetMaxPageSize(limits.page_size_max) trong Start; test go/webkit/perf_wiring_test.go.
- Authz memo theo request: go/module/memo.go (RequestMemo), tao moi trong auth.Middleware; rbac/service.go memo Check/ScopeFilter/HasAnyScopePermission (khoa gom actor+token), Reset trong withTx. Test rbac/memo_g6b_test.go (thu hoi binding -> request ke tiep thay ngay).
- Xac thuc token: TokenByHash JOIN users (status, super, name, email); bo UserStatus; audit dung WithActorInfo (khong GetUserRef). Sua queries/tokens.sql + sqlc generate.
- settings: cache GetSettingValue TTL 5 s (core/settings/cache.go), xoa sau PATCH; instance khac hoi tu <= 5 s (khong Redis).
- Login 12 -> 8 (lanh 10) truy van (bo SessionGet sau insert); POST /resources 11 -> 9. Deu <= 10 ke ca BEGIN/COMMIT.
- iam users role_id: IN (UNION subjects) thay EXISTS: 511 -> 12 ms API. Audit include_total giu dem chinh xac (spec: opt-in, "ton chi phi"), ~90-175 ms.
- Bearer undefined: khong tai hien treo 30 s; 401 sau 2 ms, 9300 RPS (k6 kich ban badtoken moi). Test core/auth/perf_g6b_test.go.
- k6: resources 551 -> 682 RPS, scoped 446 -> 684 RPS (p95 40 -> 22 ms); login/users/write khong doi dang ke.
- File ngoai vung: tools/perf/{k6.js,run.sh} (them kich ban badtoken).
- Ton dong: test iam/rbac/settings co vai test fail do contract (G4 dang sua schema; khong lien quan thay doi cua toi, da kiem voi cache tat).
