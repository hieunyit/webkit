/**
 * Hàng đợi resolver cho hộp thoại toàn cục (xác thực lại, thông báo quyền riêng tư): nhiều request cùng cần
 * một hộp thoại thì không được ghi đè resolver của nhau (request trước treo vĩnh viễn). Một lần xử lý xong
 * (hoặc huỷ) giải phóng toàn bộ resolver đang chờ cùng kết quả.
 */
export type Resolver = (ok: boolean) => void;

export const pushResolver = (list: readonly Resolver[], r: Resolver): Resolver[] => [...list, r];

export function settleAll(list: readonly Resolver[], ok: boolean): Resolver[] {
  for (const r of list) r(ok);
  return [];
}
