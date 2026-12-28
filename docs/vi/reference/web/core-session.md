# webkit-core: phiên, quyền và tuỳ chọn

`createApp` ([webkit-app](webkit-app.md)) đã gắn sẵn mọi provider ở trang này. Plugin chỉ cần dùng hook. Tự gắn provider khi bạn viết shell riêng hoặc test một component.

## Phiên đăng nhập

Nguồn: [AuthContext.tsx](../../../../web/packages/webkit-core/src/auth/AuthContext.tsx).

`AuthProvider` nhận `api`, và tuỳ chọn `initialSession`, `initialUser`, `initialMeta`, `initialPreferences`, `skipInitialFetch`, `onLogout`, `onSessionClear`, `clearAuthRef`.

Kiểu props là `AuthProviderProps`; kiểu của `status` là `AuthStatus`.

`useAuth()` ném lỗi khi thiếu provider; `useOptionalAuth()` thì không. `AuthContextValue` gồm:

| Nhóm | Thành viên |
|---|---|
| Trạng thái | `api`, `status` (`'loading'`, `'unauthenticated'` hoặc trạng thái phiên), `session`, `user`, `meta`, `preferences`, `sessionError` |
| Phạm vi | `scope`, `setScope` |
| Đăng nhập | `login(email, password)`, `verifyMfa({code?, recovery_code?, webauthn_assertion?})`, `enrollMfa()`, `confirmMfa(code)`, `confirmLink(password, code?)`, `reauthenticate(code)`, `logout()` |
| Nạp lại | `refreshSession()`, `refreshMeta()`, `updatePreferences(patch)` |

`refreshSession` chỉ xoá phiên khi nhận 401 hoặc 403; lỗi khác nằm ở `sessionError`. `updatePreferences` gặp 412 thì nạp lại tuỳ chọn rồi ném lỗi.

`useUserTimeZone()` trả múi giờ của người dùng. `useFormatDateTime()` trả hàm định dạng theo ngôn ngữ và múi giờ đó.

```tsx
import { useAuth, useFormatDateTime } from '@hieunyit/webkit-core';

export function WhoAmI() {
  const { user, scope } = useAuth();
  const format = useFormatDateTime();
  return (
    <p>
      {user?.email} · {scope ?? 'global'} · {format(new Date())}
    </p>
  );
}
```

`AuthContext` được export cho nội bộ; mã ứng dụng dùng hook.

## Quyền

Nguồn: [PermissionContext.tsx](../../../../web/packages/webkit-core/src/permissions/PermissionContext.tsx).

**Kiểm quyền ở web chỉ để ẩn hoặc khoá giao diện.** Server mới là nơi từ chối. Mỗi thao tác phải được server kiểm lại.

| API | Trả về |
|---|---|
| `usePermission(perm, scope?)` | `{allowed, isLoading, missingPermission, scope}` |
| `usePermissions()` | `{permissions, scopedPermissions, isLoading, isError, hasPermission, refreshPermissions}` |
| `useHasAnyPermission(perms, scope?)` | `boolean`; danh sách rỗng là `true` |
| `useHasAllPermissions(perms, scope?)` | `boolean` |
| `<Can permission scope fallback>` | Vẽ `children` khi có quyền, không thì `fallback` (mặc định `null`) |

`hasPermission` trả `true` khi không truyền quyền, hỗ trợ ký tự `*`, xét quyền toàn cục và quyền ở phạm vi đang chọn. `PermissionProvider` nhận `initialPermissions`, `initialScopedPermissions`, `skipInitialFetch`. Kiểu: `PermissionContextValue`, `PermissionProviderProps`, `PermissionCheckResult`, `CanProps`.

```tsx
import { Can, usePermission } from '@hieunyit/webkit-core';
import { Button } from '@hieunyit/webkit-ui';

export function ArchiveButton({ scope }: { scope: string | null }) {
  const check = usePermission('resource:archive', scope);
  return (
    <>
      <Button disabledReason={check.allowed ? undefined : `Cần quyền ${check.missingPermission}`}>Lưu trữ</Button>
      <Can permission="resource:write" scope={scope} fallback={<span>Chỉ đọc</span>}>
        <Button>Sửa</Button>
      </Can>
    </>
  );
}
```

## Theme và màu thương hiệu

Nguồn: [ThemeContext.tsx](../../../../web/packages/webkit-core/src/theme/ThemeContext.tsx).

`ThemeProvider` nhận `brand`, `initialTheme` (mặc định `system`), `initialDensity` (mặc định `comfortable`). Nó đặt `data-theme`, class `.dark`, `data-density` và lưu lựa chọn vào `localStorage`. `useTheme()` trả `{theme, resolvedTheme, density, brand, setTheme, setDensity}` và ném lỗi khi thiếu provider; `useOptionalTheme()` thì không. Kiểu: `ThemeMode`, `DensityMode`, `ThemeContextValue`.

`applyBrandTokens(brand, root?, resolvedTheme?)` ném lỗi khi màu không phải dạng hex hoặc độ tương phản chữ/nền chính dưới 4.5. Chữ trên nền chính mặc định là `#ffffff`. Ở chế độ tối, màu thương hiệu không được áp. Kiểm trước bằng `isHexColor`, `contrastRatio`, `meetsWCAGAA(fg, bg, largeText?)`.

```tsx
import { contrastRatio, meetsWCAGAA } from '@hieunyit/webkit-core';

export const brandOk = meetsWCAGAA('#ffffff', '#2563eb');
export const ratio = contrastRatio('#ffffff', '#2563eb');
```

## Ngôn ngữ, ngày giờ, số

Nguồn: [i18n/index.ts](../../../../web/packages/webkit-core/src/i18n/index.ts).

- `SUPPORTED_LOCALES` là `['vi', 'en']`; `vi` là mặc định, `en` nạp khi cần. `CORE_NAMESPACE` là `'core'`. Kiểu `SupportedLocale`, kiểm bằng `isSupportedLocale`.
- `createWebkitI18n(defaultLocale?)` tạo instance i18next; `getWebkitI18n()` trả instance dùng chung.
- `registerModuleI18n(instance, modules)` đăng ký bản dịch, namespace là `id` của module. Module tên `core` ném lỗi. `createModuleI18nResource` tạo resource đọc theo kiểu Suspense (`ModuleI18nResource`).
- `formatDateTime(value, {locale, timeZone})`, `formatRelativeTime(value, {locale, now})`, `formatNumber(value, locale)`, `browserTimeZone()`, `resolveTimeZone(value)`.

```tsx
import { formatDateTime, formatNumber } from '@hieunyit/webkit-core';

export const when = formatDateTime('2026-01-02T03:04:05Z', { locale: 'en', timeZone: 'Asia/Ho_Chi_Minh' });
export const total = formatNumber(1234567, 'vi');
```

## Tuỳ chọn người dùng

Nguồn: [prefs](../../../../web/packages/webkit-core/src/prefs/userPrefs.tsx).

- `PreferencesSync`: component áp tuỳ chọn từ server vào theme và ngôn ngữ.
- `usePreferenceActions()`: `setTheme`, `setDensity`, `setTimezone`, `setLocale`, `setSidebarCollapsed`. Cập nhật lạc quan, lỗi thì hoàn lại.
- `useDensityPreference()`: `{density, setDensity}`, hoặc `null` khi không có phiên.
- `useTableLayoutStore(key)`: `{layout, ready, save}` cho bố cục bảng, hoặc `null` khi chưa đăng nhập. `DataTable` đã dùng sẵn. Kiểu `TableLayoutStore`, `TableLayoutConfig`.
- Cache cục bộ: `PREF_CACHE_KEYS`, `readPrefCache`, `writePrefCache(key, value)` (`null` là xoá), `readTableLayoutCache`, `writeTableLayoutCache`, `readNavigationPreference`, `writeNavigationPreference`, kiểu `NavigationPreference` (`order`, `hidden`).

Đừng ghi bí mật hay dữ liệu cá nhân vào các khoá này: chúng nằm trong `localStorage`.

## Test

[`renderModule`](webkit-testkit.md) gắn đủ provider và cho bạn chọn quyền. Truyền `permissions: []` để thử đường bị từ chối.
