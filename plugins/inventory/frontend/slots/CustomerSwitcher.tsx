import React from 'react';
import { useTranslation } from 'react-i18next';
import { useAuth } from '@hieunyit/webkit-core';
import { Select } from '@hieunyit/webkit-ui';

export default function CustomerSwitcher() {
  const { t } = useTranslation('inventory');
  const { scope, setScope } = useAuth();

  return (
    <Select
      aria-label={t('resources.scopeLabel')}
      data-testid="inventory-context-switcher"
      value={scope ?? ''}
      onChange={(e) => setScope(e.target.value || null)}
      className="h-8 w-44 text-[length:var(--wk-text-xs)]"
    >
      <option value="">{t('resources.customerAll')}</option>
      <option value="inventory.customer:acme">ACME Corp</option>
      <option value="inventory.customer:globex">Globex Ltd</option>
    </Select>
  );
}
