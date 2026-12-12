import type { BulkActionContribution } from '../bulk/bulk';
import {
  BULK_ACTIONS_SLOT,
  PUBLIC_SLOTS,
  RESERVED_ROUTE_PREFIXES,
  type PublicSlotName,
  type WebkitModule,
  type WebkitModuleDefinition,
} from './types';

const MODULE_ID_RE = /^[a-z][a-z0-9_-]{0,62}$/;
const VALID_SLOT_SET = new Set<string>(PUBLIC_SLOTS);

export class ModuleValidationError extends Error {
  constructor(message: string) {
    super(message);
    this.name = 'ModuleValidationError';
  }
}

function assertPermissionDeclared(
  moduleId: string,
  what: string,
  d: { permission?: unknown; public?: unknown },
): void {
  const hasPerm = typeof d.permission === 'string' && d.permission.length > 0;
  if (hasPerm === (d.public === true)) {
    throw new ModuleValidationError(
      hasPerm
        ? `Module "${moduleId}" ${what}: khai báo cả "permission" và "public: true" — chỉ chọn một`
        : `Module "${moduleId}" ${what}: thiếu quyền. Khai báo "permission: 'x:y'" hoặc "public: true" (bắt buộc ở cả route và nav)`,
    );
  }
}

export function assertModulePermissions(mod: WebkitModuleDefinition): void {
  for (const r of mod.routes ?? []) assertPermissionDeclared(mod.id, `route "${r.path}"`, r);
  for (const n of mod.nav ?? []) assertPermissionDeclared(mod.id, `nav "${n.to}"`, n);
}

function assertBulkActions(moduleId: string, actions: BulkActionContribution[]): void {
  const seen = new Set<string>();
  for (const a of actions) {
    const where = `Module "${moduleId}" bulk action "${a?.id ?? '?'}"`;
    if (!a || typeof a.id !== 'string' || !a.id) throw new ModuleValidationError(`Module "${moduleId}" bulk action thiếu id`);
    if (seen.has(a.id)) throw new ModuleValidationError(`${where}: id trùng`);
    seen.add(a.id);
    if (typeof a.run !== 'function') throw new ModuleValidationError(`${where}: run phải là hàm`);
    if (typeof a.permission !== 'string' || !a.permission) {
      throw new ModuleValidationError(`${where}: thiếu permission (action hàng loạt luôn phải khai quyền)`);
    }
    if (!Array.isArray(a.tables) || a.tables.length === 0) {
      throw new ModuleValidationError(`${where}: thiếu tables (tableId của DataTable)`);
    }
  }
}

/** Action hàng loạt từ mọi module, kèm moduleId (namespace i18n của nhãn). */
export function collectBulkActions(modules: WebkitModule[]): Array<BulkActionContribution & { moduleId: string }> {
  const out: Array<BulkActionContribution & { moduleId: string }> = [];
  for (const mod of modules) {
    for (const a of mod.slots[BULK_ACTIONS_SLOT] ?? []) out.push({ ...a, moduleId: mod.id });
  }
  return out;
}

export function defineModule(def: WebkitModuleDefinition): WebkitModule {
  if (!MODULE_ID_RE.test(def.id)) {
    throw new ModuleValidationError(
      `Invalid module id "${def.id}". Must match ${MODULE_ID_RE.source}`,
    );
  }

  assertModulePermissions(def);
  const routes = def.routes ?? [];
  for (const r of routes) {
    if (!r.path.startsWith('/')) {
      throw new ModuleValidationError(
        `Module "${def.id}" route "${r.path}" must start with "/"`,
      );
    }
    for (const prefix of RESERVED_ROUTE_PREFIXES) {
      if (r.path === prefix || r.path.startsWith(`${prefix}/`)) {
        throw new ModuleValidationError(
          `Module "${def.id}" cannot register reserved route prefix "${prefix}" (got "${r.path}")`,
        );
      }
    }
    if (typeof r.page !== 'function') {
      throw new ModuleValidationError(
        `Module "${def.id}" route "${r.path}" page must be a lazy loader function () => import(...)`,
      );
    }
  }

  const slots: WebkitModule['slots'] = { ...(def.slots ?? {}) };
  for (const slotName of Object.keys(slots)) {
    if (slotName === BULK_ACTIONS_SLOT) {
      assertBulkActions(def.id, slots[BULK_ACTIONS_SLOT] ?? []);
      continue;
    }
    if (!VALID_SLOT_SET.has(slotName)) {
      throw new ModuleValidationError(
        `Module "${def.id}" targets unknown slot "${slotName}"`,
      );
    }
  }

  if (def.contextSwitcher) {
    const existing = slots['topbar.context'] ?? [];
    slots['topbar.context'] = [
      ...existing,
      { id: `${def.id}:context-switcher`, component: def.contextSwitcher },
    ];
  }

  return Object.freeze({
    ...def,
    __webkitModule: true as const,
    routes,
    nav: def.nav ?? [],
    slots,
  });
}

/**
 * Khoá so sánh route: bỏ `/` cuối và coi mọi tham số (`$id`, `:id`, `{id}`) là như nhau,
 * vì `/resources/$id` và `/resources/$rid` khớp cùng URL trong router.
 */
export function routeConflictKey(path: string): string {
  const trimmed = path.replace(/\/+$/, '') || '/';
  return trimmed
    .split('/')
    .map((seg) => (/^(\$|:)[^/]*$|^\{[^}]*\}$/.test(seg) ? '$' : seg))
    .join('/');
}

export function validateModules(modules: WebkitModule[]): void {
  const seenIds = new Set<string>();
  const seenRoutes = new Map<string, { module: string; path: string }>();
  let contextSwitcherOwner: string | null = null;

  for (const mod of modules) {
    if (seenIds.has(mod.id)) {
      throw new ModuleValidationError(`Duplicate module id "${mod.id}"`);
    }
    seenIds.add(mod.id);
    assertModulePermissions(mod);

    for (const route of mod.routes) {
      const key = routeConflictKey(route.path);
      if (key === '/') {
        throw new ModuleValidationError(`Module "${mod.id}" cannot register "/" (home page belongs to the shell)`);
      }
      const owner = seenRoutes.get(key);
      if (owner) {
        throw new ModuleValidationError(
          owner.module === mod.id
            ? `Duplicate route path "${route.path}" declared twice by module "${mod.id}" (conflicts with "${owner.path}")`
            : `Duplicate route path "${route.path}" declared by modules "${owner.module}" ("${owner.path}") and "${mod.id}"`,
        );
      }
      seenRoutes.set(key, { module: mod.id, path: route.path });
    }

    const contextSlots = mod.slots['topbar.context'];
    if (contextSlots && contextSlots.length > 0) {
      if (contextSwitcherOwner && contextSwitcherOwner !== mod.id) {
        throw new ModuleValidationError(
          `Slot "topbar.context" can only be provided by one module (conflict between "${contextSwitcherOwner}" and "${mod.id}")`,
        );
      }
      if (contextSlots.length > 1) {
        throw new ModuleValidationError(
          `Module "${mod.id}" registered multiple entries in "topbar.context"`,
        );
      }
      contextSwitcherOwner = mod.id;
    }
  }
}

export function collectSlots(modules: WebkitModule[]): Record<PublicSlotName, Array<{ moduleId: string } & NonNullable<WebkitModule['slots'][PublicSlotName]>[number]>> {
  const result = {} as Record<
    PublicSlotName,
    Array<{ moduleId: string } & NonNullable<WebkitModule['slots'][PublicSlotName]>[number]>
  >;
  for (const name of PUBLIC_SLOTS) {
    result[name] = [];
  }
  for (const mod of modules) {
    for (const name of PUBLIC_SLOTS) {
      const entries = mod.slots[name];
      if (!entries) continue;
      for (const entry of entries) {
        result[name].push({ ...entry, moduleId: mod.id });
      }
    }
  }
  for (const name of PUBLIC_SLOTS) {
    result[name].sort((a, b) => (a.order ?? 100) - (b.order ?? 100));
  }
  return result;
}
