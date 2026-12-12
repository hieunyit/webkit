import React, { createContext, useContext, useMemo } from 'react';
import { PluginSurface } from './PluginBoundary';
import { collectBulkActions, collectSlots } from '../modules/defineModule';
import type { BulkActionContribution } from '../bulk/bulk';
import type { PublicSlotName, SlotContribution, WebkitModule } from '../modules/types';
import { usePermissions } from '../permissions/PermissionContext';

export interface RegisteredSlotEntry extends SlotContribution {
  moduleId: string;
}

type SlotMap = Record<PublicSlotName, RegisteredSlotEntry[]>;

const SlotContext = createContext<SlotMap | null>(null);

export type RegisteredBulkAction = BulkActionContribution & { moduleId: string };
const BulkSlotContext = createContext<RegisteredBulkAction[]>([]);

export function SlotProvider({
  modules,
  children,
}: {
  modules: WebkitModule[];
  children: React.ReactNode;
}) {
  const slotMap = useMemo<SlotMap>(() => collectSlots(modules), [modules]);

  const bulk = useMemo(() => collectBulkActions(modules), [modules]);

  return (
    <SlotContext.Provider value={slotMap}>
      <BulkSlotContext.Provider value={bulk}>{children}</BulkSlotContext.Provider>
    </SlotContext.Provider>
  );
}

/**
 * Action hàng loạt module góp qua slot `list.bulkActions` cho bảng `tableId`.
 * KHÔNG lọc theo quyền: bảng hiện nút bị vô hiệu kèm lý do khi thiếu quyền.
 */
export function useBulkActionSlot(tableId: string): RegisteredBulkAction[] {
  const all = useContext(BulkSlotContext);
  return useMemo(() => all.filter((a) => a.tables.includes(tableId)), [all, tableId]);
}

export function useSlot(name: PublicSlotName): RegisteredSlotEntry[] {
  const ctx = useContext(SlotContext);
  const { hasPermission } = usePermissions();
  return useMemo(() => {
    if (!ctx) return [];
    return (ctx[name] ?? []).filter((entry) => hasPermission(entry.permission));
  }, [ctx, name, hasPermission]);
}

export interface SlotProps {
  name: PublicSlotName;
  slotProps?: Record<string, unknown>;
  fallback?: React.ReactNode;
  className?: string;
  /** Slot dạng tab: chỉ render entry có id này (các tab còn lại không được mount/tải). */
  onlyId?: string;
}

export function Slot({ name, slotProps, fallback = null, className, onlyId }: SlotProps) {
  const all = useSlot(name);
  const entries = onlyId === undefined ? all : all.filter((e) => e.id === onlyId);
  if (entries.length === 0) return null;

  return (
    <div data-slot={name} className={className}>
      {entries.map((entry) => (
        // 1.9.5: mỗi slot/widget có ranh giới lỗi riêng ("Plugin X gặp lỗi" + thử lại), không kéo sập trang.
        <PluginSurface
          key={`${entry.moduleId}:${entry.id}`}
          pluginId={entry.moduleId}
          loader={entry.component}
          props={slotProps}
          fallback={fallback}
        />
      ))}
    </div>
  );
}
