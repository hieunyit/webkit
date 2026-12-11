import React, { createContext, lazy, Suspense, useContext, useMemo } from 'react';
import { collectSlots } from '../modules/defineModule';
import type { PublicSlotName, SlotContribution, WebkitModule } from '../modules/types';
import { usePermissions } from '../permissions/PermissionContext';

export interface RegisteredSlotEntry extends SlotContribution {
  moduleId: string;
  LazyComponent: React.LazyExoticComponent<React.ComponentType<any>>;
}

type SlotMap = Record<PublicSlotName, RegisteredSlotEntry[]>;

const SlotContext = createContext<SlotMap | null>(null);

class SlotErrorBoundary extends React.Component<
  { slotId: string; children: React.ReactNode },
  { hasError: boolean }
> {
  constructor(props: { slotId: string; children: React.ReactNode }) {
    super(props);
    this.state = { hasError: false };
  }

  static getDerivedStateFromError(): { hasError: boolean } {
    return { hasError: true };
  }

  render() {
    if (this.state.hasError) {
      return (
        <div
          role="alert"
          className="rounded-md border border-[var(--wk-border)] p-3 text-sm text-[var(--wk-danger)]"
        >
          Widget unavailable ({this.props.slotId})
        </div>
      );
    }
    return this.props.children;
  }
}

export function SlotProvider({
  modules,
  children,
}: {
  modules: WebkitModule[];
  children: React.ReactNode;
}) {
  const slotMap = useMemo<SlotMap>(() => {
    const collected = collectSlots(modules);
    const out = {} as SlotMap;
    for (const [name, entries] of Object.entries(collected) as Array<
      [PublicSlotName, typeof collected[PublicSlotName]]
    >) {
      out[name] = entries.map((entry) => ({
        ...entry,
        LazyComponent: lazy(entry.component),
      }));
    }
    return out;
  }, [modules]);

  return <SlotContext.Provider value={slotMap}>{children}</SlotContext.Provider>;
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
      {entries.map((entry) => {
        const Comp = entry.LazyComponent;
        return (
          <SlotErrorBoundary key={`${entry.moduleId}:${entry.id}`} slotId={entry.id}>
            <Suspense fallback={fallback}>
              <Comp {...(slotProps ?? {})} />
            </Suspense>
          </SlotErrorBoundary>
        );
      })}
    </div>
  );
}
