import '@testing-library/jest-dom/vitest';
import { describe, expect, it } from 'vitest';
import { fireEvent, screen, waitFor } from '@testing-library/react';
import { renderModule } from '@hieunyit/webkit-testkit';
import inventory from '@webkit-plugin/inventory';

// Review of the attachments dialog: deleting asks first, a failed delete says why, only same-origin links are opened.
const RID = '01900000-0000-7000-8000-00000000a001';
const now = '2026-12-13T00:00:00Z';
const att = (id: string, filename: string, download_url: string) => ({
  id, resource_id: RID, filename, content_type: 'image/png', size: 10, sha256: 'x', created_at: now, download_url, download_expires_at: now,
});

async function open(del: () => unknown) {
  const r = renderModule(inventory, {
    path: '/resources',
    permissions: ['resource:read', 'resource:write'],
    api: {
      [`DELETE /resources/${RID}/attachments/a1`]: del,
      [`GET /resources/${RID}/attachments`]: {
        items: [
          att('a1', 'ok.png', '/api/v1/files/tok1'),
          att('a2', 'slash.png', '//evil.example/x'),
          att('a3', 'backslash.png', '/\\evil.example/x'),
          att('a4', 'script.png', 'javascript:alert(1)'),
        ],
      },
      'GET /resources': {
        items: [{ id: RID, name: 'srv', kind: 'server', status: 'active', labels: {}, version: 1, created_at: now, updated_at: now, owner_user_id: RID }],
      },
    },
  });
  fireEvent.click(await screen.findByRole('button', { name: /(files of|tệp của) srv/i }));
  await screen.findByText('ok.png');
  return r.api.calls;
}

describe('inventory attachments dialog', () => {
  it('links only same-origin downloads', async () => {
    await open(() => undefined);
    expect(screen.getByRole('link', { name: 'ok.png' })).toHaveAttribute('href', '/api/v1/files/tok1');
    for (const name of ['slash.png', 'backslash.png', 'script.png']) {
      expect(screen.getByText(name)).toBeInTheDocument();
      expect(screen.queryByRole('link', { name })).not.toBeInTheDocument();
    }
  });

  it('deletes only after confirmation and shows the error of a failed delete in the dialog', async () => {
    const calls = await open(
      () => new Response(JSON.stringify({ type: 'about:blank', title: 'x', status: 403, code: 'permission_denied' }), { status: 403, headers: { 'Content-Type': 'application/problem+json' } }),
    );
    const deletes = () => calls.filter((c) => c.method === 'DELETE').length;
    fireEvent.click(screen.getByRole('button', { name: /^(delete|xoá) ok\.png$/i }));
    const submit = await screen.findByTestId('wk-confirm-submit');
    expect(deletes()).toBe(0);
    fireEvent.click(submit);
    await waitFor(() => expect(deletes()).toBe(1));
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(screen.getByTestId('inventory-attachments')).toBeInTheDocument();
  });
});
