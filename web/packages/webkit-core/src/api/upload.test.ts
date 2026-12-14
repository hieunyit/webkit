import { describe, expect, it, vi } from 'vitest';
import { createApiClient } from './client';
import { ApiError } from './errors';

/** XHR giả: ghi lại header, phát tiến độ rồi trả status/body đã định. */
class FakeXhr {
  static last: FakeXhr | null = null;
  headers: Record<string, string> = {};
  method = '';
  url = '';
  withCredentials = false;
  status = 0;
  responseText = '';
  respHeaders: Record<string, string> = {};
  upload: { onprogress: ((ev: ProgressEvent) => void) | null } = { onprogress: null };
  onload: (() => void) | null = null;
  onerror: (() => void) | null = null;
  onabort: (() => void) | null = null;
  ontimeout: (() => void) | null = null;
  timeout = 0;
  sent: unknown = null;
  constructor(private reply: { status: number; body?: string; type?: string; hold?: boolean; netError?: boolean }) {
    FakeXhr.last = this;
  }
  open(method: string, url: string) {
    this.method = method;
    this.url = url;
  }
  setRequestHeader(k: string, v: string) {
    this.headers[k] = v;
  }
  getResponseHeader(k: string) {
    return this.respHeaders[k] ?? null;
  }
  abort() {
    this.onabort?.();
  }
  send(body: unknown) {
    this.sent = body;
    if (this.reply.hold) return;
    queueMicrotask(() => {
      if (this.reply.netError) {
        this.onerror?.();
        return;
      }
      this.upload.onprogress?.({ loaded: 50, total: 100, lengthComputable: true } as ProgressEvent);
      this.upload.onprogress?.({ loaded: 100, total: 100, lengthComputable: true } as ProgressEvent);
      this.status = this.reply.status;
      this.responseText = this.reply.body ?? '';
      this.respHeaders = { 'Content-Type': this.reply.type ?? 'application/json', 'Request-Id': 'rid-1' };
      this.onload?.();
    });
  }
}

const client = (reply: ConstructorParameters<typeof FakeXhr>[0], hooks = {}) =>
  createApiClient({ hooks, xhrImpl: () => new FakeXhr(reply) as unknown as XMLHttpRequest });

describe('R3 api.upload', () => {
  it('sends the form with CSRF, Idempotency-Key and reports progress', async () => {
    const api = client({ status: 201, body: '{"id":"a1"}' });
    api.setCsrfToken('csrf-1');
    const fd = new FormData();
    fd.append('file', new Blob(['x']), 'x.txt');
    const progress = vi.fn();
    const res = await api.upload<{ id: string }>('/resources/r/attachments', fd, { onProgress: progress, idempotencyKey: 'k-1' });
    expect(res.id).toBe('a1');
    const x = FakeXhr.last!;
    expect(x.method).toBe('POST');
    expect(x.url).toBe('/api/v1/resources/r/attachments');
    expect(x.headers['Csrf-Token']).toBe('csrf-1');
    expect(x.headers['Idempotency-Key']).toBe('k-1');
    expect(x.withCredentials).toBe(true);
    expect(x.sent).toBe(fd);
    expect(progress).toHaveBeenLastCalledWith({ loaded: 100, total: 100, percent: 100 });
  });

  it('turns problem+json into ApiError with the code', async () => {
    const api = client({ status: 415, type: 'application/problem+json', body: '{"code":"file_type_not_allowed","title":"File type not allowed","status":415}' });
    const err = await api.upload('/x', new FormData()).catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).code).toBe('file_type_not_allowed');
    expect((err as ApiError).status).toBe(415);
  });

  it('calls onUnauthenticated on 401 and reports network errors', async () => {
    const onUnauthenticated = vi.fn();
    await client({ status: 401, body: '{"code":"unauthenticated"}' }, { onUnauthenticated })
      .upload('/x', new FormData())
      .catch(() => undefined);
    expect(onUnauthenticated).toHaveBeenCalled();
    const err = await client({ status: 0, netError: true }).upload('/x', new FormData()).catch((e: unknown) => e);
    expect((err as ApiError).code).toBe('network_error');
  });

  it('retries with the same Idempotency-Key after re-authentication', async () => {
    let calls = 0;
    const keys: string[] = [];
    const api = createApiClient({
      hooks: { onReauthRequired: async () => true },
      xhrImpl: () => {
        calls += 1;
        const x = new FakeXhr(calls === 1 ? { status: 403, body: '{"code":"reauthentication_required"}' } : { status: 201, body: '{}' });
        const orig = x.setRequestHeader.bind(x);
        x.setRequestHeader = (k: string, v: string) => {
          if (k === 'Idempotency-Key') keys.push(v);
          orig(k, v);
        };
        return x as unknown as XMLHttpRequest;
      },
    });
    await api.upload('/x', new FormData());
    expect(calls).toBe(2);
    expect(keys[0]).toBe(keys[1]);
  });

  it('cancels with an AbortSignal', async () => {
    const api = client({ status: 201, hold: true });
    const ac = new AbortController();
    const p = api.upload('/x', new FormData(), { signal: ac.signal });
    ac.abort();
    await expect(p).rejects.toMatchObject({ name: 'AbortError' });
  });
});

describe('R3 review #8: absolute URLs of another origin are refused', () => {
  const foreign = ['https://evil.example/api/v1/x', 'HTTP://evil.example/x', 'http://localhost.evil.example/x', `${location.protocol}//user@evil.example/x`];

  it.each(foreign)('%s never leaves the client (request, download, upload)', async (url) => {
    const fetchImpl = vi.fn(async () => new Response('{}', { headers: { 'Content-Type': 'application/json' } }));
    const xhrImpl = vi.fn(() => new FakeXhr({ status: 201, body: '{}' }) as unknown as XMLHttpRequest);
    const api = createApiClient({ fetchImpl: fetchImpl as unknown as typeof fetch, xhrImpl });
    api.setCsrfToken('csrf-secret');
    await expect(api.post(url, {})).rejects.toThrow(/Cross-origin/);
    await expect(api.get(url)).rejects.toThrow(/Cross-origin/);
    await expect(api.downloadBlob(url)).rejects.toThrow(/Cross-origin/);
    await expect(api.upload(url, new FormData())).rejects.toThrow(/Cross-origin/);
    expect(fetchImpl).not.toHaveBeenCalled();
    expect(xhrImpl).not.toHaveBeenCalled();
  });

  it('refuses a protocol-relative path when baseUrl is empty', async () => {
    const fetchImpl = vi.fn();
    const api = createApiClient({ baseUrl: '', fetchImpl: fetchImpl as unknown as typeof fetch });
    await expect(api.post('//evil.example/x', {})).rejects.toThrow(/Cross-origin/);
    expect(fetchImpl).not.toHaveBeenCalled();
  });

  it('still accepts relative paths and absolute URLs of the same origin', async () => {
    const fetchImpl = vi.fn(async (..._args: unknown[]) => new Response('{}', { headers: { 'Content-Type': 'application/json' } }));
    const api = createApiClient({ fetchImpl: fetchImpl as unknown as typeof fetch });
    await api.get('/users');
    await api.get(`${location.origin}/api/v1/users`);
    expect(fetchImpl.mock.calls.map((c) => c[0])).toEqual(['/api/v1/users', `${location.origin}/api/v1/users`]);
  });
});

describe('R3 external review #7: upload error handling', () => {
  /** Mỗi lần gửi lấy một phản hồi trong danh sách (phần tử cuối lặp lại). */
  const sequence = (replies: ConstructorParameters<typeof FakeXhr>[0][], hooks = {}) => {
    const sent: FakeXhr[] = [];
    const api = createApiClient({
      hooks,
      xhrImpl: () => {
        const x = new FakeXhr(replies[Math.min(sent.length, replies.length - 1)]!);
        sent.push(x);
        return x as unknown as XMLHttpRequest;
      },
    });
    return { api, sent };
  };
  const privacy = { status: 403, body: '{"code":"privacy_notice_required"}' };
  const reauth = { status: 403, body: '{"code":"reauthentication_required"}' };

  it('asks for the privacy notice, then sends again with the same key', async () => {
    const onPrivacyNoticeRequired = vi.fn(async () => true);
    const { api, sent } = sequence([privacy, { status: 201, body: '{"id":"1"}' }], { onPrivacyNoticeRequired });
    await expect(api.upload('/x', new FormData())).resolves.toEqual({ id: '1' });
    expect(onPrivacyNoticeRequired).toHaveBeenCalledTimes(1);
    expect(sent.map((x) => x.headers['Idempotency-Key'])).toEqual([sent[0]!.headers['Idempotency-Key'], sent[0]!.headers['Idempotency-Key']]);
  });

  it('still runs the 401/503 hooks on the retry, and asks for each confirmation only once', async () => {
    for (const [status, hook, body] of [[401, 'onUnauthenticated', '{}'], [503, 'onMaintenance', '{"is_maintenance":true}']] as const) {
      const spy = vi.fn();
      const { api } = sequence([reauth, { status, body }], { onReauthRequired: async () => true, [hook]: spy });
      await expect(api.upload('/x', new FormData())).rejects.toMatchObject({ status });
      expect(spy).toHaveBeenCalledTimes(1);
    }
    const onReauthRequired = vi.fn(async () => true);
    const { api, sent } = sequence([reauth], { onReauthRequired });
    await expect(api.upload('/x', new FormData())).rejects.toMatchObject({ status: 403 });
    expect(onReauthRequired).toHaveBeenCalledTimes(1);
    expect(sent).toHaveLength(2);
  });

  it('rejects with a network error when the request times out', async () => {
    const { api, sent } = sequence([{ status: 0, hold: true }]);
    const p = api.upload('/x', new FormData(), { timeoutMs: 1234 });
    await vi.waitFor(() => expect(sent[0]?.sent).toBeTruthy());
    expect(sent[0]!.timeout).toBe(1234);
    sent[0]!.ontimeout?.();
    await expect(p).rejects.toMatchObject({ code: 'network_error', status: 0 });
  });

  it('does not pass a broken JSON body off as the result', async () => {
    const { api } = sequence([{ status: 201, body: '{"id":' }]);
    await expect(api.upload('/x', new FormData())).rejects.toBeInstanceOf(SyntaxError);
  });

  it('maps a proxy error without problem+json by status', async () => {
    const { api } = sequence([{ status: 413, type: 'text/html', body: '<h1>too big</h1>' }]);
    await expect(api.upload('/x', new FormData())).rejects.toMatchObject({ code: 'payload_too_large', status: 413 });
  });
});

describe('R3 external review #7: ETag cache and aborted requests', () => {
  const reply = (etag: string) => new Response('{}', { headers: { 'Content-Type': 'application/json', ETag: etag } });

  it('a custom POST refreshes the ETag of its resource, a custom GET does not touch it', async () => {
    const etags = ['"v1"', '"count"', '"v2"'];
    const fetchImpl = vi.fn(async (_url: unknown, _init?: RequestInit) => reply(etags[fetchImpl.mock.calls.length - 1] ?? '"v3"'));
    const api = createApiClient({ fetchImpl: fetchImpl as unknown as typeof fetch });
    await api.get('/users/1');
    await api.get('/users/1:count');
    expect(api.getCachedEtag('/users/1')).toBe('"v1"');
    await api.post('/users/1:lock');
    await api.patch('/users/1', {});
    const ifMatch = fetchImpl.mock.calls.map((c) => (c[1]!.headers as Record<string, string>)['If-Match']);
    expect(ifMatch).toEqual([undefined, undefined, '"v1"', '"v2"']);
  });

  it('keeps an abort an abort instead of a network error', async () => {
    const ac = new AbortController();
    const fetchImpl = (async () => {
      ac.abort();
      throw new DOMException('Aborted', 'AbortError');
    }) as unknown as typeof fetch;
    await expect(createApiClient({ fetchImpl }).get('/x', undefined, { signal: ac.signal })).rejects.toMatchObject({ name: 'AbortError' });
  });
});
