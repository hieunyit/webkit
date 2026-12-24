import { QueryClient } from '@tanstack/react-query';
import type { createWebkitI18n } from '@hieunyit/webkit-core';
import { createMutationCache, type ErrorSink } from '../lib/mutationErrors';

export function createQueryClientFactory(i18n: ReturnType<typeof createWebkitI18n>, errorSink: ErrorSink) {
  return () =>
    new QueryClient({
      mutationCache: createMutationCache(errorSink, {
        conflictMessage: () => i18n.t('errors.conflict412Toast', { ns: 'core' }),
        translate: (key, opts) => String(i18n.t(key, { ns: 'core', ...opts } as never)),
      }),
      defaultOptions: {
        queries: {
          retry: false,
          refetchOnWindowFocus: false,
          // Reuse freshly loaded page data during quick tab/route changes. Mutations still invalidate their keys;
          // queries with an explicit staleTime keep their own freshness policy.
          staleTime: 5_000,
        },
      },
    });
}
