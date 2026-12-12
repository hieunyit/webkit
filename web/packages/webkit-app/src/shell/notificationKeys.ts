/** Khoá React Query của số thông báo chưa đọc (chấm trên chuông). Là con của ['me','notifications'] nên mọi invalidate Inbox đều làm mới chấm. */
export const NOTIFICATION_COUNT_KEY = ['me', 'notifications', 'count'] as const;
