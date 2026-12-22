---
"@hieunyit/webkit-core": patch
---

`api.downloadBlob` xử lý lỗi như `requestRaw` (tự gửi lại 429, hook xác thực lại/thông báo dữ liệu cá nhân/bảo trì, `requestId`, nhận `signal`). Trường `null` trong thân lỗi không còn xoá giá trị mặc định. `api.setCachedEtag` trong plugin nay ném lỗi như các hàm khác của core.
