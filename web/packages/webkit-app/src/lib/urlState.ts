import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useAuth } from '@hieunyit/webkit-core';
import { useNavigate, useSearch } from '@tanstack/react-router';

/**
 * Trạng thái lọc/sắp xếp/trang/tab nằm trên URL (đặc tả 5.1): back/forward và chia sẻ link
 * khôi phục đúng. Mọi giá trị là chuỗi; khoá bằng mặc định thì bị bỏ khỏi URL cho gọn.
 */
export interface UrlStateField {
  default: string;
  /** Nếu có, giá trị ngoài danh sách bị thay bằng mặc định (validate). */
  oneOf?: readonly string[];
}
export type UrlStateSpec = Record<string, UrlStateField>;
export type UrlState<S extends UrlStateSpec> = { [K in keyof S]: string };

/** Ép giá trị thô từ URL (TanStack parse JSON nên có thể là số/bool) về chuỗi. */
function coerce(raw: unknown): string | undefined {
  if (typeof raw === 'string') return raw;
  if (typeof raw === 'number' || typeof raw === 'boolean') return String(raw);
  return undefined;
}

export function parseUrlState<S extends UrlStateSpec>(spec: S, raw: Record<string, unknown>): UrlState<S> {
  const out: Record<string, string> = {};
  for (const [key, field] of Object.entries(spec)) {
    const v = coerce(raw[key]);
    out[key] = v !== undefined && (!field.oneOf || field.oneOf.includes(v)) ? v : field.default;
  }
  return out as UrlState<S>;
}

/** validateSearch cho route: giữ các khoá chuỗi/số/bool, bỏ object/mảng (không tin đầu vào URL). */
export function sanitizeSearch(raw: Record<string, unknown>): Record<string, string> {
  const out: Record<string, string> = {};
  for (const [k, v] of Object.entries(raw)) {
    const s = coerce(v);
    if (s !== undefined && s !== '') out[k] = s;
  }
  return out;
}

export function useUrlState<S extends UrlStateSpec>(spec: S) {
  const raw = useSearch({ strict: false }) as Record<string, unknown>;
  const navigate = useNavigate();
  const state = useMemo(() => parseUrlState(spec, raw), [spec, raw]);

  /** Cập nhật một phần; `reset` xoá mọi khoá khác (vd. đổi tab). push history để back/forward hoạt động. */
  const set = useCallback(
    (patch: Partial<UrlState<S>>, opts?: { reset?: boolean; replace?: boolean }) => {
      void navigate({
        to: '.',
        replace: opts?.replace ?? false,
        search: ((prev: Record<string, unknown>) => {
          const next: Record<string, unknown> = opts?.reset ? {} : { ...prev };
          // Đổi bộ lọc/sắp xếp thì token trang cũ không còn hợp lệ.
          if (!('page_token' in patch)) delete next.page_token;
          for (const [k, v] of Object.entries(patch)) {
            const field = spec[k];
            if (v === undefined || v === '' || (field && v === field.default)) delete next[k];
            else next[k] = v;
          }
          return next;
        }) as never,
      } as never);
    },
    [navigate, spec],
  );

  return [state, set] as const;
}

/** Khoá URL chuẩn của phân trang keyset (đặc tả 5.1). */
export const PAGE_TOKEN_FIELD: UrlStateField = { default: '' };

/**
 * Phân trang keyset gắn với URL: `page_token` nằm trên URL để reload/chia sẻ link giữ đúng trang.
 * Ngăn xếp token trước đó giữ trong bộ nhớ; sau reload (ngăn xếp rỗng) "trang trước" về trang đầu.
 */
export function useUrlPagination(
  pageToken: string,
  setUrl: (patch: Record<string, string>, opts?: { reset?: boolean; replace?: boolean }) => void,
  nextPageToken?: string,
) {
  const [stack, setStack] = useState<string[]>([]);
  const onNextPage = useCallback(() => {
    if (!nextPageToken) return;
    setStack((s) => [...s, pageToken]);
    setUrl({ page_token: nextPageToken });
  }, [nextPageToken, pageToken, setUrl]);
  const onPrevPage = useCallback(() => {
    const prev = stack[stack.length - 1] ?? '';
    setStack((s) => s.slice(0, -1));
    setUrl({ page_token: prev });
  }, [stack, setUrl]);
  return {
    pageToken: pageToken || undefined,
    hasPrevPage: pageToken !== '',
    hasNextPage: Boolean(nextPageToken),
    onNextPage,
    onPrevPage,
  };
}

/**
 * Đồng bộ hai chiều phạm vi (scope) của AuthContext với `?scope=` trên URL: lần đầu URL thắng,
 * sau đó đổi bên nào thì bên kia theo. Đổi scope xoá `page_token`.
 */
export function useScopeUrlSync() {
  const { scope, setScope } = useAuth();
  const raw = useSearch({ strict: false }) as Record<string, unknown>;
  const navigate = useNavigate();
  const urlScope = coerce(raw.scope) || null;
  const prevUrl = useRef<string | null | undefined>(undefined);
  const prevCtx = useRef<string | null | undefined>(undefined);

  useEffect(() => {
    const writeUrl = (value: string | null) =>
      void navigate({
        to: '.',
        replace: true,
        search: ((prev: Record<string, unknown>) => {
          const next = { ...prev };
          delete next.page_token;
          if (value) next.scope = value;
          else delete next.scope;
          return next;
        }) as never,
      } as never);

    if (prevUrl.current === undefined) {
      prevUrl.current = urlScope;
      prevCtx.current = scope;
      if (urlScope && urlScope !== scope) setScope(urlScope);
      else if (!urlScope && scope) writeUrl(scope);
      return;
    }
    if (urlScope !== prevUrl.current) {
      prevUrl.current = urlScope;
      prevCtx.current = urlScope;
      if (urlScope !== scope) setScope(urlScope);
      return;
    }
    if (scope !== prevCtx.current) {
      prevCtx.current = scope;
      prevUrl.current = scope;
      if (scope !== urlScope) writeUrl(scope);
    }
  }, [urlScope, scope, setScope, navigate]);
}

/** Phân trang cục bộ (token giữ trong state của caller, không lên URL) cho bảng xếp chồng nhiều khối trên một trang. */
export function useLocalPagination(token: string, setToken: (t: string) => void, nextPageToken?: string) {
  const set = useCallback((patch: Record<string, string>) => setToken(patch.page_token ?? ''), [setToken]);
  return pagerProps(useUrlPagination(token, set, nextPageToken));
}

/** Tách token trang khỏi các prop bảng (DataTable chỉ cần hasPrev/hasNext/onPrev/onNext). */
export function pagerProps(p: ReturnType<typeof useUrlPagination>) {
  const { pageToken: _t, ...rest } = p;
  return rest;
}
