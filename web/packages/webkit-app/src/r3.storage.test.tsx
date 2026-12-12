import { describe, expect, it } from 'vitest';
import { diffCapabilities } from './pages/admin/plugins/capabilities';

describe('R3 storage capability in the approval diff', () => {
  it('shows a new or raised storage quota', () => {
    const before = { routes: ['/a'] } as never;
    const after = { routes: ['/a'], storage: { quota_mb: 100, max_object_mb: 10, max_objects: 0 } } as never;
    expect(diffCapabilities(before, after)).toEqual([
      { kind: 'storage', added: ['quota 100 MB · max object 10 MB · max objects core default'], removed: [] },
    ]);
    const raised = { routes: ['/a'], storage: { quota_mb: 500, max_object_mb: 10, max_objects: 0 } } as never;
    const d = diffCapabilities(after, raised);
    expect(d).toHaveLength(1);
    expect(d[0]?.added[0]).toContain('quota 500 MB');
    expect(d[0]?.removed[0]).toContain('quota 100 MB');
  });
});
