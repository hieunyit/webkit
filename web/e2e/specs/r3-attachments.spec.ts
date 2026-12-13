import { expect, test } from '@playwright/test';
import { mockApi } from '../lib/mockApi';

// R3: tệp đính kèm của tài nguyên (plugin inventory) qua api.upload + UploadField, API giả lập.
const RID = '01900000-0000-7000-8000-00000000a001';
const PNG = Buffer.concat([Buffer.from('89504e470d0a1a0a', 'hex'), Buffer.alloc(512, 1)]);

test('tải lên có tiến độ, lỗi theo mã (file_type_not_allowed), xoá tệp', async ({ page, context }) => {
  await mockApi(context, { preAuthed: true });
  const items: Array<Record<string, unknown>> = [];
  const keys: string[] = [];
  const now = new Date().toISOString();
  await context.route('**/api/v1/resources**', async (route) => {
    const req = route.request();
    const p = new URL(req.url()).pathname.replace(/^\/api\/v1/, '');
    const m = req.method();
    const json = (body: unknown, status = 200) =>
      route.fulfill({ status, contentType: status >= 400 ? 'application/problem+json' : 'application/json', body: JSON.stringify(body) });
    if (p === '/resources' && m === 'GET') {
      return json({ items: [{ id: RID, name: 'srv-r3', kind: 'server', status: 'active', labels: { env: 'dev' }, version: 1, created_at: now, updated_at: now, owner_user_id: RID }] });
    }
    if (p === `/resources/${RID}/attachments` && m === 'GET') return json({ items });
    if (p === `/resources/${RID}/attachments` && m === 'POST') {
      keys.push(req.headers()['idempotency-key'] ?? '');
      expect(req.headers()['content-type']).toContain('multipart/form-data');
      const body = req.postDataBuffer()?.toString('latin1') ?? '';
      if (body.includes('filename="virus.exe"')) {
        return json({ type: 'about:blank', title: 'File type not allowed', status: 415, code: 'file_type_not_allowed' }, 415);
      }
      const a = { id: `att-${items.length + 1}`, resource_id: RID, filename: 'so-do.png', content_type: 'image/png', size: PNG.length, sha256: 'x', created_at: now, download_url: '/api/v1/files/tok1', download_expires_at: now };
      items.push(a);
      return json(a, 201);
    }
    if (p.startsWith(`/resources/${RID}/attachments/`) && m === 'DELETE') {
      items.splice(0, items.length);
      return route.fulfill({ status: 204 });
    }
    return route.fallback();
  });

  await page.goto('/resources');
  await page.getByRole('button', { name: 'Tệp của srv-r3' }).click();
  const dlg = page.getByTestId('inventory-attachments');
  await expect(dlg.getByText('Chưa có tệp nào.')).toBeVisible();
  const input = dlg.getByLabel('Thêm tệp (kéo thả hoặc chọn)');
  await input.setInputFiles({ name: 'so-do.png', mimeType: 'image/png', buffer: PNG });
  await expect(dlg.getByRole('link', { name: 'so-do.png' })).toHaveAttribute('href', '/api/v1/files/tok1');
  await expect(dlg.getByText('Đã tải lên so-do.png')).toBeAttached(); // aria-live

  await input.setInputFiles({ name: 'virus.exe', mimeType: 'application/octet-stream', buffer: Buffer.from('MZ') });
  await expect(dlg.getByRole('alert')).toHaveText('Loại file này không được phép.');
  // Thử lại giữ nguyên Idempotency-Key của lần gửi đầu.
  await dlg.getByRole('button', { name: 'Thử tải lên lại virus.exe' }).click();
  await expect.poll(() => keys.length).toBe(3);
  expect(keys[2]).toBe(keys[1]);
  expect(keys[1]).not.toBe(keys[0]);

  await dlg.getByRole('button', { name: 'Xoá so-do.png' }).click();
  await page.getByTestId('wk-confirm-submit').click();
  await expect(dlg.getByText('Chưa có tệp nào.')).toBeVisible();
});
