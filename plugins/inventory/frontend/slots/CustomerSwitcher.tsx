import React from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { useAuth } from '@hieunyit/webkit-core';
import { Select } from '@hieunyit/webkit-ui';

const SCOPE_PREFIX = 'inventory.customer:';

interface ScopeRef {
  module: string;
  type: string;
  id: string;
  name: string;
}

/**
 * Top-bar customer switcher. Its options are the customers the user holds a role on (scoped role bindings, from
 * GET /me/permissions), so every choice is a real scope the API accepts. With none (system-wide users, most
 * installs) there is nothing to choose and the switcher is not shown.
 */
export default function CustomerSwitcher() {
  const { t } = useTranslation('inventory');
  const { api, scope, setScope } = useAuth();
  const customers = useQuery({
    queryKey: ['inventory', 'customer-scopes'],
    staleTime: 5 * 60_000,
    queryFn: async () => {
      const res = (await api.get('/me/permissions')) as { sources?: { scope?: ScopeRef | null }[] };
      const byID = new Map<string, string>();
      for (const s of res.sources ?? []) {
        if (s.scope?.module === 'inventory' && s.scope.type === 'customer') byID.set(s.scope.id, s.scope.name || s.scope.id);
      }
      return [...byID].map(([id, name]) => ({ value: SCOPE_PREFIX + id, name })).sort((a, b) => a.name.localeCompare(b.name));
    },
  });
  const options = customers.data ?? [];
  // A scope chosen earlier but no longer granted stays listed, so the select never shows a value it does not have.
  if (scope?.startsWith(SCOPE_PREFIX) && !options.some((o) => o.value === scope)) {
    options.push({ value: scope, name: scope.slice(SCOPE_PREFIX.length, SCOPE_PREFIX.length + 8) });
  }
  if (options.length === 0) return null;

  return (
    <Select
      aria-label={t('resources.scopeLabel')}
      data-testid="inventory-context-switcher"
      value={scope ?? ''}
      onChange={(e) => setScope(e.target.value || null)}
      className="h-8 w-44 text-[length:var(--wk-text-xs)]"
    >
      <option value="">{t('resources.customerAll')}</option>
      {options.map((o) => (
        <option key={o.value} value={o.value}>
          {o.name}
        </option>
      ))}
    </Select>
  );
}
