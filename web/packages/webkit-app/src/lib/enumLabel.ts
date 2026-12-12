/**
 * O2 (C4): nhãn đã dịch cho giá trị enum thô của API (trạng thái job, import/export, loại chủ thể...).
 * Key: `enums.<kind>.<value>` trong namespace core (O3: role, notificationType nằm trong core/vi.json; các kind còn lại nạp lười cùng bundle admin); dấu chấm trong giá trị (vd. loại thông báo `core.job_finished`)
 * đổi thành `_` để không bị i18next hiểu là key lồng. Giá trị lạ (spec: client PHẢI chịu được enum mới) hiện nguyên văn.
 *
 * @public
 */
export type EnumKind =
  | 'jobStatus'
  | 'importStatus'
  | 'importMode'
  | 'subjectType'
  | 'groupSource'
  | 'membershipType'
  | 'userStatus'
  | 'accountStatus'
  | 'auditResult'
  | 'mfaType'
  | 'bulkMode'
  | 'ssoStatus'
  | 'tlsMode'
  | 'ownerType'
  | 'notificationType'
  | 'role';

type Translate = (key: string, options?: Record<string, unknown>) => unknown;

export function enumKey(kind: EnumKind, value: string): string {
  return `enums.${kind}.${value.replace(/\./g, '_')}`;
}

export function enumLabel(t: Translate, kind: EnumKind, value: string | null | undefined): string {
  if (value === null || value === undefined || value === '') return '';
  return String(t(enumKey(kind, value), { ns: 'core', defaultValue: value }));
}
