import { describe, expect, it } from 'vitest';
import { drillTargets } from './drill';
import type { Dataset, SourceResult } from './types';

const audit = {
  id: 'core.audit_daily',
  drill_down: {
    path: '/admin/security',
    query: { tab: 'audit' },
    params: [
      { param: 'module', dimension: 'module' },
      { param: 'result', dimension: 'result' },
      { param: 'from', dimension: 'day' },
      { param: 'to', dimension: 'day' },
    ],
    from_param: 'from',
    to_param: 'to',
  },
} as unknown as Dataset;

const result = (dims: string[], rows: (string | number | null)[][]): SourceResult =>
  ({
    dataset_id: 'core.audit_daily',
    start_at: '2026-11-18T00:00:00Z',
    end_at: '2026-12-18T00:00:00Z',
    columns: [...dims.map((name) => ({ name, type: 'string', role: 'dimension' })), { name: 'count', type: 'integer', role: 'metric' }],
    rows,
  }) as unknown as SourceResult;

describe('drill-down targets', () => {
  it('maps the row and passes the exact UTC window [from, to) with an end-exclusive `to`', () => {
    const at = drillTargets(audit, { query: {} }, result(['module', 'result'], [['auth', 'failure', 4]]));
    expect(at?.(0)).toEqual({
      to: '/admin/security',
      search: { tab: 'audit', from: '2026-11-18T00:00:00.000Z', to: '2026-12-18T00:00:00.000Z', module: 'auth', result: 'failure' },
    });
  });

  it('a day row narrows the window to the exact UTC day (not local dates)', () => {
    const at = drillTargets(audit, { query: {} }, result(['day'], [['2026-12-01', 9]]));
    expect(at?.(0)?.search).toMatchObject({ from: '2026-12-01T00:00:00.000Z', to: '2026-12-02T00:00:00.000Z' });
  });

  it('D1: a day row of a sub-day report window keeps the intersection, not the whole day', () => {
    const res = { ...result(['day'], [['2026-12-01', 9], ['2026-12-02', 1]]), start_at: '2026-12-01T12:00:00Z', end_at: '2026-12-01T15:00:00Z' };
    const at = drillTargets(audit, { query: {} }, res);
    expect(at?.(0)?.search).toMatchObject({ from: '2026-12-01T12:00:00.000Z', to: '2026-12-01T15:00:00.000Z' });
    // a bucket outside the window has nothing to show
    expect(at?.(1)).toBeUndefined();
  });

  it('a window ending mid-day clips the last day bucket', () => {
    const res = { ...result(['day'], [['2026-12-01', 9]]), start_at: '2026-11-30T00:00:00Z', end_at: '2026-12-01T06:00:00Z' };
    expect(drillTargets(audit, { query: {} }, res)?.(0)?.search).toMatchObject({ from: '2026-12-01T00:00:00.000Z', to: '2026-12-01T06:00:00.000Z' });
  });

  it('keeps single-value filters of the source and of the dashboard, skipping the ones the source ignored', () => {
    const res = { ...result(['module'], [['auth', 1]]), ignored_filters: ['kind'] };
    const at = drillTargets(audit, { query: { filters: [{ field: 'result', op: 'eq', values: ['denied'] }] } }, res, [
      { field: 'kind', values: ['database'] },
    ]);
    expect(at?.(0)?.search).toMatchObject({ result: 'denied', module: 'auth' });
  });

  it('no link when the page would list more than the row', () => {
    // a dimension the page cannot filter on
    expect(drillTargets(audit, { query: {} }, result(['action'], [['user.login', 1]]))).toBeUndefined();
    // a multi-value or non-eq filter
    expect(drillTargets(audit, { query: { filters: [{ field: 'result', op: 'in', values: ['denied', 'failure'] }] } }, result(['module'], [['auth', 1]]))).toBeUndefined();
    expect(drillTargets(audit, { query: { filters: [{ field: 'result', op: 'ne', values: ['success'] }] } }, result(['module'], [['auth', 1]]))).toBeUndefined();
    // conflicting filters on one field
    expect(
      drillTargets(audit, { query: { filters: [{ field: 'result', op: 'eq', values: ['denied'] }] } }, result(['module'], [['auth', 1]]), [
        { field: 'result', values: ['success'] },
      ]),
    ).toBeUndefined();
    // no drill-down declared, or a refused source
    expect(drillTargets({ id: 'x' } as Dataset, { query: {} }, result(['module'], [['auth', 1]]))).toBeUndefined();
    expect(drillTargets(audit, { query: {} }, { dataset_id: 'core.audit_daily', error: { code: 'permission_denied' } } as SourceResult)).toBeUndefined();
    // an empty dimension value
    expect(drillTargets(audit, { query: {} }, result(['module'], [[null, 1]]))?.(0)).toBeUndefined();
  });
});
