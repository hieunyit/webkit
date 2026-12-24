# Script CI

- `gate.sh`: quyết định job `ci-gate`. Job mới trong `ci.yml` phải vào `needs` của `ci-gate` hoặc danh sách `NOT_REQUIRED` trong script.
- `check-pins.sh`: image công cụ CI (kubeconform, promtool) phải pin `tag@sha256` và thống nhất.

Test: `bash tools/ci/gate_test.sh`, `bash tools/ci/check-pins_test.sh`.
