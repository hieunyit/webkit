import React from 'react';
import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { AuthProvider, createApiClient, formatDateTime, resolveTimeZone, browserTimeZone, useFormatDateTime, useUserTimeZone } from './index';
import { I18nextProvider } from 'react-i18next';
import { createWebkitI18n } from './i18n/index';

describe('UI-time: múi giờ người dùng', () => {
  const iso = '2026-01-01T23:30:00Z';

  it('formatDateTime theo múi giờ chỉ định', () => {
    expect(formatDateTime(iso, { locale: 'en', timeZone: 'Asia/Ho_Chi_Minh' })).toContain('6:30');
    expect(formatDateTime(iso, { locale: 'en', timeZone: 'UTC' })).toContain('11:30');
  });

  it('resolveTimeZone: IANA sai hoặc rỗng rơi về trình duyệt', () => {
    expect(resolveTimeZone('Asia/Tokyo')).toBe('Asia/Tokyo');
    expect(resolveTimeZone('Not/AZone')).toBe(browserTimeZone());
    expect(resolveTimeZone(undefined)).toBe(browserTimeZone());
  });

  function Probe() {
    const tz = useUserTimeZone();
    const fmt = useFormatDateTime();
    return (
      <p data-testid="p">
        {tz}|{fmt(iso)}
      </p>
    );
  }
  function wrap(prefs?: { timezone?: string }) {
    const api = createApiClient({ fetchImpl: (async () => new Response('{}')) as unknown as typeof fetch });
    const i18n = createWebkitI18n('en');
    return render(
      <I18nextProvider i18n={i18n}>
        <AuthProvider
          api={api}
          skipInitialFetch
          initialSession={{ id: 's', status: 'active', csrf_token: 'c' }}
                    initialPreferences={prefs ?? null}
        >
          <Probe />
        </AuthProvider>
      </I18nextProvider>,
    );
  }

  it('preferences.timezone được dùng làm múi giờ', () => {
    wrap({ timezone: 'Asia/Tokyo' });
    expect(screen.getByTestId('p').textContent).toMatch(/^Asia\/Tokyo\|.*8:30/);
  });
  it('mặc định theo trình duyệt khi chưa có cấu hình', () => {
    wrap();
    expect(screen.getByTestId('p').textContent?.startsWith(browserTimeZone())).toBe(true);
  });
});
