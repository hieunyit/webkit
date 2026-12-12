// Typed client cho spec của module (D2): `paths` sinh bởi `npm run gen:api` từ plugins/inventory/api/inventory.openapi.yaml (`webkit-plugin sync`).
// Đường dẫn, query, body và kiểu trả về đều kiểm ở lúc biên dịch; dùng chung WebkitApiClient của shell (CSRF, retry 429).
import { useMemo } from 'react';
import { createTypedClient, useAuth, type TypedClient } from '@hieunyit/webkit-core';
import type { components, paths } from './schema';

export type Resource = components['schemas']['Resource'];

export function useInventoryApi(): TypedClient<paths> {
  const { api } = useAuth();
  return useMemo(() => createTypedClient<paths>(api), [api]);
}
