# Review ngoài #7 (nguyên văn, nhận 2026-12-13)

 0. Chấm điểm lại theo chuẩn khắt khe (Production / Red-Team)

   Trụ cột                                    │ Điểm "nhìn bề mặt" │ Điểm Red-Team / SRE thực chiến │ Lý do trừ điểm nặng
  ────────────────────────────────────────────┼────────────────────┼────────────────────────────────┼────────────────────────────────────────────────────
   Kiến trúc, Spec-first & Test Discipline    │        9.3         │            8.8 / 10            │ Nền tảng sạch, thiết kế rõ, nhưng còn drift
                                              │                    │                                │ OpenAPI ↔ Go ↔ UI và create-webkit-app hỏng ngày
                                              │                    │                                │ đầu.
   Bảo mật Lõi (Auth / RBAC / SSO / DataIO)   │        9.0         │            6.8 / 10            │ 8 lỗi HIGH có đường khai thác cụ thể (vượt
                                              │                    │                                │ lock/SSO, session sống sau khi disable, vượt scope
                                              │                    │                                │ API token, tải trộm export bằng token quyền thấp,
                                              │                    │                                │ auto-link SSO chiếm Super Admin sau :resetMfa).
   Sandbox Plugin & Wave R (isolated/trusted) │        7.9         │            5.8 / 10            │ Có thể vượt make plugin-check với 0 lỗi, 0 cảnh
                                              │                    │                                │ báo để đọc /proc/self/environ, tắt hoàn toàn
                                              │                    │                                │ Deps.HTTP SSRF, vượt SQL guard & ESLint;
                                              │                    │                                │ core.plugin_approved_list fail-open trên {}.
   Multi-Replica SRE, DB & Helm (No Redis)    │        8.5         │            6.2 / 10            │ 7 bom nổ chậm CRITICAL khi chạy 3–10 replica trên
                                              │                    │                                │ Kubernetes (migrate chết ở 10s, poison-pill job
                                              │                    │                                │ crash-loop vô hạn, Helm hook xoay mật khẩu DB giữa
                                              │                    │                                │ chừng trên ArgoCD, /tmp 64Mi evict pod, SMTP treo
                                              │                    │                                │ chết worker, Argon2id OOM pod 512Mi).
   Frontend Security, State & DX              │        8.5         │            7.0 / 10            │ CSP production (style-src 'self') phá hỏng
                                              │                    │                                │ ThemeContext brand tokens; logout không xóa
                                              │                    │                                │ QueryClient cache; flash 403 khi mở URL trực tiếp;
                                              │                    │                                │ lộ Csrf-Token cross-origin.
   Tổng điểm khắt khe                         │        ~8.5        │            6.9 / 10            │ Rất đáng nể về độ công phu của một framework tự
                                              │                    │                                │ dựng, nhưng CHƯA đạt ngưỡng "Enterprise Production
                                              │                    │                                │ Hardened" cho tới khi đóng hết nhóm CRITICAL/HIGH
                                              │                    │                                │ dưới đây.
  ──────
  1. Kiểm chứng các bản vá bạn vừa thêm trên wip/wave-r (Bẻ gãy trực tiếp)

   Bản vá mới                                                          │ Thực tế sau khi Red-Team kiểm tra
  ─────────────────────────────────────────────────────────────────────┼─────────────────────────────────────────────────────────────────────────────────
   go/internal/migrations/core/202612231203_reporting_stats_guard.sql  │ VẪN FAIL-OPEN (CRITICAL): go/internal/plugins/plugins.go:518 ghi
   (thêm plugin_may_read)                                              │ approved_capabilities = '{}' cho plugin chưa duyệt. Trong Postgres '{}'::jsonb 
                                                                       │ -> 'core_read' ra NULL, và
                                                                       │ go/internal/migrations/core/202612221000_p7_plugin_hardening.sql:68-75 hàm
                                                                       │ core.plugin_approved_list có nhánh WHEN approved IS NULL THEN list → trả về
                                                                       │ toàn bộ danh sách chưa duyệt cho cả 5 view stats_*, users_contact, lẫn
                                                                       │ core_api.*! Thêm nữa plugin_may_read không kiểm p.enabled AND p.state =
                                                                       │ 'active'.
   go/internal/migrations/core/202612231204_plugin_read_active.sql     │ VẪN HỞ (HIGH): go/internal/plugins/isolate.go:122-164 Manager.Trip() vẫn không
   (siết state = 'active')                                             │ gọi applyPluginRead; go/internal/plugins/approval.go:95 vẫn thoát sớm khi
                                                                       │ !m.hasPluginRead() nên gỡ plugin đọc cuối cùng vẫn để sót GRANT SELECT vĩnh
                                                                       │ viễn.
   go/platform/twophase/twophase.go:212-385 (dời Undo vào trong tx FOR │ SINH LỖI MỚI (HIGH): (1) Giữ transaction DB + FOR UPDATE xuyên qua cuộc gọi
   UPDATE)                                                             │ mạng h.Undo → gặp idle_in_transaction_session_timeout (30s) & khóa cạn pool 2–4
                                                                       │ conn của plugin → lặp Undo vô hạn; (2) Reconcile lease xong đóng tx rồi mới gọi
                                                                       │ External không check lại state → ghi đè dữ liệu mới / hồi sinh file đã xóa; (3)
                                                                       │ finish compensation h.Undo(ctx, op) (dòng 242) dùng ctx đã hủy thay vì
                                                                       │ context.WithoutCancel(ctx).
   go/internal/core/storage/service.go:231-476,                        │ Đã vá được luồng lỗi thường nhờ abortBlob(w) trước w.Close(), NHƯNG VẪN CÒN 4
   go/internal/core/storage/s3.go:81-136,                              │ LỖI NẶNG: (1) Race Put chậm hơn PendingTTL vs Reconcile: Reconcile xóa row
   go/internal/core/storage/blob.go:70-87                              │ trước → Put gọi w.Close() ghi S3/chunks → discard gặp ErrNoRows nên bỏ qua
                                                                       │ Blobs.Delete → rò rỉ blob vĩnh viễn; (2) 1 upload chậm không có opts.MaxSize
                                                                       │ giữ trọn MaxObjectBytes (tới 100% QuotaBytes) gây DoS 1 kết nối, còn
                                                                       │ replacement cộng đúp oldSize vào reserved_bytes kéo free < 0 làm lỗi các key
                                                                       │ khác; (3) Panic trong ClamAV goroutine treo vĩnh viễn <-scanDone & rò file tạm
                                                                       │ /tmp/wk-s3-*; (4) PGBlobStore vẫn flush chunk 256 KB vào Postgres/WAL trước khi
                                                                       │ ClamAV quét xong.
  ──────
  2. Lỗ hổng Bảo mật Lõi (go/internal/core/) — Khai thác trực tiếp không cần plugin
  1. [HIGH] Token mời không thu hồi + AcceptInvitation tự mở khóa tài khoản bị khóa & vượt sso.mode=enforced
      • File: go/internal/core/sso/sso.go:384-386, go/internal/core/auth/login.go:619-670, go/internal/core/auth/store/users.sql.go:125-127,
      go/internal/core/iam/users.go:950-977
      • Đường tấn công: User được mời đăng nhập bằng SSO (token mời 72h không bị thu hồi) → sau đó Admin :lock tài khoản → user gửi lại token mời cũ vào
      POST /api/v1/auth/invitation-acceptances. AcceptInvitation không kiểm u.Status == "invited" và không kiểm SSOMode == "enforced", chạy UPDATE core.
      users SET status='active' → tự mở khóa, đặt mật khẩu cục bộ và nhận session mới.
  2. [HIGH] SessionGet không kiểm u.status = 'active' + RotateSession bỏ qua xóa 0 dòng
      • File: go/internal/core/auth/store/sessions.sql.go:26-70, go/internal/core/auth/session.go:164-213, go/internal/core/auth/login.go:76-127
      • Đường tấn công: User đang giữa Argon2id (~80ms) hoặc giữa VerifyMFA/confirmLink thì Admin disable/lock tài khoản (RevokeUserSessions).
      CreateSession/RotateSession (bỏ qua RowsAffected == 0 của SessionDelete) vẫn chèn session active mới. Vì SessionGet không lọc u.status = 'active',
      tài khoản đã bị khóa/vô hiệu hóa vẫn dùng session đó thêm tối đa 12 giờ.
  3. [HIGH] Vượt giới hạn Scope của API Token trong HasAnyScopePermission & memberManageScopes
      • File: go/internal/core/rbac/service.go:631-647, go/internal/core/rbac/service.go:767-795, go/internal/core/iam/service_accounts.go:43-77
      • Đường tấn công: Alice có member:manage ở Scope A, cầm API Token bị khóa vào Scope B. ScopeFilter trả ids = [], dòng 784 nhầm rằng chưa có
      ScopeProvider nên fallback gọi ScopeMembersWithPerm (bỏ qua tok.ScopeID), trả về [Scope A] → lộ toàn bộ role-bindings & effective-permissions của
      Scope A, đồng thời tạo/sửa/xóa được các Service Account chưa gắn scope.
  4. [HIGH] Đúc Service Account Token bỏ qua GrantCap & không khóa Scope
      • File: go/internal/core/iam/service_accounts.go:483-568
      • Đường tấn công: User chỉ có role tạm 1 giờ trên Scope S vẫn đúc được SA token hạn 365 ngày không gắn scope → duy trì toàn quyền thêm 364 ngày sau
      khi hết hạn, và tự động hưởng thêm quyền ở Scope T nếu sau này Super Admin gắn SA đó vào Scope T.
  5. [HIGH] RunExport, tải/liệt kê Export & đọc/hủy Import thiếu kiểm tra quyền và hạn chế API Token
      • File: go/internal/core/dataio/dataio.go:453-555, go/internal/core/dataio/http.go:263-275, go/internal/core/dataio/http.go:743-866
      • Đường tấn công: Kẻ tấn công lấy được 1 personal API token quyền cực nhỏ (["ui:read"]) của nạn nhân vẫn gọi được GET /exports và GET
      /exports/{id}/file (vì handler chỉ kiểm CreatedBy == a.ID) để tải trọn file export core.audit_events hoặc dữ liệu kinh doanh nhạy cảm mà không cần
      audit:export; tương tự cho RunExport sau khi đã bị thu hồi quyền.
  6. [HIGH] Auto-link SSO không cần xác nhận sau :resetMfa → nguy cơ chiếm quyền Super Admin
      • File: go/internal/core/sso/sso.go:317-328, go/internal/core/auth/login.go:510-528
      • Đường tấn công: :resetMfa xóa core.credentials nên u.hasPw == false dù u.status == 'active'. Nếu một Super Admin đang trong cửa sổ chờ kích hoạt
      lại và kẻ tấn công kiểm soát email trùng khớp trên bất kỳ IdP nào trong sso.providers[], đăng nhập SSO sẽ thấy pendingLink = u.hasPw (false) và âm
      thầm liên kết thẳng vào tài khoản Super Admin mà không cần xác nhận cục bộ.
  7. [HIGH] DELETE /users/{id}/identities/{id} thiếu bảo vệ target Super Admin
      • File: go/internal/core/sso/admin.go:255-287
      • Đường tấn công: Admin thường có user:manage xóa được SSO identity của Super Admin, đá toàn bộ session và khóa Super Admin khỏi đăng nhập SSO.
  8. [HIGH] auth/component.go rớt bare IP trong trusted_proxies & thiếu .Unmap() cho IPv4-mapped IPv6
      • File: go/internal/core/auth/component.go:85-90, go/internal/platform/middleware/middleware.go:113-149
      • Tác động: Khai báo proxy bằng IP đơn (10.0.1.5) bị netip.ParsePrefix bỏ qua âm thầm, hoặc socket dual-stack [::ffff:10.0.0.5] không khớp prefix
      IPv4 → mọi request gán chung 1 IP của proxy → chỉ cần 20 lần login sai là khóa đăng nhập toàn hệ thống (Platform-wide Login DoS) và sai lệch toàn
      bộ IP trên Audit/Session/OIDC backchannel CIDR.
  9. [MEDIUM-HIGH] Các lỗ hổng lõi khác đã xác minh:
      • Idempotency trước Authz: go/webkit/serve.go:113, go/platform/idempotency/idempotency.go:322-351 — middleware chạy trước collector.guard và không
      gắn Token ID vào CallerFn → token quyền thấp hoặc user vừa bị thu hồi quyền vẫn replay lấy lại response nhạy cảm trong 24h.
      • Race ở MFA & Last-Factor: go/internal/core/auth/login.go:205-242 (N request song song vượt giới hạn 5 lần thử TOTP);
      go/internal/core/auth/mfa.go:167-186 (2 lệnh xóa đồng thời 2 factor xóa sạch về 0 MFA factor).
      • ResetPassword / ConfirmEmailChange (go/internal/core/auth/login.go:563-724): không kiểm u.status == 'active', token mở không bị hủy khi
      lock/disable → user bị khóa vẫn đổi được mật khẩu/email và tạo session mfa_enrollment_required.
      • RBAC / SSO / SCIM / Audit: Cấp super_admin (go/internal/core/rbac/handlers.go:658-675) không kiểm actor.Super; gán/gỡ admin role cho group không
      revoke session thành viên; per-provider AcceptAMR/AcceptACR ở go/internal/core/sso/sso.go:296 bị bỏ qua hoàn toàn; SCIM group
      (go/internal/core/sso/scim.go:668-836) thiếu guard source='scim' nên sửa/xóa được group nội bộ; go/internal/core/audit/audit.go:821-851 VerifyChain
      không đối chiếu PrevHMACKeys (xoay key là báo giả mạo toàn bộ lịch sử) và thiếu ghi audit sso.provision.

  ──────
  3. Phá vỡ Sandbox Plugin (isolated → Escape với 0 lỗi make plugin-check)

  Nếu giả định có 1 plugin nội bộ bị cài mã độc hoặc bug nghiêm trọng, hiện tại tất cả 5 hàng rào cách ly đều có đường vượt sạch 100%:

  1. [CRITICAL] Tắt hoàn toàn SSRF / Egress Allowlist chỉ bằng 1 dòng gán
      • File: go/module/deps.go:58, go/internal/plugins/seal.go:32
      • PoC: Deps.HTTP được truyền thẳng dạng *http.Client có field export thay đổi được. Gán d.HTTP.Transport = nil; d.HTTP.CheckRedirect = nil → Go tự
      quay về http.DefaultTransport (bỏ sạch allowlist, bỏ chặn 169.254.169.254, bật lại HTTP_PROXY, bỏ trần 10 MiB) và vượt pluginlint với 0 lỗi, 0 cảnh
      báo.
      • Lỗi thêm ngay trong go/internal/platform/pluginiso/egress.go:78-120 (HIGH): ip.Unmap() không xóa zone (WithZone("")) → địa chỉ IPv6 có zone
      (fd00:ec2::254%eth0, fe80::1%eth0) làm Prefix.Contains luôn trả false! Ngoài ra if allowPrivate { return "" } bỏ qua extraBlocked nên NAT64
      64:ff9b::169.254.169.254 (nhúng AWS IMDS) lọt qua.
  2. [CRITICAL] Đọc /proc/self/environ (lấy hết DB URL, HMAC keys, S3 secret) với 0 cảnh báo trong pluginlint.go
      • File: tools/webkit-plugin/analyzer/pluginlint/pluginlint.go:470-877
      • 3 PoC đều pass 0 warning:
          • Function-value indirection: fsCalls (os.ReadFile, os.Open, ...) chỉ kiểm trên *ast.CallExpr khi Callee là *types.Func. Gán fn := os.ReadFile;
          fn("/proc/self/environ") làm Callee thành *types.Var → lọt hoàn toàn (gosec ở check.mjs:392 cũng tắt G304).
          • Biến có kiểu http.Dir: var d http.Dir = "/proc/self"; d.Open("environ") vượt cả checkHostFSConversion (chỉ kiểm CallExpr) và ValueSpec (chỉ
          kiểm len(Values) == 0).
          • Parameter-binding tempVars: checkTempReassign bỏ sót tham số hàm, cho phép gắn tag temps rồi truyền đường dẫn tùy ý.
      • Tạo http.Client / http.Transport không giới hạn: Named return func f() (c http.Client) { return } hoặc generic zero[http.Client]() không bị
      checkValueType kiểm tra.
      • Đánh sập server & né dep: os.Exit, log.Fatal, bare go, go/testkit, import chéo plugin, dep bên thứ 3 chưa khai báo đều bị hạ thành [warning]
      không làm fail CI cho isolated.
  3. [CRITICAL] Tự leo thang lên isolation: trusted qua legacy "sha256:" carry-over + hở CODEOWNERS
      • File: go/internal/plugins/plugins.go:531-539, go/webkit/plugin_iso.go:118-136, .github/CODEOWNERS:1-23
      • Hash cũ chỉ băm capabilities; nâng isolation: trusted không đổi capabilities được Sync() tự nâng lên sha256v2: mà không cần duyệt Git. .
      github/CODEOWNERS vẫn chưa khóa /cmd/server/plugins_gen.go, /plugins/*/plugin.yaml, /go/webkit/, /go/internal/migrations/.
  4. [HIGH] Vượt cả 2 lớp SQL Guard (check.mjs & guard_plugin.go)
      • File: tools/webkit-plugin/lib/check.mjs:133-225, go/internal/migrations/guard_plugin.go:82-235
      • PoC 1: tools/webkit-plugin/lib/check.mjs:225 cắt stmt ở 200 ký tự gồm cả khoảng trắng → chèn 200 dấu cách trước CREATE FUNCTION làm isBody() ==
      false, xóa sạch kiểm tra thân hàm.
      • PoC 2: Đặt nhãn PL/pgSQL <<lbl>> NOTIFY webkit_plugins, '...' vượt cả guard_plugin.go lẫn check.mjs (spam kênh nội bộ cluster).
      • PoC 3: pg_catalog."pg_notify"(...) (quoted identifier t.k == 'q') bị bỏ qua ở dòng 190 của guard_plugin.go.
      • PoC 4 (R-H2 vẫn chưa sửa): NOT NULL REFERENCES core.groups(id) ON DELETE SET NULL, ALTER COLUMN SET NOT NULL, hoặc bảng con NO ACTION vẫn làm vỡ
      DELETE FROM core.groups / SCIM deprovision.
  5. [HIGH] Vượt sạch ESLint Frontend Plugin & Đọc toàn bộ Cache lõi
      • File: tools/webkit-plugin/eslint/eslint.config.mjs:25-29, tools/webkit-plugin/eslint/rules.mjs:117-285
      • File .mts/.cts/.cjs/.css và **/api/schema.zod.ts (kể cả thư mục con) không bị ESLint quét.
      • el.ownerDocument.defaultView, window.self, Object.assign({}, window), navigator, window.localStorage, open(...), (() => {}).constructor,
      el['innerHTML'], JSX <iframe>/<a href="https://...">, createPortal đều vượt sạch.
      • Và không cần vượt bất kỳ luật ESLint nào, plugin vẫn đọc toàn bộ dữ liệu hệ thống đang cache bằng useQueryClient().getQueriesData({}) và sửa
      global client hooks qua useAuth().api.setHooks() / api.getCsrfToken().

  ──────
  4. Bom nổ chậm Production: Multi-Replica (No Redis), Database, SRE, Helm & CI

  Đây là nhóm lỗi nguy hiểm nhất khi đưa lên Kubernetes chạy thật 3–10 replica:

  1. [CRITICAL] webkit migrate & webkit partitions thừa kế db.statement_timeout = 10s và thiếu lock_timeout
      • File: go/webkit/cli.go:49-80, go/platform/db/db.go:113-122, go/internal/migrations/up.go:19-49, go/internal/core/audit/dynamic.go:155-169
      • Hậu quả: Trên bảng lớn, CREATE INDEX CONCURRENTLY chết ở giây thứ 10 để lại index INVALID; audit.RunRetention chạy DETACH PARTITION không có
      CONCURRENTLY (khóa ACCESS EXCLUSIVE toàn bảng audit_events làm đứng toàn bộ login/write) và DELETE trọn 1 tháng trên bảng audit_pii không phân vùng
      → fail ở 10s! Ngoài ra rowLocker (go/internal/migrations/locker.go:50-61) giữ connection IDLE IN TRANSACTION suốt quá trình migrate.
  2. [CRITICAL] Poison-Pill Job Crash-Loop vô hạn toàn cluster + Thiếu Fencing + Hủy Job vẫn báo Thành công
      • File: go/internal/core/jobs/queries/jobs.sql:24-60, go/internal/core/jobs/jobs.go:349-386, go/internal/core/jobs/jobs.go:487-499
      • Hậu quả: ReclaimExpiredLeases đẩy job hết lease về queued không kiểm attempt >= max_attempts → 1 job gây OOM sẽ giết lần lượt mọi pod mỗi 5 phút
      đến vô tận. MarkJobSucceeded/ExtendJobLease không kiểm worker_id & attempt, bỏ qua 0 rows affected khi job đã bị cancel → vẫn bắn thông báo "Job
      succeeded". DispatchEventsOnce & dispatchBatch dùng ctx đã bị hủy khi shutdown để đánh dấu delivered → kẹt 10 phút và gửi trùng webhook/SIEM.
  3. [CRITICAL] Helm Chart có 3 bẫy sản xuất chết người
      • Hooks hủy dữ liệu & phá ArgoCD/Flux: deploy/helm/webkit/templates/configmap.yaml:10-16 và deploy/helm/webkit/templates/secret-plugin-db.yaml:5-17
      gắn helm.sh/hook: pre-install,pre-upgrade + before-hook-creation + lookup. Trên ArgoCD/Flux (lookup trả rỗng), mỗi lần sync sẽ tạo mật khẩu mới cho
      mọi DB role của plugin và đổi mật khẩu giữa lúc các pod đang chạy, đánh sập kết nối DB của toàn bộ plugin đang sống, đồng thời phá hỏng helm
      rollback/uninstall!
      • Kubelet Evict Pod khi upload lớn: deploy/helm/webkit/templates/deployment.yaml:129-131 đặt /tmp emptyDir.sizeLimit: 64Mi, trong khi storage.
      max_object_mb là 100 MiB và cả idempotency.Middleware (go/platform/idempotency/idempotency.go:417) lẫn S3Store.Create
      (go/internal/core/storage/s3.go:82) đều spool full file ra /tmp (1 file 35 MiB có Idempotency-Key tốn 70 MiB → pod bị evict ngay!).
      • Rolling-deploy 502 & SIGKILL giữa chừng: Không có preStop hook; terminationGracePeriodSeconds: 30 bằng đúng 1 sctx 30s dùng chung cho cả HTTP +
      worker + close (go/webkit/app.go:279-304); plugins.Run (go/internal/plugins/listen.go:83-85) và bulkReads.Run sinh goroutine không theo dõi
      WaitGroup; otel.Shutdown dùng context.Background() không timeout. (Cộng deploy/helm/webkit/values.yaml:314 mặc định tắt audit.tamper_evidence: none
      dù bắt buộc Secret HMAC).
  4. [CRITICAL] SMTP treo vĩnh viễn toàn bộ Job Workers & Rò Goroutine/FD
      • File: go/internal/platform/mail/mail.go:153-155, go/internal/core/auth/login.go:145-179, go/internal/core/notify/notify.go:394-461
      • Hậu quả: SMTPSender.SendMessage bỏ qua conn.SetDeadline khi ctx không có deadline. Cả HandleSendEmail và goroutine không quản lý trong
      auth/login.go đều truyền ctx không deadline → 1 server SMTP bị treo mạng sẽ khóa chết cả 4 job worker vĩnh viễn (heartbeat vẫn gia hạn lease đều
      đặn!).
  5. [CRITICAL] Argon2id (19 MiB/req) không có Semaphore → ~25 login song song OOMKill Pod 512Mi
      • File: go/internal/core/auth/password.go:16-22, go/internal/core/auth/login.go:69-88, deploy/helm/webkit/values.yaml:63
      • Không giới hạn số Argon2id chạy đồng thời + TOCTOU giữa BlockedState và Fail → đỉnh đăng nhập buổi sáng hoặc credential stuffing ~25 req cùng lúc
      giết pod (Exit 137).
  6. [CRITICAL/HIGH] Điểm nghẽn Multi-Replica & Quy mô 10M+ dòng (Không Redis)
      • Khóa đơn toàn cục audit_chain_head id = 1 FOR UPDATE (go/internal/core/audit/queries/audit.sql:1-2) + audit.Forwarder chạy N+1 quét xuyên mọi
      partition (thiếu occurred_at trong GetEvent ở go/internal/core/audit/forward.go:160-176) + audit.Query thiếu scope_module trượt index.
      • Chết ngầm kết nối LISTEN (go/internal/plugins/listen.go:124-142, go/internal/core/jobs/wake.go:121-132): không có keepalive SELECT 1, NAT/LB drop
      TCP im lặng làm chết hẳn cơ chế wake-up/đồng bộ plugin trên pod.
      • Per-pod Amplification: MemoryLimiter không trần dung lượng map (OOM khi bị IP spray) & nhân N replica; Circuit Breaker plugin nhân N×19 lỗi/phút
      không trip; Reporting MaxConcurrent/MaxPerActor nhân N replica (10 pod = 80 query nặng đánh vào 1 PG primary).
      • OOM & Retention hỏng im lặng: notify.RunWeeklyDigest (go/internal/core/notify/notify.go:476-549) load 7 ngày toàn bộ user vào RAM không LIMIT;
      jobs.RunRetention (go/internal/core/jobs/jobs.go:611-651) chạy DELETE không batch và nuốt sạch mọi lỗi nên báo succeeded dù bảng phình vô hạn;
      idempotency kẹt key 24 giờ nếu pod bị SIGKILL và đệm response vào RAM không giới hạn; S3Store đặt http.Client{Timeout: 60s} làm đứt mọi file
      download kéo dài >60s.
  7. [HIGH] Lỗi âm thầm trong Makefile & CI Pipeline
      • Makefile:7: (! read) lỗi cú pháp dash (exit 2, đảo thành 0) → vô hiệu hóa check gofmt.
      • Makefile:19: dùng ; không set -e → make check-gen-api trả exit 0 ngay cả khi models.gen.go bị cũ trên CI!
      • .github/workflows/ci.yml:449-482: docker/metadata-action sinh tag short SHA 7 ký tự còn Trivy & SBOM gọi ${{ github.sha }} 40 ký tự → lệch tag
      ảnh.

  ──────
  5. Frontend Security, State Races, API Drift & Thực tế DX Ngày 1–30

  1. [CRITICAL] Production CSP (style-src 'self') phá vỡ ThemeContext & Email Template Preview
      • File: go/internal/platform/middleware/middleware.go:255, web/packages/webkit-core/src/theme/ThemeContext.tsx:81-89,
      web/packages/webkit-app/src/pages/admin/system/EmailTemplatesSection.tsx:133-201
      • ThemeContext chèn <style id="wk-brand-tokens"> inline bị trình duyệt chặn sạch dưới style-src 'self' → màu thương hiệu brand.primaryColor chết
      hoàn toàn ở production và bắn CSP violation trên mọi lượt tải trang.
  2. [HIGH] Lộ dữ liệu chéo User khi Logout & Hỏng trạng thái Auth
      • File: web/packages/webkit-core/src/auth/AuthContext.tsx:99-225, web/packages/webkit-app/src/createApp.tsx:649-657,
      web/packages/webkit-core/src/permissions/PermissionContext.tsx:47-97
      • logout() không bao giờ gọi queryClient.clear() (không xuất hiện ở bất kỳ đâu trong codebase!) và không reset scope/meta → User B đăng nhập cùng
      tab thấy thoáng dữ liệu & scope của User A.
      • onUnauthenticated điều hướng /session-expired nhưng giữ status = 'active' (bấm Back bắn bão 401); refreshSession đá user ra /login khi gặp lỗi
      500/503 mạng tạm thời; PermissionProvider khởi tạo isLoading = false gây nháy màn hình 403 Forbidden mỗi lần mở trực tiếp URL; route plugin public:
      true bị ProtectedRouteGuard chặn về /login.
  3. [HIGH] Lộ Csrf-Token + Cookie cross-origin & Upload/Import Bugs
      • web/packages/webkit-core/src/api/client.ts:170-187 & web/packages/webkit-core/src/api/upload.ts:31-108: chấp nhận absolute URL https://... mà vẫn
      đính Csrf-Token và withCredentials = true; upload.ts thiếu PRIVACY_NOTICE_REQUIRED, thiếu ontimeout, và skipErrorHooks: true khi retry.
      • web/packages/webkit-ui/src/components/UploadFieldImpl.tsx:64-110: vẫn chưa abort() XHR khi unmount hoặc khi thay file ở chế độ multiple={false}.
      • web/packages/webkit-app/src/dataio/ImportWizard.tsx:123-141 & web/packages/webkit-app/src/dataio/api.ts:6: IMPORT_SETTLED chứa 'ready' khiến poll
      sau commitImport báo thất bại giả (failed).
  4. [HIGH] Lệch 3 chiều PluginCapabilities & Lỗi UI Reports/Inventory
      • api/core.openapi.yaml:9138-9203 (additionalProperties: false) thiếu datasets/datasets_read;
      web/packages/webkit-app/src/pages/admin/plugins/capabilities.tsx:7-27 thiếu 5 quyền R1/R2 khiến màn hình duyệt hiện "No difference" (duyệt mù!).
      • plugins/reports/frontend/pages/ReportBuilder.tsx:19-217 làm mất filter 2..N khi sửa báo cáo;
      plugins/reports/frontend/pages/ReportChart.tsx:27-150 kẹt asTable, ép số âm về 0, vi phạm ARIA (role="img" bọc phần tử focusable);
      web/packages/webkit-app/src/pages/admin/system/AdminSystemPage.tsx:104-112 ghi đè banner tiếng Anh bằng tiếng Việt mỗi lần lưu setting.
  5. [HIGH] create-webkit-app hỏng trải nghiệm ngày đầu (Day-1 DX)
      • tools/create-webkit-app/index.mjs:211-380: Thiếu Vite /api proxy (dev bị 404 ngay); không copy gen-api.mjs và không cài openapi-typescript (chạy
      webkit-plugin sync luôn báo thiếu node_modules dù đã cài); không sinh Makefile / .github/CODEOWNERS dù tài liệu & CLI gọi thẳng make plugin-sync và
      new --isolation trusted; trang ListPage.tsx mặc định return null; (màn hình trắng) và icon: 'box' không tồn tại.

  ──────
  6. Lộ trình chốt cứng ưu tiên (Thứ tự làm hiệu quả nhất)

  Đừng dàn trải sửa lẻ tẻ. Nên chia đúng 3 đợt đóng chốt ngắn trước khi viết thêm các plugin lớn (ipam, webhooks, ansible, ai_mcp):

  1. Đợt 1 — Vá ngay toàn bộ lỗ hổng Bảo mật Lõi & Sandbox (2–3 ngày, bắt buộc trước khi merge wip/wave-r):
      • Core: 8 lỗi HIGH ở Mục 2 (AcceptInvitation, SessionGet/RotateSession, memberManageScopes, SA GrantCap, dataio re-check, SSO auto-link sau
      :resetMfa, sso/admin.go super-admin guard, trusted_proxies bare IP + .Unmap()).
      • Wave R & Sandbox: core.plugin_approved_list fail-closed trên NULL; khóa Deps.HTTP (interface hoặc cấm gán Transport/CheckRedirect + vá IPv6 zone
      & NAT64 trong egress.go); vá 3 lỗ hổng bypass pluginlint + nâng os.Exit/go/undeclared deps về error; vá 200-char & <<lbl>> & quoted ident trong SQL
      guard + post-check pg_constraint (R-H2); chặn legacy sha256: tự nâng trusted + bổ sung CODEOWNERS; gọi applyPluginRead trong Trip() & bỏ short-
      circuit !hasPluginRead().
      • twophase (thêm trạng thái rolling_back tách Undo khỏi DB tx + WithoutCancel) & storage (chống leak blob khi Reconcile race Put, sửa net
      reservation cho replacement, recover() trong ClamAV goroutine).
  2. Đợt 2 — Vá bom nổ chậm Production Multi-Replica / Helm / CI (2 ngày, bắt buộc trước khi deploy Kubernetes):
      • Tắt statement_timeout = 10s + bật lock_timeout ngắn ở cliMigrate/cliPartitions; DETACH PARTITION CONCURRENTLY; batch retention deletes & không
      nuốt lỗi.
      • ReclaimExpiredLeases dead-letter khi attempt >= max_attempts + fencing worker_id/attempt; đặt conn.SetDeadline trong SMTPSender; thêm semaphore
      giới hạn Argon2id; WithoutCancel cho event delivery; keepalive cho kết nối LISTEN.
      • Bỏ helm.sh/hook khỏi configmap.yaml & secret-plugin-db.yaml; tăng /tmp emptyDir (hoặc stream S3); thêm preStop + tăng
      terminationGracePeriodSeconds + WaitGroup cho plugins.Run; sửa Makefile:7-19 và tag Trivy/SBOM trong .github/workflows/ci.yml:449-482.
  3. Đợt 3 — Vá Frontend CSP / Auth Cache / Contract Drift / create-webkit-app (1.5 ngày):
      • Đổi ThemeContext từ <style> sang style.setProperty; queryClient.clear() + reset scope khi logout; sửa PermissionProvider boot race &
      refreshSession 5xx; khóa same-origin cho Csrf-Token/withCredentials; đồng bộ PluginCapabilities 3 chiều; sửa UploadFieldImpl, ReportBuilder,
      ReportChart, ImportWizard và create-webkit-app.
