import { useEffect, useState, type MutableRefObject } from 'react';
import type { PaginationState, SortingState, Updater } from '@tanstack/react-table';

/** Sorting (server `orderBy` or local) and client-side pagination. */
export function useSortingPagination({
  clientSide,
  orderBy,
  onOrderByChange,
  pageSize,
  onPageSizeChange,
  searchValue,
  lastClicked,
}: {
  clientSide: boolean;
  orderBy: string | undefined;
  onOrderByChange: ((nextOrderBy: string) => void) | undefined;
  pageSize: number;
  onPageSizeChange: ((size: number) => void) | undefined;
  searchValue: string | undefined;
  /** Anchor of shift-selection; invalid once the visible rows change. */
  lastClicked: MutableRefObject<number | null>;
}) {
  const [localSorting, setLocalSorting] = useState<SortingState>([]);
  const [localPageIndex, setLocalPageIndex] = useState(0);
  const [localPageSize, setLocalPageSize] = useState(pageSize);
  const effectivePageSize = clientSide && !onPageSizeChange ? localPageSize : pageSize;
  const sortingState: SortingState = !clientSide && onOrderByChange
    ? orderBy
      ? [{ id: orderBy.startsWith('-') ? orderBy.slice(1) : orderBy, desc: orderBy.startsWith('-') }]
      : []
    : localSorting;

  useEffect(() => {
    if (!onPageSizeChange) setLocalPageSize(pageSize);
  }, [pageSize, onPageSizeChange]);
  useEffect(() => {
    setLocalPageIndex(0);
    lastClicked.current = null;
  }, [clientSide, searchValue, lastClicked]);

  const changeSorting = (updater: Updater<SortingState>) => {
    const next = typeof updater === 'function' ? updater(sortingState) : updater;
    if (!clientSide && onOrderByChange) {
      const first = next[0];
      onOrderByChange(first ? `${first.desc ? '-' : ''}${first.id}` : '');
      return;
    }
    setLocalSorting(next);
    setLocalPageIndex(0);
  };
  const changePagination = (updater: Updater<PaginationState>) => {
    if (!clientSide) return;
    const current = { pageIndex: localPageIndex, pageSize: effectivePageSize };
    const next = typeof updater === 'function' ? updater(current) : updater;
    setLocalPageIndex(next.pageIndex);
    if (next.pageSize !== effectivePageSize) {
      if (onPageSizeChange) onPageSizeChange(next.pageSize);
      else setLocalPageSize(next.pageSize);
    }
  };

  const toggleSort = (colId: string) => {
    if (!onOrderByChange) return;
    if (orderBy === colId) {
      onOrderByChange(`-${colId}`);
    } else if (orderBy === `-${colId}`) {
      onOrderByChange('');
    } else {
      onOrderByChange(colId);
    }
  };

  return { sortingState, localPageIndex, effectivePageSize, changeSorting, changePagination, toggleSort };
}
