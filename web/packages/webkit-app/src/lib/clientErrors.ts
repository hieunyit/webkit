import { useEffect, useState } from 'react';
import type { WebkitApiClient } from '@hieunyit/webkit-core';

const DEDUPE_WINDOW_MS = 5000;
const recent = new Map<string, number>();

function toMessage(err: unknown): { message: string; stack?: string } {
  if (err instanceof Error) return { message: err.message || err.name, stack: err.stack };
  if (typeof err === 'string') return { message: err };
  try {
    return { message: JSON.stringify(err) ?? String(err) };
  } catch {
    return { message: String(err) };
  }
}

/**
 * Báo lỗi không bắt được lên POST /client-errors (cắt theo giới hạn OpenAPI, bỏ query string
 * khỏi url_path để không rò dữ liệu). Cùng một lỗi trong 5 giây chỉ gửi một lần. Không bao giờ ném lỗi.
 */
export function reportUncaught(
  api: WebkitApiClient,
  err: unknown,
  opts: { appVersion: string; pathname?: string },
): void {
  const { message, stack } = toMessage(err);
  const key = message.slice(0, 200);
  const now = Date.now();
  const last = recent.get(key);
  if (last !== undefined && now - last < DEDUPE_WINDOW_MS) return;
  recent.set(key, now);
  const pathname = opts.pathname ?? (typeof window !== 'undefined' ? window.location.pathname : '/');
  void api.reportClientError({
    message: message.slice(0, 2000) || 'unknown',
    ...(stack ? { stack: stack.slice(0, 10000) } : {}),
    url_path: pathname.slice(0, 1024) || '/',
    app_version: opts.appVersion.slice(0, 64),
  });
}

/** Gắn window.onerror và unhandledrejection; trả hàm gỡ. */
export function installGlobalErrorReporting(
  api: WebkitApiClient,
  appVersion: string,
  getPathname?: () => string,
): () => void {
  if (typeof window === 'undefined') return () => undefined;
  const onError = (e: ErrorEvent) => reportUncaught(api, e.error ?? e.message, { appVersion, pathname: getPathname?.() });
  const onRejection = (e: PromiseRejectionEvent) => reportUncaught(api, e.reason, { appVersion, pathname: getPathname?.() });
  window.addEventListener('error', onError);
  window.addEventListener('unhandledrejection', onRejection);
  return () => {
    window.removeEventListener('error', onError);
    window.removeEventListener('unhandledrejection', onRejection);
  };
}

/** Trạng thái mạng của trình duyệt (UI-08: trang mất kết nối). */
export function useOnlineStatus(): boolean {
  const [online, setOnline] = useState(() => (typeof navigator === 'undefined' ? true : navigator.onLine));
  useEffect(() => {
    const up = () => setOnline(true);
    const down = () => setOnline(false);
    window.addEventListener('online', up);
    window.addEventListener('offline', down);
    return () => {
      window.removeEventListener('online', up);
      window.removeEventListener('offline', down);
    };
  }, []);
  return online;
}
