import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createApiClient } from './client';
import { isApiError } from './errors';

function res429(retryAfter?: string) {
  return new Response(JSON.stringify({ type: 'x', title: 'Too many', status: 429, code: 'RATE_LIMITED' }), {
    status: 429,
    headers: { 'Content-Type': 'application/problem+json', ...(retryAfter ? { 'Retry-After': retryAfter } : {}) },
  });
}
const ok = () => new Response(JSON.stringify({ ok: true }), { status: 200, headers: { 'Content-Type': 'application/json' } });

describe('429 auto retry', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it('GET: waits Retry-After then retries and notifies the wait hook', async () => {
    const fetchMock = vi.fn().mockResolvedValueOnce(res429('3')).mockResolvedValueOnce(ok());
    const onRateLimitWait = vi.fn();
    const onRateLimited = vi.fn();
    const client = createApiClient({ fetchImpl: fetchMock as unknown as typeof fetch, hooks: { onRateLimitWait, onRateLimited } });
    const p = client.get<{ ok: boolean }>('/me');
    await vi.advanceTimersByTimeAsync(2999);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(1);
    await expect(p).resolves.toEqual({ ok: true });
    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(onRateLimitWait).toHaveBeenCalledWith(3, { attempt: 1, maxAttempts: 2 });
    expect(onRateLimited).not.toHaveBeenCalled();
  });

  it('retries at most 2 times', async () => {
    const fetchMock = vi.fn(async () => res429('1'));
    const onRateLimited = vi.fn();
    const client = createApiClient({ fetchImpl: fetchMock as unknown as typeof fetch, hooks: { onRateLimited } });
    const p = client.get('/me');
    const assertion = expect(p).rejects.toSatisfy((e: unknown) => isApiError(e) && e.status === 429);
    await vi.advanceTimersByTimeAsync(10_000);
    await assertion;
    expect(fetchMock).toHaveBeenCalledTimes(3);
    expect(onRateLimited).toHaveBeenCalledTimes(1);
  });

  it('does not retry when a single wait exceeds the 30s budget', async () => {
    const fetchMock = vi.fn(async () => res429('31'));
    const client = createApiClient({ fetchImpl: fetchMock as unknown as typeof fetch });
    await expect(client.get('/me')).rejects.toSatisfy((e: unknown) => isApiError(e) && e.status === 429);
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it('total wait across retries never exceeds 30s', async () => {
    const fetchMock = vi.fn(async () => res429('20'));
    const client = createApiClient({ fetchImpl: fetchMock as unknown as typeof fetch });
    const p = client.get('/me');
    const assertion = expect(p).rejects.toSatisfy((e: unknown) => isApiError(e) && e.status === 429);
    await vi.advanceTimersByTimeAsync(60_000);
    await assertion;
    expect(fetchMock).toHaveBeenCalledTimes(2); // 20s chờ, lần 2 sẽ thành 40s > 30s
  });

  it('POST with Idempotency-Key retries with the same key', async () => {
    const fetchMock = vi.fn().mockResolvedValueOnce(res429('1')).mockResolvedValueOnce(ok());
    const client = createApiClient({ fetchImpl: fetchMock as unknown as typeof fetch });
    const p = client.post('/users', { a: 1 }, { idempotencyKey: 'key-1' });
    await vi.advanceTimersByTimeAsync(1000);
    await p;
    expect(fetchMock).toHaveBeenCalledTimes(2);
    const keys = fetchMock.mock.calls.map((c) => (c[1] as RequestInit).headers as Record<string, string>).map((h) => h['Idempotency-Key']);
    expect(keys).toEqual(['key-1', 'key-1']);
  });

  it('POST without Idempotency-Key (auth endpoints) is not retried', async () => {
    const fetchMock = vi.fn(async () => res429('1'));
    const client = createApiClient({ fetchImpl: fetchMock as unknown as typeof fetch });
    await expect(client.post('/auth/sessions', {})).rejects.toSatisfy((e: unknown) => isApiError(e) && e.status === 429);
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it('retryOn429: false disables retry', async () => {
    const fetchMock = vi.fn(async () => res429('1'));
    const client = createApiClient({ fetchImpl: fetchMock as unknown as typeof fetch });
    await expect(client.get('/me', undefined, { retryOn429: false })).rejects.toBeTruthy();
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });
});
