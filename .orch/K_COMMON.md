# Luật đợt K: xác minh và sửa theo đánh giá bên ngoài

Áp dụng .orch/I_COMMON.md (lệnh Go qua docker với GOFLAGS=-buildvcs=false và volume webkit-gobuild; không commit; không sửa .git). Điểm khác:

## Đầu vào
Có một bản đánh giá từ bên ngoài, lưu ở docs/review-ext/EXTERNAL.md. Bản này CÓ THỂ SAI hoặc đã lỗi thời. Một số mục đã được sửa sau khi đánh giá viết ra (ví dụ alert outbox đã gỡ, nhánh CI đã thêm master, .orch/h3 đã gỡ khỏi git).

## Cách làm từng mục
1. Mở đúng file:dòng mà đánh giá nêu và đọc luồng code liên quan để xác minh. Không tin lời đánh giá, cũng không tin các file progress cũ.
2. Gán một kết luận:
   - ĐÚNG: sửa đúng theo docs/spec.txt, kèm test có tên TestEXT_<mã>.
   - SAI: ghi bằng chứng file:dòng.
   - MỘT PHẦN: sửa phần đúng.
   - ĐÃ SỬA TRƯỚC: ghi bằng chứng file:dòng.
3. Ghi kết luận và bằng chứng của từng mục vào docs/review-ext/<agent>.md.

Nếu đánh giá đề xuất một cách sửa trái với đặc tả, làm theo đặc tả và ghi lại lý do.

## Vùng sửa
- K1 (bảo mật): go/core/{rbac,iam,sso,notify,privacy,dataio,auth}, go/platform/middleware, deploy/helm/webkit/values.yaml (chỉ khoá audit.tamper_evidence).
- K2 (wiring và scaling backend): go/webkit, go/platform (trừ middleware), go/core/{jobs,audit,settings,system,search}, phần export của go/core/dataio (dataio.sql và RunExport), go/core/sso/config.go (chỉ phần parse providers).
- K3 (repo, CI, công cụ, e2e thật): tools/**, .github/**, deploy/** (trừ values.yaml tamper_evidence), web/e2e/**, web/packages/webkit-app/package.json (chỉ khai dependency).

## Migration mới
- K1: dải 202612111800–202612111849.
- K2: dải 202612111850–202612111899.

## File dùng chung
Chỉ sửa từng đoạn nhỏ bằng Edit và đọc lại file ngay trước khi sửa.

## Hoàn thành khi
- go build, vet, gofmt sạch.
- golangci 0 issue.
- `go test -p 1 -count=1 ./...` không có test fail.

Báo cáo cuối tối đa 12 dòng, gửi đúng một lần. Liệt kê số mục ĐÚNG/SAI/MỘT PHẦN/ĐÃ SỬA và các mục chưa làm.
