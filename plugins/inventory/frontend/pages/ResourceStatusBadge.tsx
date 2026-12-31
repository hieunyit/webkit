import React from 'react';
import { useTranslation } from 'react-i18next';
import { Badge } from '@hieunyit/webkit-ui';
import type { Resource } from '../api/client';

export function ResourceStatusBadge({ status }: { status: Resource['status'] }) {
  const { t } = useTranslation('inventory');
  return <Badge variant={status === 'active' ? 'success' : 'default'}>{t(`status.${status}`)}</Badge>;
}
