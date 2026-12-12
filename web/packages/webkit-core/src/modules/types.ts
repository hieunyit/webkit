import type { ComponentType } from 'react';
import type { SearchResultItem } from '../api/types';
import type { BulkActionContribution } from '../bulk/bulk';

export const PUBLIC_SLOTS = [
  'topbar.actions',
  'topbar.context',
  'home.widgets',
  'user.detail.tabs',
  'settings.personal.tabs',
  'settings.system.sections',
] as const;

export type PublicSlotName = (typeof PUBLIC_SLOTS)[number];

/** Slot dữ liệu (không phải component): action hàng loạt module góp vào DataTable theo `tables` (tableId). */
export const BULK_ACTIONS_SLOT = 'list.bulkActions' as const;

export const RESERVED_ROUTE_PREFIXES = [
  '/login',
  '/settings',
  '/admin',
  '/inbox',
  '/forgot',
  '/reset',
  '/invite',
  '/reactivate',
  '/email',
  '/session-expired',
] as const;

export type LazyComponentLoader<P = Record<string, unknown>> = () => Promise<{
  default: ComponentType<P>;
}>;

/**
 * Quyền BẮT BUỘC khai báo (đặc tả 4.2): hoặc `permission: 'x:y'`, hoặc tường minh `public: true`
 * (mọi người dùng đã đăng nhập). Thiếu cả hai là lỗi biên dịch TS và lỗi lúc defineModule/createApp.
 */
export type PermissionDeclaration =
  | { permission: string; public?: false }
  | { public: true; permission?: undefined };

export type ModuleRouteDefinition = {
  path: string;
  page: LazyComponentLoader<any>;
  title?: string;
} & PermissionDeclaration;

export type ModuleNavItem = {
  section: 'main' | 'admin';
  label: string;
  icon?: string;
  to: string;
  order?: number;
} & PermissionDeclaration;

export interface SlotContribution {
  id: string;
  component: LazyComponentLoader<any>;
  title?: string;
  order?: number;
  permission?: string;
}

export type ModuleSlotsMap = Partial<Record<PublicSlotName, SlotContribution[]>> & {
  /** Action hàng loạt cho bảng (khai bằng `defineBulkAction({ tables: ['inventory.resources'], ... })`). */
  'list.bulkActions'?: BulkActionContribution[];
};

export interface SearchResultRenderProps {
  item: SearchResultItem;
  onSelect: () => void;
}

export interface ModuleI18nLoaders {
  vi?: () => Promise<{ default: Record<string, unknown> }>;
  en?: () => Promise<{ default: Record<string, unknown> }>;
}

export interface WebkitModuleDefinition {
  id: string;
  routes?: ModuleRouteDefinition[];
  nav?: ModuleNavItem[];
  slots?: ModuleSlotsMap;
  contextSwitcher?: LazyComponentLoader<any>;
  /** Icon riêng của module, tra theo `nav[].icon`; ghi đè/bổ sung bộ icon mặc định của shell. */
  icons?: Record<string, ComponentType<{ className?: string }>>;
  search?: {
    renderResult: ComponentType<SearchResultRenderProps>;
  };
  i18n?: ModuleI18nLoaders;
}

export interface WebkitModule extends WebkitModuleDefinition {
  readonly __webkitModule: true;
  routes: ModuleRouteDefinition[];
  nav: ModuleNavItem[];
  slots: ModuleSlotsMap;
}

export interface BrandConfig {
  name: string;
  logo?: string;
  primaryColor?: string;
  primaryForegroundColor?: string;
  /**
   * URL trang chính sách/thông báo xử lý dữ liệu cá nhân (https://… hoặc đường dẫn nội bộ `/…`). Trang đăng nhập
   * hiện link thật tới đây; bỏ trống thì không hiện dòng chân trang (GET /privacy-notice cần đăng nhập).
   */
  privacyPolicyUrl?: string;
}
