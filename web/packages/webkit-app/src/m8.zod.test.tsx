import React from 'react';
import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { createMemoryHistory } from '@tanstack/react-router';
import {
  CreateGroupBodySchema,
  CreateServiceAccountBodySchema,
  CreateSessionBodySchema,
  UpdateGroupBodySchema,
  UserInputSchema,
  UserSchema,
  createApiClient,
} from '@hieunyit/webkit-core';
import { createApp } from './index';

// Compliance #8 (spec §5 #31): form kiểm tra bằng zod sinh từ OpenAPI (web/scripts/gen-api.mjs -> schema.zod.ts).
describe('TestM_8_ZodGenerated', () => {
  it('TestM_8: schema sinh nhận/loại payload theo ràng buộc OpenAPI', () => {
    expect(CreateSessionBodySchema.safeParse({ email: 'a@x.io', password: 'p' }).success).toBe(true);
    expect(CreateSessionBodySchema.safeParse({ email: 'not-an-email', password: 'p' }).success).toBe(false);
    expect(CreateSessionBodySchema.safeParse({ email: 'a@x.io', password: '' }).success).toBe(false); // minLength 1
    expect(CreateSessionBodySchema.safeParse({ email: 'a@x.io', password: 'p', extra: 1 }).success).toBe(false); // additionalProperties: false

    expect(CreateGroupBodySchema.safeParse({ name: 'Ops' }).success).toBe(true);
    expect(CreateGroupBodySchema.safeParse({ name: 'x'.repeat(121) }).success).toBe(false); // maxLength 120
    expect(UpdateGroupBodySchema.safeParse({ description: null }).success).toBe(true); // type [string, null]

    const sa = { name: 'bot', owner_user_id: '0190d6a2-7b3c-7d4e-8f00-0123456789ab' };
    expect(CreateServiceAccountBodySchema.safeParse(sa).success).toBe(true);
    expect(CreateServiceAccountBodySchema.safeParse({ ...sa, owner_user_id: 'u1' }).success).toBe(false); // format uuid

    // readOnly: bản đầy đủ đòi id/created_at, bản Input bỏ chúng.
    expect(UserSchema.shape).toHaveProperty('id');
    expect(UserInputSchema.shape).not.toHaveProperty('id');
    expect(UserInputSchema.shape).not.toHaveProperty('created_at');
  });

  it('TestM_8: form đăng nhập dùng schema sinh (maxLength 256 của password, lỗi tiếng Việt)', async () => {
    const fetchMock = vi.fn(async (_input: RequestInfo | URL, _init?: RequestInit) => new Response('{}', { status: 200, headers: { 'Content-Type': 'application/json' } }));
    const { App } = createApp({
      modules: [],
      brand: { name: 'T' },
      apiClient: createApiClient({ fetchImpl: fetchMock as unknown as typeof fetch }),
      history: createMemoryHistory({ initialEntries: ['/login'] }),
      initialAuth: { skipInitialFetch: true },
    });
    render(<App />);
    const pw = await screen.findByLabelText(/Mật khẩu/);
    fireEvent.change(screen.getByLabelText(/Email/), { target: { value: 'alice@example.com' } });
    // Chỉ schema sinh từ OpenAPI mới có maxLength 256 (schema viết tay cũ chỉ có min(1)).
    fireEvent.change(pw, { target: { value: 'x'.repeat(257) } });
    fireEvent.click(screen.getByRole('button', { name: 'Đăng nhập' }));
    expect(await screen.findByText('Tối đa 256 ký tự')).toBeInTheDocument();
    await waitFor(() => {
      expect(fetchMock.mock.calls.some((c) => String(c[0]).includes('/auth/sessions'))).toBe(false);
    });
  });
});
