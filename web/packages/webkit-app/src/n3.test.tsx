import React from 'react';
import { describe, expect, it } from 'vitest';
import '@testing-library/jest-dom/vitest';
import { render, screen } from '@testing-library/react';
import { createMemoryHistory } from '@tanstack/react-router';
import { createApiClient } from '@hieunyit/webkit-core';
import { createApp } from './index';

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });

const settings = {
  sections: {
    core: {
      password_policy: { min_length: 12, check_breached: true, max_age_days: 0 },
      session: { idle_timeout_seconds: 1800, absolute_timeout_seconds: 28800, mfa_required: true },
      smtp: { host: '', port: 587, username: '', from: '', tls_mode: 'starttls', has_password: false },
      banner: { enabled: false, level: 'info', message: { vi: '', en: '' } },
      maintenance: { enabled: false, message: { vi: '', en: '' } },
      audit: { retention_months: 12, tamper_evidence: true, forward: false },
      privacy: { notice_enabled: true },
    },
  },
  warnings: [
    {
      code: 'request_validation_not_enforced',
      setting: 'api.validate_requests',
      message: { vi: 'Cảnh báo: Kiểm schema request đang ở chế độ log', en: 'Warning: request validation runs in log mode' },
    },
  ],
  version: 1,
};

describe('TestN_3: trang Hệ thống hiện cảnh báo cấu hình nới lỏng', () => {
  it('hiện mỗi cảnh báo của GET /settings (api.validate_requests khác enforce)', async () => {
    const fetchImpl = async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input), 'http://t.local');
      const path = url.pathname.replace(/^\/api\/v1/, '');
      const method = (init?.method ?? 'GET').toUpperCase();
      if (method === 'GET' && path === '/settings') return json(settings);
      if (path.endsWith('/notifications:count')) return json({ unread_count: 0 });
      return json(method === 'GET' ? { items: [] } : {});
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
    const w = await screen.findByTestId('settings-warning-request_validation_not_enforced');
    expect(w).toHaveTextContent('Kiểm schema request đang ở chế độ log');
  });
});
