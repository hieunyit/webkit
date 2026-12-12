import type { ScopeRef } from '@hieunyit/webkit-core';

/** ScopeRef (spec) -> chuỗi `<module>.<type>:<id>`; thiếu scope = global (undefined). */
export function formatScope(scope?: ScopeRef | null): string | undefined {
  return scope ? `${scope.module}.${scope.type}:${scope.id}` : undefined;
}

/** Chuỗi `<module>.<type>:<id>` -> ScopeInput của spec (đối ngược formatScope); sai dạng = null. */
export function parseScope(raw: string): { module: string; type: string; id: string } | null {
  const m = /^([^.:\s]+)\.([^.:\s]+):(\S+)$/.exec(raw.trim());
  return m ? { module: m[1]!, type: m[2]!, id: m[3]! } : null;
}
