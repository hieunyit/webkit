# webkit-core: session, permissions and preferences

`createApp` ([webkit-app](webkit-app.md)) already mounts every provider on this page. A plugin only needs the hooks. Mount the providers yourself when you write your own shell or test a single component.

## Session

Source: [AuthContext.tsx](../../../../web/packages/webkit-core/src/auth/AuthContext.tsx).

`AuthProvider` takes `api`, and optionally `initialSession`, `initialUser`, `initialMeta`, `initialPreferences`, `skipInitialFetch`, `onLogout`, `onSessionClear`, `clearAuthRef`.

The props type is `AuthProviderProps`; the type of `status` is `AuthStatus`.

`useAuth()` throws when the provider is missing; `useOptionalAuth()` does not. `AuthContextValue` contains:

| Group | Members |
|---|---|
| State | `api`, `status` (`'loading'`, `'unauthenticated'` or the session state), `session`, `user`, `meta`, `preferences`, `sessionError` |
| Scope | `scope`, `setScope` |
| Sign-in | `login(email, password)`, `verifyMfa({code?, recovery_code?, webauthn_assertion?})`, `enrollMfa()`, `confirmMfa(code)`, `confirmLink(password, code?)`, `reauthenticate(code)`, `logout()` |
| Reload | `refreshSession()`, `refreshMeta()`, `updatePreferences(patch)` |

`refreshSession` clears the session only on 401 or 403; other errors are in `sessionError`. On a 412, `updatePreferences` reloads the preferences and then throws.

`useUserTimeZone()` returns the user's time zone. `useFormatDateTime()` returns a function that formats in the user's language and that time zone.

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

`AuthContext` is exported for internal use; application code uses the hooks.

## Permissions

Source: [PermissionContext.tsx](../../../../web/packages/webkit-core/src/permissions/PermissionContext.tsx).

**Permission checks on the web only hide or disable UI.** The server is what refuses. Every operation must be checked again by the server.

| API | Returns |
|---|---|
| `usePermission(perm, scope?)` | `{allowed, isLoading, missingPermission, scope}` |
| `usePermissions()` | `{permissions, scopedPermissions, isLoading, isError, hasPermission, refreshPermissions}` |
| `useHasAnyPermission(perms, scope?)` | `boolean`; an empty list is `true` |
| `useHasAllPermissions(perms, scope?)` | `boolean` |
| `<Can permission scope fallback>` | Renders `children` when allowed, otherwise `fallback` (`null` by default) |

`hasPermission` returns `true` when no permission is passed, supports the `*` character, and considers global permissions and those in the selected scope. `PermissionProvider` takes `initialPermissions`, `initialScopedPermissions`, `skipInitialFetch`. Types: `PermissionContextValue`, `PermissionProviderProps`, `PermissionCheckResult`, `CanProps`.

```tsx
import { Can, usePermission } from '@hieunyit/webkit-core';
import { Button } from '@hieunyit/webkit-ui';

export function ArchiveButton({ scope }: { scope: string | null }) {
  const check = usePermission('resource:archive', scope);
  return (
    <>
      <Button disabledReason={check.allowed ? undefined : `Requires ${check.missingPermission}`}>Archive</Button>
      <Can permission="resource:write" scope={scope} fallback={<span>Read only</span>}>
        <Button>Edit</Button>
      </Can>
    </>
  );
}
```

## Theme and brand color

Source: [ThemeContext.tsx](../../../../web/packages/webkit-core/src/theme/ThemeContext.tsx).

`ThemeProvider` takes `brand`, `initialTheme` (`system` by default), `initialDensity` (`comfortable` by default). It sets `data-theme`, the class `.dark` and `data-density`, and saves the choice in `localStorage`. `useTheme()` returns `{theme, resolvedTheme, density, brand, setTheme, setDensity}` and throws when the provider is missing; `useOptionalTheme()` does not. Types: `ThemeMode`, `DensityMode`, `ThemeContextValue`.

`applyBrandTokens(brand, root?, resolvedTheme?)` throws when a color is not hex or the contrast between the primary text and background is below 4.5. The default text on the primary background is `#ffffff`. In dark mode the brand color is not applied. Check beforehand with `isHexColor`, `contrastRatio`, `meetsWCAGAA(fg, bg, largeText?)`.

```tsx
import { contrastRatio, meetsWCAGAA } from '@hieunyit/webkit-core';

export const brandOk = meetsWCAGAA('#ffffff', '#2563eb');
export const ratio = contrastRatio('#ffffff', '#2563eb');
```

## Language, dates, numbers

Source: [i18n/index.ts](../../../../web/packages/webkit-core/src/i18n/index.ts).

- `SUPPORTED_LOCALES` is `['vi', 'en']`; `vi` is the default and `en` is loaded on demand. `CORE_NAMESPACE` is `'core'`. The type is `SupportedLocale`, checked with `isSupportedLocale`.
- `createWebkitI18n(defaultLocale?)` creates an i18next instance; `getWebkitI18n()` returns the shared one.
- `registerModuleI18n(instance, modules)` registers translations with the module's `id` as the namespace. A module named `core` throws. `createModuleI18nResource` creates a resource read in Suspense style (`ModuleI18nResource`).
- `formatDateTime(value, {locale, timeZone})`, `formatRelativeTime(value, {locale, now})`, `formatNumber(value, locale)`, `browserTimeZone()`, `resolveTimeZone(value)`.

```tsx
import { formatDateTime, formatNumber } from '@hieunyit/webkit-core';

export const when = formatDateTime('2026-01-02T03:04:05Z', { locale: 'en', timeZone: 'Asia/Ho_Chi_Minh' });
export const total = formatNumber(1234567, 'vi');
```

## User preferences

Source: [prefs](../../../../web/packages/webkit-core/src/prefs/userPrefs.tsx).

- `PreferencesSync`: a component that applies the server's preferences to the theme and language.
- `usePreferenceActions()`: `setTheme`, `setDensity`, `setTimezone`, `setLocale`, `setSidebarCollapsed`. Updates are optimistic and are reverted on error.
- `useDensityPreference()`: `{density, setDensity}`, or `null` without a session.
- `useTableLayoutStore(key)`: `{layout, ready, save}` for a table layout, or `null` when not signed in. `DataTable` already uses it. Types `TableLayoutStore`, `TableLayoutConfig`.
- Local cache: `PREF_CACHE_KEYS`, `readPrefCache`, `writePrefCache(key, value)` (`null` deletes), `readTableLayoutCache`, `writeTableLayoutCache`, `readNavigationPreference`, `writeNavigationPreference`, and the type `NavigationPreference` (`order`, `hidden`).

Do not write secrets or personal data to these keys: they are in `localStorage`.

## Tests

[`renderModule`](webkit-testkit.md) mounts every provider and lets you choose the permissions. Pass `permissions: []` to test the denied path.
