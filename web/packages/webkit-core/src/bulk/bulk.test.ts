import { describe, expect, it, vi } from 'vitest';
import { ApiError } from '../api/errors';
import type { WebkitApiClient } from '../api/client';
import { defineModule, ModuleValidationError, collectBulkActions } from '../modules/defineModule';
import {
  BULK_CHUNK_SIZE,
  batchItems,
  chunkIds,
  collectPages,
  defineBulkAction,
  normalizeBulkError,
  normalizeBulkSuccess,
  rowVersion,
  runBulk,
} from './bulk';

const api = {} as WebkitApiClient;
const rows = (n: number) => Array.from({ length: n }, (_, i) => ({ id: `id${i}`, version: i + 1 }));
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

  it('TestM_4_items: action sửa đối tượng đã có gửi items [{id, version}] (version/etag của dòng); dòng thiếu version không được gửi', async () => {
    const sent: unknown[] = [];
    const action = defineBulkAction<{ id: string; version?: number; etag?: string }>({
      id: 'v',
      label: 'V',
      run: async (ctx) => {
        sent.push(batchItems(ctx));
        return { results: ctx.ids.map((id) => ({ id, status: 'ok' })) };
      },
    });
    const data = [{ id: 'a', version: 3 }, { id: 'b', etag: '"v7"' }, { id: 'c' }];
    const s = await runBulk({ api, action, rows: data, getId: (r) => r.id, params: undefined });
    expect(sent).toEqual([{ items: [{ id: 'a', version: 3 }, { id: 'b', version: 7 }] }]);
    expect(s).toMatchObject({ ok: 2, failed: 1 });
    expect(s.items.find((i) => i.id === 'c')).toEqual({ id: 'c', status: 'error', code: 'if_match_required' });
    expect(rowVersion({ etag: 'W/"v12"' })).toBe(12);
    expect(rowVersion({ version: 0 })).toBeUndefined();
    expect(rowVersion({ etag: 'v12' })).toBeUndefined();

    // versioned: false (tạo mới, vd. thêm thành viên): gửi ids, không cần version.
    const ids: string[][] = [];
    const create = defineBulkAction<{ id: string }>({ id: 'c', label: 'C', versioned: false, run: async (ctx) => void ids.push(ctx.ids) });
    expect((await runBulk({ api, action: create, rows: [{ id: 'x' }], getId: (r) => r.id, params: undefined })).ok).toBe(1);
    expect(ids).toEqual([['x']]);
  });

  it('TestM_4_stale: precondition_failed theo dòng (all_or_nothing rollback), 428 cả request → mọi dòng if_match_required', () => {
    const stale = problem422({ errors: [{ id: 'b', code: 'precondition_failed', message: 'Dữ liệu đã bị thay đổi, hãy tải lại' }] });
    expect(normalizeBulkError(['a', 'b'], stale)).toEqual([
      { id: 'a', status: 'skipped', code: 'rolled_back' },
      { id: 'b', status: 'error', code: 'etag_mismatch', message: 'Dữ liệu đã bị thay đổi, hãy tải lại' }, // O2: alias cũ → etag_mismatch
    ]);
    const missing = new ApiError({ status: 428, problem: { type: 'x', title: 'Thiếu If-Match', status: 428, code: 'if_match_required' } });
    expect(normalizeBulkError(['a', 'b'], missing).map((r) => r.code)).toEqual(['if_match_required', 'if_match_required']);
  });

  it('TestM_4_collectPages: "chọn tất cả" tải qua danh sách theo page_token, dừng ở max và báo tổng', async () => {
    const pages: Record<string, { items: { id: string }[]; next_page_token?: string; total_size?: number }> = {
      '': { items: rows(200), next_page_token: 't2', total_size: 450 },
      t2: { items: rows(200), next_page_token: 't3', total_size: 450 },
      t3: { items: rows(50), total_size: 450 },
    };
    const fetchPage = vi.fn(async (tok?: string) => pages[tok ?? '']!);
    expect(await collectPages(fetchPage, 1000)).toMatchObject({ total: 450 });
    expect((await collectPages(fetchPage, 1000)).rows).toHaveLength(450);
    fetchPage.mockClear();
    const capped = await collectPages(fetchPage, 300);
    expect(capped.rows).toHaveLength(300);
    expect(capped.total).toBe(450);
    expect(fetchPage).toHaveBeenCalledTimes(2);
    // Không có total_size: tổng vượt max khi còn trang.
    const noTotal = await collectPages(async (tok) => (tok ? { items: rows(5) } : { items: rows(5), next_page_token: 'x' }), 4);
    expect(noTotal.total).toBeGreaterThan(4);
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
