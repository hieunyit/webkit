# CI scripts

- `gate.sh`: decides the `ci-gate` job. A new job in `ci.yml` must be added to the `needs` of `ci-gate` or to the `NOT_REQUIRED` list in the script.
- `check-pins.sh`: the images of CI tools (kubeconform, promtool) must be pinned as `tag@sha256` and be the same everywhere.

Tests: `bash tools/ci/gate_test.sh`, `bash tools/ci/check-pins_test.sh`.
