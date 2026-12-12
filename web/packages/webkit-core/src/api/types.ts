// Type dữ liệu API: alias tới type sinh từ api/core.openapi.yaml (schema.d.ts, `npm run gen:api`). Không khai báo tay lại.
import type { components, operations } from './schema';

type S = components['schemas'];

/** Problem của spec; phía client chỉ bảo đảm 4 field lõi (lỗi mạng/đồng bộ không có request_id). */
export type ApiProblem = Partial<S['Problem']> & Pick<S['Problem'], 'type' | 'title' | 'status' | 'code'>;
export type ErrorCode = S['ErrorCode'];
export type ProblemFieldError = S['FieldError'];
export type Page = S['Page'];

/** Phản hồi danh sách: Page của spec với items có kiểu. */
export type ListResponse<T> = Omit<Page, 'items'> & { items: T[] };

export interface ListQueryParams {
  page_size?: number;
  page_token?: string;
  include_total?: boolean;
  order_by?: string;
  fields?: string;
  expand?: string;
  q?: string;
  scope?: string;
  recursive?: boolean;
  label?: string[];
  attrs?: Record<string, string>;
  [key: string]: string | number | boolean | string[] | Record<string, string> | undefined;
}

export type SessionInfo = S['Session'];
export type SessionState = SessionInfo['status'];
export type UserRef = S['UserRef'];
export type ScopeRef = S['ScopeRef'];
export type User = S['User'];
export type UserPreferences = S['UserPreferences'];
export type UserPreferencesPatch = S['UserPreferencesPatch'];
export type PermissionEntry = S['Permission'];
export type PermissionSource = S['PermissionSource'];
export type EffectivePermissionsResponse =
  operations['getMyPermissions']['responses'][200]['content']['application/json'];
export type Group = S['Group'];
export type GroupMember = S['GroupMember'];
export type ServiceAccount = S['ServiceAccount'];
export type ApiToken = S['ApiToken'];
export type ApiTokenCreated = S['ApiTokenCreated'];
export type UserApiToken = S['UserApiToken'];
export type Role = S['Role'];
export type RoleBinding = S['RoleBinding'];
export type AuditEvent = S['AuditEvent'];
export type NotificationItem = S['Notification'];
export type SavedFilter = S['SavedFilter'];
export type JobItem = S['Job'];
export type ImportSession = S['Import'];
export type ImportRow = S['ImportRow'];
export type ExportJob = S['Export'];
export type SsoProviderAdmin = S['SsoProvider'];
export type IdpGroupMapping = S['IdpGroupMapping'];
export type ScimToken = S['ScimToken'];
export type ScimTokenCreated = operations['createScimToken']['responses'][201]['content']['application/json'];
export type MfaFactor = S['MfaFactor'];
export type UserIdentity = S['Identity'];
export type SearchResultItem = S['SearchResult'];
export type AppMeta = S['Meta'];
export type MetaBanners = S['MetaBanners'];
export type PrivacyNotice = S['PrivacyNotice'];
export type SystemSettings = S['Settings'];
export type SystemSettingsPatch = S['SettingsPatch'];

/** Dữ liệu khởi tạo (bootstrap SSR/test): chỉ cần field tối thiểu, phần còn lại tải từ API. */
export type SessionSeed = Pick<SessionInfo, 'id' | 'status' | 'csrf_token'> & Partial<SessionInfo>;
export type UserSeed = Pick<User, 'id' | 'email' | 'name' | 'status'> & Partial<User>;
export type MetaSeed = Partial<AppMeta>;
export type PreferencesSeed = Partial<UserPreferences>;
