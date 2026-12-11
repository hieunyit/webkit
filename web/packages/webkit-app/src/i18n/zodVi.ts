import { z } from 'zod';

/** Thông báo lỗi zod bằng tiếng Việt (mockup: lỗi 422 gắn đúng trường, không lẫn tiếng Anh). */
export function installZodErrorMap(getLocale: () => string): void {
  const en = z.locales.en().localeError;
  z.config({
    localeError: (issue) => {
      if (!getLocale().startsWith('vi')) return en(issue);
      switch (issue.code) {
        case 'invalid_type':
          return issue.input === undefined || issue.input === null ? 'Bắt buộc nhập' : 'Giá trị không hợp lệ';
        case 'invalid_format':
          if (issue.format === 'email') return 'Email không hợp lệ';
          if (issue.format === 'url') return 'Đường dẫn không hợp lệ';
          if (issue.format === 'uuid') return 'Mã định danh không hợp lệ';
          return 'Giá trị không hợp lệ';
        case 'too_small':
          if (issue.origin === 'string') {
            return issue.minimum === 1 ? 'Không được để trống' : `Tối thiểu ${issue.minimum} ký tự`;
          }
          if (issue.origin === 'array') return `Chọn tối thiểu ${issue.minimum} mục`;
          return `Giá trị tối thiểu là ${issue.minimum}`;
        case 'too_big':
          if (issue.origin === 'string') return `Tối đa ${issue.maximum} ký tự`;
          return `Giá trị tối đa là ${issue.maximum}`;
        case 'invalid_value':
          return 'Giá trị không nằm trong danh sách cho phép';
        default:
          return en(issue);
      }
    },
  });
}
