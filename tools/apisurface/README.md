# apisurface

Gate tương thích API public: so snapshot chữ ký của PR với nhánh gốc. Thay đổi không tương thích làm job CI fail, trừ khi PR có nhãn `api-break-approved` và thêm mục vào `docs/DECISIONS.md`.

```sh
node tools/apisurface/classify.mjs --base <git-ref> --dir <thư mục snapshot>
node --test tools/apisurface/classify.test.mjs
```

Cập nhật snapshot Go: `make api-surface-update`. Xem [tương thích](../../docs/vi/COMPATIBILITY.md).
