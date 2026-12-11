/** Nguồn khai báo duy nhất: quyền (bất kỳ) để thấy mục sidebar VÀ vào được route admin tương ứng. */
export const ADMIN_ACCESS = {
  iam: ['user:manage', 'group:manage', 'member:manage'],
  rbac: ['role:manage', 'member:manage'],
  security: ['audit:read', 'system:manage', 'group:manage'],
  system: ['system:manage'],
} as const;
