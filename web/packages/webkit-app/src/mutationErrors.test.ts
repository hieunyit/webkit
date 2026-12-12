import { describe, expect, it, vi } from 'vitest';
import { QueryClient } from '@tanstack/react-query';
import { ApiError, createWebkitI18n } from '@hieunyit/webkit-core';
import { createMutationCache } from './lib/mutationErrors';

const problem = (status: number, detail: string) =>
  new ApiError({ status, problem: { type: 't', title: 'T', status, code: 'internal', detail } as never });

async function run(opts: { error: unknown; onError?: () => void; silent?: boolean }) {
  const notify = vi.fn();
  const qc = new QueryClient({ mutationCache: createMutationCache({ current: notify }) });
  await qc
    .getMutationCache()
    .build(qc, {
      mutationFn: () => Promise.reject(opts.error),
      onError: opts.onError,
      meta: opts.silent ? { silent: true } : undefined,
    })
    .execute(undefined)
    .catch(() => undefined);
  return notify;
}

describe('mutation error handling (one toast path)', () => {
  it('TestO_D_toastsLocalizedCodeWithEnglishDetailAsSecondary', async () => {
    // O2: API chỉ trả tiếng Anh; thông điệp chính dịch từ code, detail chỉ là dòng phụ.
    createWebkitI18n('vi');
    expect(await run({ error: problem(409, 'Something exploded') })).toHaveBeenCalledWith(
      'Có lỗi phía máy chủ. Hãy thử lại sau.',
      'Something exploded',
    );
  });
  it('skips mutations that handle their own error or are silent', async () => {
    expect(await run({ error: problem(422, 'x'), onError: () => undefined })).not.toHaveBeenCalled();
    expect(await run({ error: problem(422, 'x'), silent: true })).not.toHaveBeenCalled();
  });
  it('skips errors that already have an overlay (401/429/503)', async () => {
    for (const s of [401, 429, 503]) expect(await run({ error: problem(s, 'x') })).not.toHaveBeenCalled();
  });
});
