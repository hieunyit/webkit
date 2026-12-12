export * from './api/types';
export type { paths, components, operations } from './api/schema';
// Schema zod sinh từ OpenAPI (tree-shake được; chỉ form nên dùng).
export * from './api/schema.zod';
export * from './api/typed';
export * from './api/errors';
export * from './api/errorText';
export * from './api/client';
export * from './auth/AuthContext';
export * from './permissions/PermissionContext';
export * from './modules/types';
export * from './modules/defineModule';
export * from './slots/SlotRegistry';
export * from './i18n/index';
export * from './theme/ThemeContext';
export * from './prefs/userPrefs';
export * from './prefs/prefCache';
export * from './bulk/bulk';
export * from './prefs/tableLayouts';
