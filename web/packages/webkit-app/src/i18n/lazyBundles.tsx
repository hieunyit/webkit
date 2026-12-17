import React from 'react';
import { useTranslation } from 'react-i18next';

type I18nInstance = ReturnType<typeof useTranslation>['i18n'];

/** Bundle i18n nạp lười theo vùng (admin, home, settings...): chỉ tải khi vào route tương ứng. */
export type LazyBundleName = 'admin' | 'home' | 'settings' | 'bulk' | 'plugins' | 'reports';

const loaders: Record<LazyBundleName, () => Promise<[unknown, unknown]>> = {
  admin: () => Promise.all([import('./admin.vi.json'), import('./admin.en.json')]),
  home: () => Promise.all([import('./home.vi.json'), import('./home.en.json')]),
  settings: () => Promise.all([import('./settings.vi.json'), import('./settings.en.json')]),
  bulk: () => Promise.all([import('./bulk.vi.json'), import('./bulk.en.json')]),
  plugins: () => Promise.all([import('./plugins.vi.json'), import('./plugins.en.json')]),
  reports: () => Promise.all([import('./reports.vi.json'), import('./reports.en.json')]),
};

// Khoá theo i18n.store (react-i18next trả về wrapper mới ở mỗi lần render nên không dùng chính instance).
interface Entry {
  done: boolean;
  error?: unknown;
  promise: Promise<void>;
}
const state = new WeakMap<object, Map<LazyBundleName, Entry>>();

function load(i18n: I18nInstance, name: LazyBundleName) {
  let byName = state.get(i18n.store);
  if (!byName) state.set(i18n.store, (byName = new Map()));
  let entry = byName.get(name);
  if (!entry) {
    const e: Entry = { done: false, promise: Promise.resolve() };
    const namespace = name === 'reports' ? 'reports' : 'core';
    e.promise = loaders[name]()
      .then(([vi, en]) => {
        i18n.addResourceBundle('vi', namespace, (vi as { default: object }).default, true, true);
        i18n.addResourceBundle('en', namespace, (en as { default: object }).default, true, true);
        e.done = true;
      })
      .catch((err: unknown) => {
        e.error = err;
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
  if (entry.error !== undefined) {
    // Ném lỗi cho trang lỗi của route (có nút thử lại). Bỏ entry ở nhịp sau, vì React vẽ lại ngay một lần khi gặp lỗi:
    // bỏ luôn ở đây thì lần vẽ đó lại nạp và treo tiếp, thành vòng lặp tải không dừng khi chunk hỏng.
    setTimeout(() => state.get(i18n.store)?.delete(name));
    throw entry.error;
  }
  if (!entry.done) throw entry.promise;
  return <>{children}</>;
}
