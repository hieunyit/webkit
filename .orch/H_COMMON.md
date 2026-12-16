# Luật đợt H (hardening sau review Red-Team, nhánh fix/hardening-audit)

Nguồn lỗi: docs/review-ext/EXTERNAL-7.md (đã kiểm chứng trong code). Áp dụng .orch/T_COMMON.md, .orch/R_COMMON.md, .orch/L_COMMON.md.

## Bắt buộc
- Go chạy qua docker, DB riêng:
  `docker run --rm --network host -v /home/sysadmin/webkit:/src -w /src -v webkit-gomod:/go/pkg/mod -v webkit-gobuild:/root/.cache/go-build -e GOFLAGS=-buildvcs=false -e WEBKIT_TEST_DB=postgres://webkit:webkit@localhost:5432/<db>?sslmode=disable -e WEBKIT_TEST_DB_URL=postgres://webkit:webkit@localhost:5432/<db>?sslmode=disable golang:1.26 go test -p 1 -count=1 <pkg>`
- Không sửa tay store/*.sql.go: sửa queries/*.sql rồi `docker run --rm -u 1000:1000 -v /home/sysadmin/webkit:/src -w /src/<comp> sqlc/sqlc:1.27.0 generate`.
- Không commit, không push. Không hoàn tác thay đổi không phải của mình. Đọc lại file ngay trước khi sửa.
- Chỉ sửa file trong phạm vi của mình. Cần sửa ngoài phạm vi: ghi vào báo cáo.
- Thông điệp API tiếng Anh. Đổi spec: x-changelog + make gen-api + `cd web && npm run gen:api`. Bundle tải đầu <= 152 KB gzip.

## Test (TUYỆT ĐỐI)
- Mỗi lỗi sửa phải có test hồi quy đi đúng đường lỗi thật (handler/SQL/race/analyzer/DOM thật), và FAIL nếu bỏ bản vá.
- Cấm test hình thức, cấm mock quá mức để pass, cấm làm yếu hay xoá assertion cũ.
- Với mỗi test mới, ghi trong báo cáo: bỏ bản vá thì test fail ở assertion nào (đã thử thật hay chưa).

## Không bịa
- Báo cáo chỉ ghi kết quả lệnh đã chạy thật (lệnh + exit code + dòng tóm tắt). Mục chưa làm / chưa chạy / thất bại phải ghi rõ.

## Kết quả
- docs/review-ext/EXTERNAL-7-<agent>.md: bảng | mục | kết luận (ĐÃ SỬA / ĐÃ SỬA TRƯỚC ĐÓ / SAI / CHƯA SỬA + lý do) | file:dòng | test |
- docs/progress/<agent>.md cập nhật thường xuyên (để làm tiếp nếu bị ngắt).
