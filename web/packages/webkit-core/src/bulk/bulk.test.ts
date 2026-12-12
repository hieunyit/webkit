import { describe, expect, it, vi } from 'vitest';
import { ApiError } from '../api/errors';
import type { WebkitApiClient } from '../api/client';
import { defineModule, ModuleValidationError, collectBulkActions } from '../modules/defineModule';
import {
  BULK_CHUNK_SIZE,
  batchTarget,
  chunkIds,
  defineBulkAction,
  normalizeBulkError,
  normalizeBulkSuccess,
  runBulk,
} from './bulk';

const api = {} as WebkitApiClient;
const rows = (n: number) => Array.from({ length: n }, (_, i) => ({ id: `id${i}` }));
const problem422 = (extra: Record<string, unknown>) =>
  new ApiError({ status: 422, problem: { type: 'x', title: 'Batch failed', status: 422, code: 'batch_failed', ...extra } });

describe('J2 bulk core', () => {
  it('TestJ_J2_chunks: chia lô ≤200 id, tuần tự, báo tiến độ, mỗi lô một Idempotency-Key', async () => {
    const calls: Array<{ ids: string[]; key: string }> = [];
    const progress: number[] = [];
    const action = defineBulkAction<{ id: string }>({
      id: 'x',
      label: 'X',
      run: async ({ ids, idempotencyKey }) => {
        calls.push({ ids, key: idempotencyKey });
        return { results: ids.map((id) => ({ id, status: 'ok' })) };
      },
    });
    const s = await runBulk({ api, action, rows: rows(450), getId: (r) => r.id, params: undefined, onProgress: (p) => progress.push(p.done) });
    expect(calls.map((c) => c.ids.length)).toEqual([200, 200, 50]);
    expect(new Set(calls.map((c) => c.key)).size).toBe(3);
    expect(progress).toEqual([0, 200, 400, 450]);
    expect(s).toMatchObject({ ok: 450, failed: 0, skipped: 0 });
    expect(BULK_CHUNK_SIZE).toBe(200);
    expect(chunkIds([1, 2, 3], 2)).toEqual([[1, 2], [3]]);
  });

  it('TestJ_J2_allOrNothing: 422 batch_failed errors[] theo id → lỗi từng dòng, các dòng khác "skipped/rolled_back"', () => {
    const err = problem422({ errors: [{ id: 'b', code: 'self_action_forbidden', message: 'self' }] });
    expect(normalizeBulkError(['a', 'b', 'c'], err)).toEqual([
      { id: 'a', status: 'skipped', code: 'rolled_back' },
      { id: 'b', status: 'error', code: 'self_action_forbidden', message: 'self' },
      { id: 'c', status: 'skipped', code: 'rolled_back' },
    ]);
    // pointer "/ids/N" và failed_ids cũng được hiểu
    const byPointer = problem422({ code: 'validation_failed', errors: [{ pointer: '/ids/2', code: 'not_found', message: 'nf' }], failed_ids: ['a'] });
    expect(normalizeBulkError(['a', 'b', 'c'], byPointer).map((r) => r.status)).toEqual(['error', 'skipped', 'error']);
  });

  it('TestJ_J2_wholeError: lỗi không theo id (403, mạng) → mọi dòng của lô lỗi', () => {
    const forbidden = new ApiError({ status: 403, problem: { type: 'x', title: 'Forbidden', status: 403, code: 'permission_denied' } });
    expect(normalizeBulkError(['a'], forbidden)).toEqual([{ id: 'a', status: 'error', code: 'permission_denied', message: 'Forbidden' }]);
    expect(normalizeBulkError(['a'], new TypeError('fetch failed'))[0]).toMatchObject({ code: 'network_error' });
  });

  it('TestJ_J2_perItem: 200 results[] → ok/error từng dòng; thiếu results (204) → tất cả ok', () => {
    expect(
      normalizeBulkSuccess(['a', 'b'], { results: [{ id: 'a', status: 'ok' }, { id: 'b', status: 'error', code: 'invalid_state_transition', message: 'm' }] }),
    ).toEqual([
      { id: 'a', status: 'ok', code: undefined, message: undefined },
      { id: 'b', status: 'error', code: 'invalid_state_transition', message: 'm' },
    ]);
    expect(normalizeBulkSuccess(['a'], undefined)).toEqual([{ id: 'a', status: 'ok' }]);
  });

  it('TestJ_J2_filter: chạy theo bộ lọc gửi filter (không ids); batch_too_large → error kèm count/max', async () => {
    const run = vi.fn(async (ctx: { ids: string[]; filter?: Record<string, string | string[]> }) => {
      expect(batchTarget(ctx)).toEqual({ filter: { status: 'active' } });
      return { results: [{ id: 'u1', status: 'ok' }, { id: 'u2', status: 'error', code: 'self_action_forbidden' }] };
    });
    const action = defineBulkAction({ id: 'f', label: 'F', supportsFilter: true, run });
    const s = await runBulk({ api, action, rows: [], getId: (r: { id: string }) => r.id, params: undefined, filter: { status: 'active' } });
    expect(s).toMatchObject({ ok: 1, failed: 1 });

    const tooLarge = defineBulkAction({
      id: 't',
      label: 'T',
      supportsFilter: true,
      run: async () => {
        throw problem422({ code: 'batch_too_large', count: 950, max: 200 });
      },
    });
    const s2 = await runBulk({ api, action: tooLarge, rows: [], getId: (r: { id: string }) => r.id, params: undefined, filter: { q: 'x' } });
    expect(s2.error).toEqual({ code: 'batch_too_large', message: 'Batch failed', count: 950, max: 200 });
    expect(batchTarget({ ids: ['a'] })).toEqual({ ids: ['a'] });
  });

  it('TestJ_J2_appliesTo_abort: bỏ dòng không áp dụng; dừng giữa chừng → lô sau "cancelled"', async () => {
    const ctrl = new AbortController();
    const action = defineBulkAction<{ id: string; ok: boolean }>({
      id: 'a',
      label: 'A',
      appliesTo: (r) => r.ok,
      run: async () => {
        ctrl.abort();
        return undefined;
      },
    });
    const data = [...rows(300).map((r) => ({ ...r, ok: true })), { id: 'no', ok: false }];
    const s = await runBulk({ api, action, rows: data, getId: (r) => r.id, params: undefined, signal: ctrl.signal });
    expect(s.items).toHaveLength(300);
    expect(s).toMatchObject({ ok: 200, skipped: 100 });
    expect(s.items[250]).toMatchObject({ code: 'cancelled' });
  });

  it('TestJ_J2_slot: slot list.bulkActions bắt buộc permission + tables, gom kèm moduleId', () => {
    const del = defineBulkAction({ id: 'del', tables: ['inventory.resources'], label: 'bulk.delete', permission: 'resource:archive', run: async () => undefined });
    const mod = defineModule({ id: 'inv', slots: { 'list.bulkActions': [del] } });
    expect(collectBulkActions([mod])).toEqual([expect.objectContaining({ id: 'del', moduleId: 'inv' })]);
    expect(() =>
      defineModule({ id: 'bad', slots: { 'list.bulkActions': [{ ...del, permission: undefined }] } }),
    ).toThrow(ModuleValidationError);
    expect(() => defineModule({ id: 'bad2', slots: { 'list.bulkActions': [{ ...del, tables: [] }] } })).toThrow(/tables/);
    expect(() => defineBulkAction({ id: '', label: 'x', run: async () => undefined })).toThrow();
  });
});
