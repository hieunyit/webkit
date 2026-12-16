import React from 'react';
import { describe, expect, it } from 'vitest';
import '@testing-library/jest-dom/vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { createMemoryHistory } from '@tanstack/react-router';
import {
  SettingsPatchSchema,
  SettingsSchema,
  SettingsSmtpInputSchema,
  createApiClient,
  type SystemSettings,
} from '@hieunyit/webkit-core';
import { createApp } from './index';

// S1: GET/PATCH /settings có schema theo từng khoá trong OpenAPI; form Hệ thống dùng zod sinh từ đó (không viết tay).
const SETTINGS: SystemSettings = {
  sections: {
    core: {
      brand: { name: 'Webkit', logo: '/brand/logo.svg', primary: '#2563eb' },
      password_policy: { min_length: 12, check_breached: true, max_age_days: 0 },
      session: { idle_timeout_seconds: 1800, absolute_timeout_seconds: 28800, mfa_required: true },
      smtp: { host: 'mail.example.com', port: 587, username: '', from: '', tls_mode: 'starttls', has_password: false },
      banner: { enabled: false, level: 'info', message: { vi: '', en: '' } },
      maintenance: { enabled: false, message: { vi: '', en: '' } },
      audit: { retention_months: 12, tamper_evidence: true, forward: false },
      privacy: { notice_enabled: true },
      mcp: { is_enabled: false },
    },
    policies: { inactive_lock_days: 90 },
  },
  warnings: [],
  version: 3,
};

type Call = { method: string; path: string; body: unknown };
const json = (body: unknown, status = 200, headers: Record<string, string> = {}) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': status >= 400 ? 'application/problem+json' : 'application/json', ...headers },
  });

function setup(patch?: (c: Call) => Response, banner = SETTINGS.sections.core.banner) {
  const settings = { ...SETTINGS, sections: { ...SETTINGS.sections, core: { ...SETTINGS.sections.core, banner } } };
  const calls: Call[] = [];
  const fetchImpl = async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(input), 'http://t.local');
    const method = (init?.method ?? 'GET').toUpperCase();
    const path = url.pathname.replace(/^\/api\/v1/, '');
    const call = { method, path, body: typeof init?.body === 'string' ? JSON.parse(init.body) : undefined };
    calls.push(call);
    if (path === '/settings' && method === 'GET') return json(settings, 200, { ETag: '"v3"' });
    if (path === '/settings' && method === 'PATCH') return patch ? patch(call) : json(settings, 200, { ETag: '"v4"' });
    if (path.endsWith('/notifications:count')) return json({ unread_count: 0 });
    if (method === 'GET') return json({ items: [] });
    return json({});
  };
  const { App } = createApp({
    modules: [],
    brand: { name: 'T' },
    apiClient: createApiClient({ fetchImpl: fetchImpl as typeof fetch }),
    history: createMemoryHistory({ initialEntries: ['/admin/system'] }),
    initialAuth: {
      skipInitialFetch: true,
      session: { id: 's1', status: 'active', csrf_token: 'c' },
      user: { id: 'u1', email: 'alice@x.io', name: 'Alice', status: 'active', created_at: '2026-01-01T00:00:00Z' },
      permissions: ['system:manage'],
    },
  });
  render(<App />);
  return calls;
}

const patches = (calls: Call[]) => calls.filter((c) => c.method === 'PATCH' && c.path === '/settings');

describe('TestS_1_SettingsSchema', () => {
  it('schema sinh từ OpenAPI: kiểu, min/max, pattern, email hoặc rỗng, không có mật khẩu SMTP', () => {
    expect(SettingsSchema.safeParse(SETTINGS).success).toBe(true);
    const smtp = { host: 'mail.example.com', port: 587, username: '', from: '', tls_mode: 'starttls' };
    expect(SettingsSmtpInputSchema.safeParse(smtp).success).toBe(true);
    expect(SettingsSmtpInputSchema.safeParse({ ...smtp, from: 'ops@example.com' }).success).toBe(true);
    expect(SettingsSmtpInputSchema.safeParse({ ...smtp, from: 'not-an-email' }).success).toBe(false);
    expect(SettingsSmtpInputSchema.safeParse({ ...smtp, host: 'bad host!' }).success).toBe(false);
    expect(SettingsSmtpInputSchema.safeParse({ ...smtp, port: 70000 }).success).toBe(false);
    expect(SettingsSmtpInputSchema.safeParse({ ...smtp, tls_mode: 'ssl' }).success).toBe(false);
    // Bí mật: không ghi được qua API (SEC-06), has_password chỉ đọc.
    expect(SettingsSmtpInputSchema.shape).not.toHaveProperty('has_password');
    expect(SettingsPatchSchema.safeParse({ core: { smtp: { password: 'x' } } }).success).toBe(false);
    expect(SettingsPatchSchema.safeParse({ core: { session: { idle_timeout_seconds: 900 } } }).success).toBe(true);
    expect(SettingsPatchSchema.safeParse({ core: { password_policy: { min_length: 7 } } }).success).toBe(false);
    expect(SettingsPatchSchema.safeParse({ core: { banner: { message: { vi: 'x'.repeat(501) } } } }).success).toBe(false);
    expect(SettingsPatchSchema.safeParse({ inventory: { low_stock_threshold: 5 } }).success).toBe(true); // mục module
  });

  it('form Hệ thống: lỗi tiếng Việt từ schema sinh, không gửi PATCH khi sai', async () => {
    const calls = setup();
    const min = (await screen.findByLabelText('Độ dài mật khẩu tối thiểu')) as HTMLInputElement;
    // Chờ form nạp GET /settings (giá trị mặc định của form có host rỗng).
    await waitFor(() => expect((screen.getByLabelText('Máy chủ SMTP') as HTMLInputElement).value).toBe('mail.example.com'));
    expect(min.value).toBe('12');

    fireEvent.change(min, { target: { value: '7' } });
    fireEvent.change(screen.getByLabelText('Địa chỉ gửi'), { target: { value: 'not-an-email' } });
    fireEvent.change(screen.getByLabelText('Máy chủ SMTP'), { target: { value: 'bad host!' } });
    fireEvent.click(screen.getByRole('button', { name: 'Lưu' }));
    expect(await screen.findByText('Giá trị tối thiểu là 8')).toBeInTheDocument();
    expect(screen.getByText('Email không hợp lệ')).toBeInTheDocument();
    expect(screen.getByText('Giá trị không hợp lệ')).toBeInTheDocument();
    expect(patches(calls)).toHaveLength(0);
  });

  it('form Hệ thống: gửi merge-patch đúng SettingsPatch; lỗi 422 gắn theo pointer', async () => {
    const calls = setup(() =>
      json(
        {
          type: 'about:blank',
          title: 'Dữ liệu không hợp lệ',
          status: 422,
          code: 'validation_failed',
          request_id: 'r1',
          errors: [{ pointer: '/core/smtp/host', code: 'forbidden', message: 'Máy chủ không nằm trong smtp.allowed_hosts' }],
        },
        422,
      ),
    );
    const min = (await screen.findByLabelText('Độ dài mật khẩu tối thiểu')) as HTMLInputElement;
    await waitFor(() => expect((screen.getByLabelText('Máy chủ SMTP') as HTMLInputElement).value).toBe('mail.example.com'));
    fireEvent.change(min, { target: { value: '14' } });
    fireEvent.change(screen.getByLabelText('Địa chỉ gửi'), { target: { value: 'noreply@example.com' } });
    fireEvent.change(screen.getByLabelText('Thông báo toàn hệ thống'), { target: { value: 'Bảo trì 22h' } });
    fireEvent.click(screen.getByRole('button', { name: 'Lưu' }));
    expect(await screen.findByText('Bạn không được phép đặt giá trị này.')).toBeInTheDocument();
    const body = patches(calls)[0]!.body as Record<string, any>;
    expect(SettingsPatchSchema.safeParse(body).success).toBe(true);
    expect(body.core.password_policy).toEqual({ min_length: 14 });
    expect(body.core.smtp).toEqual({ host: 'mail.example.com', port: 587, from: 'noreply@example.com' });
    expect(body.core.banner).toEqual({ enabled: true, message: { vi: 'Bảo trì 22h', en: 'Bảo trì 22h' } });
  });

  describe('TestT_3 (EXTERNAL-7 5.4): banner song ngữ', () => {
    const VI = 'Thông báo toàn hệ thống';
    const EN = 'Thông báo toàn hệ thống (tiếng Anh)';
    const bilingual = { enabled: true, level: 'info' as const, message: { vi: 'Bảo trì 22h', en: 'Maintenance at 10pm' } };
    const save = async (calls: Call[]) => {
      fireEvent.click(screen.getByRole('button', { name: 'Lưu' }));
      await waitFor(() => expect(patches(calls)).toHaveLength(1));
      return (patches(calls)[0]!.body as Record<string, any>).core;
    };
    const ready = async (vi: string) => waitFor(() => expect((screen.getByLabelText(VI) as HTMLInputElement).value).toBe(vi));

    it('lưu cài đặt khác không đụng tới banner (bản tiếng Anh còn nguyên, banner đang tắt không bị bật lại)', async () => {
      const calls = setup(undefined, { ...bilingual, enabled: false });
      await screen.findByLabelText(VI);
      await ready('Bảo trì 22h');
      expect((screen.getByLabelText(EN) as HTMLInputElement).value).toBe('Maintenance at 10pm');
      fireEvent.change(screen.getByLabelText('Độ dài mật khẩu tối thiểu'), { target: { value: '14' } });
      const core = await save(calls);
      expect(core.password_policy).toEqual({ min_length: 14 });
      expect(core).not.toHaveProperty('banner');
    });

    it('sửa từng ngôn ngữ riêng', async () => {
      const calls = setup(undefined, bilingual);
      await screen.findByLabelText(VI);
      await ready('Bảo trì 22h');
      fireEvent.change(screen.getByLabelText(VI), { target: { value: 'Bảo trì 23h' } });
      fireEvent.change(screen.getByLabelText(EN), { target: { value: 'Maintenance at 11pm' } });
      expect((await save(calls)).banner).toEqual({ enabled: true, message: { vi: 'Bảo trì 23h', en: 'Maintenance at 11pm' } });
    });

    it('bản tiếng Anh trùng tiếng Việt hiện là ô trống và tiếp tục theo bản tiếng Việt', async () => {
      const calls = setup(undefined, { ...bilingual, message: { vi: 'A', en: 'A' } });
      await screen.findByLabelText(VI);
      await ready('A');
      expect((screen.getByLabelText(EN) as HTMLInputElement).value).toBe('');
      fireEvent.change(screen.getByLabelText(VI), { target: { value: 'B' } });
      expect((await save(calls)).banner).toEqual({ enabled: true, message: { vi: 'B', en: 'B' } });
    });
  });

  it('cập nhật tên, màu chủ đạo và upload logo trong System Settings và đồng bộ lại /meta', async () => {
    const calls = setup((c) => {
      if (c.method === 'PATCH' && c.path === '/settings') {
        const b = (c.body as any)?.core?.brand;
        return json({
          ...SETTINGS,
          sections: { ...SETTINGS.sections, core: { ...SETTINGS.sections.core, brand: b } },
          version: 4,
        }, 200, { ETag: '"v4"' });
      }
      return json(SETTINGS);
    });
    const nameInput = (await screen.findByLabelText('Tên ứng dụng')) as HTMLInputElement;
    await waitFor(() => expect((screen.getByLabelText('Máy chủ SMTP') as HTMLInputElement).value).toBe('mail.example.com'));
    expect(nameInput.value).toBe('Webkit');
    fireEvent.change(nameInput, { target: { value: 'My Portal' } });
    fireEvent.change(screen.getByLabelText('Màu chủ đạo'), { target: { value: '#1d4ed8' } });

    const fileInput = screen.getByLabelText('Tải ảnh lên') as HTMLInputElement;
    const pngFile = new File([new Uint8Array([137, 80, 78, 71])], 'logo.png', { type: 'image/png' });
    fireEvent.change(fileInput, { target: { files: [pngFile] } });
    await waitFor(() =>
      expect((screen.getByLabelText('Logo') as HTMLInputElement).value).toMatch(/^data:image\/png;base64,/),
    );

    fireEvent.click(screen.getByRole('button', { name: 'Lưu' }));
    await waitFor(() => expect(patches(calls)).toHaveLength(1));
    const core = (patches(calls)[0]!.body as Record<string, any>).core;
    expect(core.brand.name).toBe('My Portal');
    expect(core.brand.primary).toBe('#1d4ed8');
    expect(core.brand.logo).toMatch(/^data:image\/png;base64,/);
    await waitFor(() => expect(calls.some((c) => c.method === 'GET' && c.path === '/meta')).toBe(true));
  });
});
