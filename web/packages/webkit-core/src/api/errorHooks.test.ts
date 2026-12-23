import { describe, expect, it, vi } from 'vitest';
import { createApiClient, type ApiClientHooks } from './client';
import { pluginApi } from './pluginApi';

const problem = (status: number, body: unknown = {}, headers: Record<string, string> = {}) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/problem+json', ...headers } });
const file = () => new Response('a,b', { headers: { 'Content-Disposition': 'attachment; filename="x.csv"' } });

/** Mỗi lần gửi lấy phản hồi kế tiếp trong danh sách. */
function client(replies: (() => Response)[], hooks: ApiClientHooks = {}) {
  const fetchImpl = vi.fn(async (_url: unknown, _init?: RequestInit) => replies[fetchImpl.mock.calls.length - 1]!());
  return { api: createApiClient({ fetchImpl: fetchImpl as unknown as typeof fetch, hooks }), fetchImpl };
}

describe('downloadBlob dùng chung xử lý lỗi với requestRaw', () => {
  it('chờ Retry-After rồi gửi lại 429', async () => {
    const onRateLimitWait = vi.fn();
    const { api } = client([() => problem(429, {}, { 'Retry-After': '0' }), file], { onRateLimitWait });
    await expect(api.downloadBlob('/exports/1/file')).resolves.toMatchObject({ filename: 'x.csv' });
    expect(onRateLimitWait).toHaveBeenCalledTimes(1);
  });

  it.each([
    ['onReauthRequired', 'reauthentication_required'],
    ['onPrivacyNoticeRequired', 'privacy_notice_required'],
  ] as const)('gọi %s rồi gửi lại, chỉ hỏi một lần', async (hook, code) => {
    const spy = vi.fn(async () => true);
    const ok = client([() => problem(403, { code }), file], { [hook]: spy });
    await expect(ok.api.downloadBlob('/f')).resolves.toMatchObject({ filename: 'x.csv' });
    const again = client([() => problem(403, { code }), () => problem(403, { code })], { [hook]: spy });
    await expect(again.api.downloadBlob('/f')).rejects.toMatchObject({ status: 403, code });
    expect(spy).toHaveBeenCalledTimes(2);
  });

  it('gọi onMaintenance, và đưa Request-Id vào lỗi của onUnauthenticated', async () => {
    const onMaintenance = vi.fn();
    const onUnauthenticated = vi.fn();
    const { api } = client([() => problem(503, { is_maintenance: true }), () => problem(401, {}, { 'Request-Id': 'req-1' })], {
      onMaintenance,
      onUnauthenticated,
    });
    await expect(api.downloadBlob('/f')).rejects.toMatchObject({ status: 503, code: 'unavailable' });
    await expect(api.downloadBlob('/f')).rejects.toMatchObject({ status: 401 });
    expect(onMaintenance).toHaveBeenCalledTimes(1);
    expect(onUnauthenticated.mock.calls[0]![0]).toMatchObject({ requestId: 'req-1' });
  });

  it('truyền AbortSignal cho fetch và giữ lỗi huỷ là AbortError', async () => {
    const ac = new AbortController();
    const fetchImpl = vi.fn(async (_url: unknown, init?: RequestInit) => {
      expect(init?.signal).toBe(ac.signal);
      ac.abort();
      throw new DOMException('Aborted', 'AbortError');
    });
    const api = createApiClient({ fetchImpl: fetchImpl as unknown as typeof fetch });
    await expect(api.downloadBlob('/f', '*/*', { signal: ac.signal })).rejects.toMatchObject({ name: 'AbortError' });
  });
});

describe('null trong thân lỗi không xoá giá trị mặc định', () => {
  const nulls = { title: null, status: null, code: null, request_id: null };
  const expected = { status: 429, code: 'rate_limited', requestId: 'req-2', problem: { title: 'Error', status: 429 } };

  it('requestRaw', async () => {
    const { api } = client([() => problem(429, nulls, { 'Request-Id': 'req-2' })]);
    await expect(api.get('/x', undefined, { retryOn429: false })).rejects.toMatchObject(expected);
  });

  it('upload', async () => {
    const xhr = {
      upload: {},
      status: 429,
      responseText: JSON.stringify(nulls),
      onload: null as null | (() => void),
      open() {},
      setRequestHeader() {},
      getResponseHeader: (h: string) => ({ 'Content-Type': 'application/problem+json', 'Request-Id': 'req-2' })[h] ?? null,
      send() {
        this.onload?.();
      },
    };
    const api = createApiClient({ xhrImpl: () => xhr as unknown as XMLHttpRequest });
    await expect(api.upload('/x', new FormData(), { retryOn429: false })).rejects.toMatchObject(expected);
  });
});

describe('pluginApi', () => {
  it('không cho plugin ghi đè cache ETag của core', () => {
    const { api } = client([]);
    api.setCachedEtag('/users/1', '"core"');
    expect(() => pluginApi(api).setCachedEtag('/users/1', '"evil"')).toThrow(/core/);
    expect(pluginApi(api).getCachedEtag('/users/1')).toBe('"core"');
  });
});
