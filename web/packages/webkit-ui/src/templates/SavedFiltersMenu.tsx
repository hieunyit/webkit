import React from 'react';
import { Bookmark, ChevronDown } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { SavedFilter } from '@hieunyit/webkit-core';
import { Button } from '../components/primitives';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '../components/DropdownMenu';

/** Dropdown "Bộ lọc đã lưu" (Radix DropdownMenu). Nạp lười từ ListPage để không tăng bundle ban đầu. */
export default function SavedFiltersMenu({
  filters,
  onApply,
}: {
  filters: SavedFilter[];
  onApply: (filter: SavedFilter) => void;
}) {
  const { t } = useTranslation('core');
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="outline" size="sm" aria-label={t('app.savedFilters')}>
          <Bookmark className="h-3.5 w-3.5" aria-hidden="true" />
          {t('app.savedFilters')}
          <ChevronDown className="h-3.5 w-3.5 text-[var(--wk-muted-fg)]" aria-hidden="true" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-56">
        {filters.map((f) => (
          <DropdownMenuItem key={f.id} onSelect={() => onApply(f)}>
            <span className="truncate">{f.name}</span>
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
