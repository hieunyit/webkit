# Test hợp đồng

- `schemathesis.sh`: fuzz `api/core.openapi.yaml` trên server đang chạy (cần `TOKEN`; dùng database vứt đi). Biến môi trường ghi ở đầu script.
- `prepare-spec.py`, `contract_hooks.py`: chỉnh đầu vào cho giới hạn của schemathesis, không đổi spec được phục vụ.
- `rolling-upgrade.sh`: chạy server bản cũ và bản mới trên cùng PostgreSQL và Redis dùng một lần (cần Docker và Go). Server dùng để thử ở `testdata/rolling-server`; chính sách chọn mốc ở `docs/vi/runbook.md`.
- `seed-admin.sql`: tài khoản quản trị cho môi trường test.
