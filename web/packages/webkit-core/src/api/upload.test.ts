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
