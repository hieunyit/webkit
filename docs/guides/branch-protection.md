# Branch protection cho `master`

Cấu hình nguồn: [`.github/branch-protection.json`](../../.github/branch-protection.json). Tệp này **chưa được áp dụng tự động**: chủ repo chạy lệnh dưới đây (cần quyền admin trên repo, plan GitHub hỗ trợ branch protection cho repo private).

## Quyết định mặc định (TST-Q1..Q3)

- 13 required check, tên đúng bằng `name:` của job trong `.github/workflows/ci.yml`: lint, actionlint, api-breaking, core-api-compat, rolling-upgrade, test-go, plugins, plugin-scaffold, test-web, test-contract, e2e-real, security-scan, contract-fuzz.
- Bắt buộc đi qua PR, 0 approval (`required_approving_review_count: 0`, không bật code-owner review vì CODEOWNERS chỉ có một người). `required_conversation_resolution: true`, không force-push, không xoá nhánh.
- `enforce_admins: false` giai đoạn đầu để chủ repo có đường thoát. Mỗi lần bypass ghi vào `docs/DECISIONS.md`. Đặt `true` khi có job gom `ci-gate` (TST-05).
- `strict: false` (không bắt rebase lên master mới nhất trước khi merge). Không bật linear history vì repo dùng merge commit.
- Không đặt `changesets`, `perf-smoke`, `build-image`, `dast` làm required (job có điều kiện hoặc chạy lâu).
- `api-breaking` và `core-api-compat` chỉ chạy trên `pull_request`; trên push vào master chúng ở trạng thái skipped, điều đó chấp nhận được vì cổng nằm ở PR.

## Áp dụng

```bash
# 1. Kiểm tên check thật trên một run xanh gần đây (so với contexts trong JSON)
gh api repos/hieunyit/webkit/commits/<sha>/check-runs --jq '.check_runs[].name' | sort
jq -r '.required_status_checks.contexts[]' .github/branch-protection.json | sort

# 2. Áp dụng
gh api -X PUT repos/hieunyit/webkit/branches/master/protection --input .github/branch-protection.json

# 3. Kiểm khớp cấu hình đang chạy (trường GET có thêm url/enabled, so sánh phần cốt lõi)
gh api repos/hieunyit/webkit/branches/master/protection \
  --jq '{contexts: .required_status_checks.contexts, enforce_admins: .enforce_admins.enabled,
         approvals: .required_pull_request_reviews.required_approving_review_count,
         force_push: .allow_force_pushes.enabled}'
```

Nếu API trả 403 "Upgrade to GitHub Pro": không có cưỡng chế phía server, chỉ giảm thiểu (xem TST-05).

## Khôi phục (rollback)

```bash
# Gỡ toàn bộ protection (tức thì, không đụng dữ liệu)
gh api -X DELETE repos/hieunyit/webkit/branches/master/protection

# Chỉ gỡ một check bị treo ở trạng thái "Expected" (job đổi tên): sửa contexts trong JSON rồi PUT lại,
# hoặc tạm xoá riêng phần status checks:
gh api -X DELETE repos/hieunyit/webkit/branches/master/protection/required_status_checks
```

## Quy ước khi đổi tên job

Đổi `name:` của một job nằm trong danh sách trên phải kèm cập nhật `.github/branch-protection.json` trong cùng PR, và chủ repo áp dụng lại (bước 2). Nếu không, check cũ treo ở "Expected" và khoá mọi PR.

## `concurrency`

`cancel-in-progress` của `ci.yml` chỉ bật cho `pull_request`; run trên push vào master không bị huỷ bởi push kế tiếp, nên mỗi commit master có đủ trạng thái check.
