/**
 * Chuẩn hoá đường dẫn nội bộ cho return_to / link_path: chỉ nhận đường dẫn tuyệt đối trong cùng origin.
 * Chặn `//host`, `/\host`, mọi ký tự `\` ở đầu, ký tự điều khiển (trình duyệt bỏ tab/xuống dòng nên `/\t/evil` thành `//evil`)
 * và scheme (`https:`, `javascript:`). Không hợp lệ thì trả `fallback`.
 */
export function safeInternalPath(raw: string | null | undefined, fallback = '/'): string {
  if (typeof raw !== 'string' || raw === '') return fallback;
  // eslint-disable-next-line no-control-regex
  if (/[\u0000-\u001f\u007f]/.test(raw)) return fallback;
  if (!raw.startsWith('/') || raw.startsWith('//') || raw.startsWith('/\\')) return fallback;
  if (/^\/+[^/?#]*\\/.test(raw)) return fallback;
  try {
    const u = new URL(raw, 'http://internal.invalid');
    if (u.origin !== 'http://internal.invalid') return fallback;
  } catch {
    return fallback;
  }
  return raw;
}
