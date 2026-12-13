// Chuỗi của UploadField (R3): nạp cùng chunk UploadFieldImpl, không nằm trong i18n tải đầu của webkit-core.
export const uploadMessages = {
  "vi": {
    "label": "Kéo thả file vào đây hoặc chọn file",
    "hint": "Loại file được kiểm tra ở máy chủ.",
    "max": "Tối đa {{max}}.",
    "listLabel": "Danh sách tải lên",
    "started": "Đang tải lên {{name}}",
    "done": "Đã tải lên {{name}}",
    "doneShort": "Đã tải lên",
    "failed": "Tải lên {{name}} thất bại: {{error}}",
    "cancelled": "Đã huỷ tải lên {{name}}",
    "cancelledShort": "Đã huỷ",
    "tooLarge": "File lớn hơn {{max}}.",
    "cancel": "Huỷ",
    "retry": "Thử lại",
    "cancelFile": "Huỷ tải lên {{name}}",
    "retryFile": "Thử tải lên lại {{name}}",
    "removeFile": "Bỏ {{name}} khỏi danh sách",
    "progress": "Tiến độ tải lên {{name}}"
  },
  "en": {
    "label": "Drop a file here or choose one",
    "hint": "The file type is checked on the server.",
    "max": "Max {{max}}.",
    "listLabel": "Uploads",
    "started": "Uploading {{name}}",
    "done": "{{name}} uploaded",
    "doneShort": "Uploaded",
    "failed": "{{name}} failed: {{error}}",
    "cancelled": "{{name}} cancelled",
    "cancelledShort": "Cancelled",
    "tooLarge": "The file is larger than {{max}}.",
    "cancel": "Cancel",
    "retry": "Retry",
    "cancelFile": "Cancel upload of {{name}}",
    "retryFile": "Retry upload of {{name}}",
    "removeFile": "Remove {{name}} from the list",
    "progress": "Upload progress of {{name}}"
  }
} as const;
