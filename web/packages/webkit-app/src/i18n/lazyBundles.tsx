import React from 'react';
import { useTranslation } from 'react-i18next';

type I18nInstance = ReturnType<typeof useTranslation>['i18n'];

/** Bundle i18n nạp lười theo vùng (admin, settings): chỉ tải khi vào route tương ứng. */
export type LazyBundleName = 'admin' | 'settings' | 'bulk' | 'plugins';

const loaders: Record<LazyBundleName, () => Promise<[unknown, unknown]>> = {
  admin: () => Promise.all([import('./admin.vi.json'), import('./admin.en.json')]),
  settings: () => Promise.all([import('./settings.vi.json'), import('./settings.en.json')]),
  bulk: () => Promise.all([import('./bulk.vi.json'), import('./bulk.en.json')]),
  plugins: () => Promise.all([import('./plugins.vi.json'), import('./plugins.en.json')]),
};

// Khoá theo i18n.store (react-i18next trả về wrapper mới ở mỗi lần render nên không dùng chính instance).
const state = new WeakMap<object, Map<LazyBundleName, { done: boolean; promise: Promise<void> }>>();

function load(i18n: I18nInstance, name: LazyBundleName) {
  let byName = state.get(i18n.store);
  if (!byName) state.set(i18n.store, (byName = new Map()));
  let entry = byName.get(name);
  if (!entry) {
    const e = { done: false, promise: Promise.resolve() };
    e.promise = loaders[name]().then(([vi, en]) => {
      i18n.addResourceBundle('vi', 'core', (vi as { default: object }).default, true, true);
      i18n.addResourceBundle('en', 'core', (en as { default: object }).default, true, true);
      e.done = true;
    });
    byName.set(name, e);
    entry = e;
  }
  return entry;
}

/** Treo (Suspense) tới khi bundle sẵn sàng, nên không bao giờ lộ key thô. */
export function RequireBundle({ name, children }: { name: LazyBundleName; children: React.ReactNode }) {
  const { i18n } = useTranslation();
  const entry = load(i18n, name);
  if (!entry.done) throw entry.promise;
  return <>{children}</>;
}
