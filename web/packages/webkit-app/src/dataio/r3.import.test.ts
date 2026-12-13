import { describe, expect, it } from 'vitest';
import { createApiClient } from '@hieunyit/webkit-core';
import { waitImport, waitImportCommit } from './api';

function client(statuses: string[]) {
  let n = 0;
  const fetchImpl = (async () =>
    new Response(JSON.stringify({ id: 'i', status: statuses[Math.min(n++, statuses.length - 1)] }), {
      headers: { 'Content-Type': 'application/json' },
    })) as unknown as typeof fetch;
  return createApiClient({ fetchImpl });
}

describe('R3 external review #7: polling an import', () => {
  const delaysMs = [1];

  it('"ready" ends the validation but not the commit', async () => {
    expect((await waitImport(client(['validating', 'ready', 'succeeded']), 'i', { delaysMs })).status).toBe('ready');
    expect((await waitImportCommit(client(['ready', 'committing', 'succeeded']), 'i', { delaysMs })).status).toBe('succeeded');
    expect((await waitImportCommit(client(['committing', 'failed']), 'i', { delaysMs })).status).toBe('failed');
  });

  it('stops while waiting between two polls when aborted', async () => {
    const ac = new AbortController();
    const p = waitImportCommit(client(['committing']), 'i', { delaysMs: [60_000], signal: ac.signal });
    setTimeout(() => ac.abort(), 20);
    await expect(p).rejects.toMatchObject({ name: 'AbortError' });
  });
});
