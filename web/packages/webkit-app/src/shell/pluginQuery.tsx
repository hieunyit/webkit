import React from 'react';
import { QueryClientProvider, type QueryClient } from '@tanstack/react-query';
import type { PluginScopeValue } from '@hieunyit/webkit-core';

/**
 * T4: mỗi plugin một QueryClient (dùng chung giữa route, slot và kết quả tìm kiếm của chính nó), nên `useQueryClient()`
 * trong plugin không đọc hay xoá được cache của lõi và của plugin khác. `clear` chạy cùng lúc với cache của lõi khi đổi phiên.
 */
export function createPluginQueryScope(ids: readonly string[], create: () => QueryClient): { scope: PluginScopeValue; clear: () => void } {
  const clients = new Map<string, QueryClient>();
  const clientFor = (id: string) => {
    let c = clients.get(id);
    if (!c) clients.set(id, (c = create()));
    return c;
  };
  return {
    scope: {
      isPlugin: (id) => ids.includes(id),
      Wrapper: ({ pluginId, children }) => <QueryClientProvider client={clientFor(pluginId)}>{children}</QueryClientProvider>,
    },
    clear: () => {
      for (const c of clients.values()) {
        void c.cancelQueries();
        c.clear();
      }
    },
  };
}
