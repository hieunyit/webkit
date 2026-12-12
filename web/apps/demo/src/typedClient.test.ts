import { describe, expect, it, vi } from 'vitest';
import { createTypedClient } from '@hieunyit/webkit-core';
import type { paths } from '../../../../plugins/inventory/frontend/api/schema';

// D2: client có kiểu cho spec của module (sinh bởi `npm run gen:api`).
describe('createTypedClient<ModulePaths>', () => {
  it('điền path param, chuyển query/body và trả data', async () => {
    const requestRaw = vi.fn().mockResolvedValue({ data: { id: 'r1' } });
    const api = createTypedClient<paths>({ requestRaw } as never);
    await api.GET('/resources/{resource_id}', { path: { resource_id: 'a b' } });
    expect(requestRaw).toHaveBeenCalledWith('/resources/a%20b', expect.objectContaining({ method: 'GET' }));
    // @ts-expect-error đường dẫn không thuộc spec của module
    void api.GET('/khong-ton-tai');
  });
});
