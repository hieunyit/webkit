# Đánh giá ngoài vòng 2 (sau K1/K2/K4/I4 và e2e thật), 2026-12-11. Cần xác minh.

Điểm do người đánh giá chấm:
- Mức dùng thực tế: 8,2
- Bảo mật: 8,3
- Phát triển và mở rộng: 8,4

## CI đỏ (snapshot lúc agent đang chạy)
- R2-1 eslint: biến `c` không dùng ở web/packages/webkit-app/src/k4.test.tsx:151.
- R2-2 knip: type export thừa `AdminArea` ở shell/adminAccess.ts:9.
- R2-3 vitest 3/173 fail: admin.g2.test.tsx, admin.g2b.test.tsx, i2c.test.tsx. Không tìm thấy nút "Thêm thao tác" và tab "Nhóm 4". Nghi do i18n bị ghi đè (K4.md:21).
- R2-4 web/e2e/real/app.spec.ts:114 còn `test.fail()` cho Export Users CSV, trong khi backend đã có csvlist.

## Lỗi nhỏ còn sót
- R2-5 jobs.concurrency: go/core/jobs/jobs.go:597 gọi `d.Config.Int("jobs.concurrency")` trên Section("jobs"), nên thực tế đọc key modules.jobs.jobs.concurrency.
- R2-6 SSO list YAML: go/core/sso/config.go:50-67 bỏ qua ClientAuth, AcceptAMR, AcceptACR. SSOProviderConfig chưa có IPRanges.
- R2-7 Users CSV > 5.000 dòng: csvlist.go:148-150 trả 400, nhưng web dataio/api.ts:123-126 chỉ bắt 413. Chưa đăng ký ExportKind core.users.
- R2-8 UserMenu.tsx:53-75 đổi theme/ngôn ngữ nhưng không gọi usePreferenceActions().
- R2-9 AppShell.tsx:291-295 thiếu timer cảnh báo sắp hết phiên.
- R2-10 AdminSecurityPage.tsx:14 mặc định mở tab audit, kể cả khi admin chỉ có group:manage/system:manage.

## Bảo mật còn mở
- R2-S1 (M3): handleLockUser và disableUserTx chỉ kiểm checkNotLastSuperAdmin, không kiểm callerSuper. Hậu quả: admin có user:manage khoá được super admin khi hệ thống có ≥2 super admin.
- R2-S2 (M6): rbac/handlers.go:790-811 cho phép user trong nhóm G có binding tạm tự PATCH binding đó thành expires_at=null. Lý do: kiểm tra tự sửa chỉ so subject_type == "user".
- R2-S3 (C1 lớp 2): POST/PATCH /roles chưa đòi requireElevated, và chưa thu hồi session của các user đang giữ role khi quyền admin thay đổi.
- R2-S4 (M4): scim.go:581-598 addMembers chưa kiểm scim_managed/anonymized_at. Nhóm có quyền nghiệp vụ không kết thúc bằng :manage (ví dụ :write, :delete) chưa bị lọc.
- R2-S5 guard.go:33-44 còn bypass:
  - reUpd đòi có AS trước alias, nên `UPDATE core.users u SET ...` lọt qua.
  - stripSQL xoá $$ trước khi xoá '...', nên `SELECT $$'$$; <SQL>; SELECT $$'$$;` bị xoá sạch trước khi quét.
- R2-S6 Frontend:
  - return_to và GlobalSearchModal.tsx:68-70 chưa chặn `/\` (`//`).
  - reauthResolver/privacyResolver chạy đồng thời thì ghi đè nhau (createApp.tsx:571-593).
  - ConfirmEmailPage tự POST trong useEffect (AuthFlowsPages.tsx:229-239).
  - ThemeContext.tsx:18-33 chưa kiểm hex bằng regex chặt.
- R2-S7 Backend/Infra:
  - Data race khi lazy-init; CSRF chỉ xoay 1 key (go/core/auth/component.go:37-74).
  - spaHandler chưa path.Clean (go/webkit/serve.go:164).
  - ILIKE ở rbac/dynamic.go và search/search.go chưa escape.
  - search.go dùng user:read/group:read thay vì quyền thật.
  - ci.yml chưa tách permissions theo job, chưa pin SHA cho action, chưa quét web/package-lock.json; job dast chỉ chạy trên refs/heads/main; ci.yml chưa có check:budget.
  - deploy/Dockerfile:39 đóng gói webkit.yaml dev vào image.
  - RunRetention không gọi fileStore().Delete().

## DX dài hạn (đợt L)
pagination.Codec trong Deps, ScopeProvider.BatchGet, PersonalDataProvider, Config.Section.Decode hỗ trợ key chỉ có trong env, README, pipeline publish.
