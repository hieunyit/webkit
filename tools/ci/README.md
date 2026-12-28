# Script CI

- `gate.sh`: quyết định job `ci-gate`. Job mới trong `ci.yml` phải vào `needs` của `ci-gate` hoặc danh sách `NOT_REQUIRED` trong script.
- `check-pins.sh`: image công cụ CI (kubeconform, promtool) phải pin `tag@sha256` và thống nhất.
- `docker-images.sh` + `docker-images.txt` (action `.github/actions/docker-images`): cache image golang/postgres/redis của `public.ecr.aws` cho các bước `docker run`, pull có giới hạn số lần thử khi cache trượt.
- `check-images.sh`: `docker-images.txt` phải khớp image dùng trong workflow và `rolling-upgrade.sh`; đổi digest hoặc bản Go thì sửa cả hai nơi. Job trong `ci.yml` gọi `make` mà không dùng action cache trước đó cũng bị báo lỗi. `ci.yml` cũng không được dùng `services:`.
- `services.sh`: chạy Postgres, Redis cho job từ image đã cache và chờ sẵn sàng; thay cho `services:`, vì runner kéo image của `services:` trước mọi bước nên không cache được.

Test: `bash tools/ci/gate_test.sh`, `bash tools/ci/check-pins_test.sh`, `bash tools/ci/docker-images_test.sh`.
