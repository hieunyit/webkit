# Branch protection cho `master`

Cấu hình nguồn: [`.github/branch-protection.json`](../../../.github/branch-protection.json). Tệp này **chưa được áp dụng tự động**: chủ repo chạy lệnh dưới đây (cần quyền admin trên repo).

## Quyết định mặc định

- Một required check duy nhất: `ci-gate`. Job này cần 15 job: lint, actionlint, api-breaking, core-api-compat, rolling-upgrade, test-go, plugins, plugin-scaffold, test-web, test-contract, e2e-real, security-scan, contract-fuzz, build-image (quét Trivy), dast (ZAP baseline). Logic ở `tools/ci/gate.sh`.
- Bắt buộc đi qua PR, 0 approval (`required_approving_review_count: 0`, không bật code-owner review vì CODEOWNERS chỉ có một người). `required_conversation_resolution: true`, không force-push, không xoá nhánh.
- `enforce_admins: false` giai đoạn đầu để chủ repo có đường thoát. Mỗi lần bypass ghi vào `docs/DECISIONS.md`. Đặt `true` là quyết định riêng của chủ repo, sau khi `ci-gate` đã chạy ổn.
- `strict: false` (không bắt rebase lên master mới nhất trước khi merge). Không bật linear history vì repo dùng merge commit.
- `changesets` và `perf-smoke` không nằm trong `ci-gate`. Trivy (`build-image`) và ZAP (`dast`) đỏ thì chặn merge. Khi registry báo `Data limit exceeded` hoặc 429, chạy lại job bị hỏng (`gh run rerun <run> --failed`). Image golang/postgres/redis của `ci.yml` được cache (`.github/actions/docker-images`; database chạy bằng `tools/ci/services.sh` thay cho `services:`); image của `docker build` và của workflow perf hằng đêm thì không, nên vẫn có thể gặp lỗi này.
- `ci-gate` đỏ khi một job cần thiết failure, cancelled hoặc skipped. Ngoại lệ duy nhất: `api-breaking` và `core-api-compat` (chỉ chạy trên `pull_request`) được skipped ở sự kiện khác.
- Chỉ áp dụng JSON này **sau khi** job `ci-gate` đã có trên master. PR đang mở cần một run CI mới (push hoặc đóng/mở lại) thì check `ci-gate` mới xuất hiện.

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

Nếu API trả 403 "Upgrade to GitHub Pro": không có cưỡng chế phía server; `ci-gate` khi đó chỉ là một check để nhìn trước khi merge.

## Khôi phục (rollback)

```bash
# Gỡ toàn bộ protection (tức thì, không đụng dữ liệu)
gh api -X DELETE repos/hieunyit/webkit/branches/master/protection

# Chỉ gỡ một check bị treo ở trạng thái "Expected" (job đổi tên): sửa contexts trong JSON rồi PUT lại,
# hoặc tạm xoá riêng phần status checks:
gh api -X DELETE repos/hieunyit/webkit/branches/master/protection/required_status_checks
```

## Quy ước khi thêm, đổi tên hoặc bỏ job

- Đổi `name:` của job (trừ `ci-gate`) không ảnh hưởng branch protection, vì required check chỉ là `ci-gate`.
- Thêm job hoặc đổi **khoá** job trong `ci.yml`: cập nhật `needs` của `ci-gate` (viết trên một dòng), hoặc thêm vào `NOT_REQUIRED` trong `tools/ci/gate_test.sh` nếu job cố ý không chặn merge. Job `actionlint` chạy `bash tools/ci/gate_test.sh` và đỏ nếu job không nằm trong danh sách nào.
- Job bắt buộc có `if:` chỉ được dùng điều kiện `github.event_name == 'pull_request'` và phải có trong `PR_ONLY` của `tools/ci/gate.sh`.
- Không đổi tên `ci-gate`. Nếu bắt buộc phải đổi: áp dụng lại branch protection (bước 2) ngay sau khi merge, nếu không mọi PR treo ở "Expected".

## `concurrency`

`cancel-in-progress` của `ci.yml` chỉ bật cho `pull_request`; run trên push vào master không bị huỷ bởi push kế tiếp, nên mỗi commit master có đủ trạng thái check.
