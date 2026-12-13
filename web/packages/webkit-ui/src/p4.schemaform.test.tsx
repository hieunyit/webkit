import React from 'react';
import { describe, expect, it, vi } from 'vitest';
import '@testing-library/jest-dom/vitest';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { I18nextProvider } from 'react-i18next';
import { axe } from 'vitest-axe';
import { ApiError, createWebkitI18n } from '@hieunyit/webkit-core';
import {
  PLUGIN_STATES,
  PluginStateBadge,
  SchemaForm,
  diffMergePatch,
  jsonSchemaToZod,
  type JsonObjectSchema,
} from './index';

// P4: JSON Schema → form (FormPage + zod) cho cài đặt plugin, và huy hiệu trạng thái plugin.

const AXE = { rules: { 'color-contrast': { enabled: false }, region: { enabled: false } } };

const schema: JsonObjectSchema = {
  type: 'object',
  required: ['host'],
  properties: {
    host: { type: 'string', minLength: 3, 'x-label': { vi: 'Máy chủ', en: 'Host' } },
    port: { type: 'integer', minimum: 1, maximum: 65535, 'x-label': { vi: 'Cổng', en: 'Port' } },
    mode: { type: 'string', enum: ['a', 'b'], 'x-label': { vi: 'Chế độ', en: 'Mode' } },
    on: { type: 'boolean', 'x-label': { vi: 'Bật', en: 'On' } },
    tags: { type: 'array', items: { type: 'string' }, 'x-label': { vi: 'Nhãn', en: 'Tags' } },
    token: { type: 'string', writeOnly: true, 'x-env': 'WEBKIT_PLUGIN_X_TOKEN', 'x-label': { vi: 'Token', en: 'Token' } },
  },
};
const messages = { secretEnv: 'Đặt qua biến môi trường', secretEnvVar: (n: string) => `Biến: ${n}`, listHint: 'Mỗi dòng một giá trị' };

function renderForm(onSubmit: (p: Record<string, unknown>) => Promise<void> | void, locale: 'vi' | 'en' = 'vi') {
  return render(
    <I18nextProvider i18n={createWebkitI18n('vi')}>
      <SchemaForm
        schema={schema}
        values={{ host: 'db.local', port: 5432, mode: 'a', on: false, tags: ['x'] }}
        title="Cài đặt"
        locale={locale}
        messages={messages}
        onSubmit={onSubmit}
      />
    </I18nextProvider>,
  );
}

describe('P4: jsonSchemaToZod / diffMergePatch', () => {
  it('TestR_3_SchemaUnsafeKeysAndBrokenPattern', () => {
    const hostile = JSON.parse(
      '{"type":"object","properties":{"__proto__":{"type":"string"},"constructor":{"type":"string"},"code":{"type":"string","pattern":"("}}}',
    ) as JsonObjectSchema;
    const z = jsonSchemaToZod(hostile);
    expect(Object.keys(z.shape)).toEqual(['code']);
    // Pattern hỏng không làm sập form; máy chủ vẫn kiểm.
    expect(z.safeParse({ code: 'x' }).success).toBe(true);
    const strict = jsonSchemaToZod({ type: 'object', properties: { code: { type: 'string', pattern: '^[a-z]+$' } } });
    expect(strict.safeParse({ code: 'A1' }).success).toBe(false);
  });

  it('TestR_3_NullValueFallsBackToDefault', () => {
    render(
      <I18nextProvider i18n={createWebkitI18n('vi')}>
        <SchemaForm
          schema={{ type: 'object', properties: { port: { type: 'integer', default: 25, 'x-label': { vi: 'Cổng', en: 'Port' } } } }}
          values={{ port: null }}
          title="Cài đặt"
          locale="vi"
          messages={messages}
          onSubmit={vi.fn()}
        />
      </I18nextProvider>,
    );
    expect(screen.getByLabelText(/Cổng/)).toHaveValue(25);
  });

  it('TestP_4_SchemaToZodRules', () => {
    const z = jsonSchemaToZod(schema);
    expect(z.safeParse({ host: 'abc', port: 80, mode: 'a', on: true, tags: [] }).success).toBe(true);
    expect(z.safeParse({ host: 'ab' }).success).toBe(false);
    expect(z.safeParse({ host: 'abc', port: 70000 }).success).toBe(false);
    expect(z.safeParse({ host: 'abc', port: 1.5 }).success).toBe(false);
    expect(z.safeParse({ host: 'abc', mode: 'c' }).success).toBe(false);
    // Bí mật không có trong form (không bao giờ gửi qua API).
    expect(Object.keys(z.shape)).not.toContain('token');
  });

  it('TestP_4_DiffMergePatchOnlyChangedKeys', () => {
    expect(diffMergePatch({ a: 1, b: 'x', c: [1], n: { x: 1, y: 2 } }, { a: 1, b: 'y', c: [1], n: { x: 1, y: 3 } })).toEqual({ b: 'y', n: { y: 3 } });
    expect(diffMergePatch({ a: 1 }, { a: undefined })).toEqual({ a: null });
  });
});

describe('P4: SchemaForm', () => {
  it('TestP_4_SchemaFormRendersValidatesAndSendsPatch', async () => {
    const user = userEvent.setup();
    const onSubmit = vi.fn();
    const { container } = renderForm(onSubmit);
    expect(screen.getByLabelText('Token')).toHaveAttribute('placeholder', 'Đặt qua biến môi trường');
    expect(screen.getByText(/Biến: WEBKIT_PLUGIN_X_TOKEN/)).toBeInTheDocument();
    expect(screen.getByLabelText('Nhãn')).toHaveValue('x');
    const tags = screen.getByLabelText('Nhãn');
    await user.type(tags, '{enter}y{enter}');
    expect(tags).toHaveValue('x\ny\n');
    const port = screen.getByLabelText('Cổng');
    await user.clear(port);
    await user.type(port, '0');
    await user.click(screen.getByRole('button', { name: 'Lưu' }));
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(onSubmit).not.toHaveBeenCalled();
    await user.clear(port);
    await user.type(port, '6543');
    await user.click(screen.getByRole('switch', { name: 'Bật' }));
    await user.click(screen.getByRole('button', { name: 'Lưu' }));
    await waitFor(() => expect(onSubmit).toHaveBeenCalledWith({ port: 6543, on: true, tags: ['x', 'y'] }));
    const r = await axe(container, AXE);
    expect(r.violations.map((v) => v.id)).toEqual([]);
  });

  it('TestP_4_SchemaForm422MapsToField', async () => {
    const user = userEvent.setup();
    const onSubmit = vi.fn(async () => {
      throw new ApiError({
        status: 422,
        problem: {
          type: 'about:blank',
          title: 'Invalid',
          status: 422,
          code: 'validation_failed',
          errors: [{ pointer: '/host', code: 'invalid_format', message: 'bad' }],
        } as never,
      });
    });
    renderForm(onSubmit, 'en');
    expect(screen.getByLabelText(/^Host/)).toBeInTheDocument();
    await user.clear(screen.getByLabelText(/^Host/));
    await user.type(screen.getByLabelText(/^Host/), 'other.local');
    await user.click(screen.getByRole('button', { name: 'Lưu' }));
    await waitFor(() => expect(screen.getByLabelText(/^Host/)).toHaveAttribute('aria-invalid', 'true'));
  });
});

describe('P4: PluginStateBadge', () => {
  it('TestP_4_StateBadgeTonesAndAxe', async () => {
    const { container } = render(
      <div>
        {PLUGIN_STATES.map((s) => (
          <PluginStateBadge key={s} state={s} label={s} />
        ))}
      </div>,
    );
    const tone = (s: string) => container.querySelector(`[data-plugin-state=${s}]`)!.className;
    expect(tone('enabled')).toContain('success');
    expect(tone('failed')).toContain('danger');
    expect(tone('tripped')).toContain('danger');
    expect(tone('missing')).toContain('warning');
    expect(tone('pending_approval')).toContain('primary');
    const r = await axe(container, AXE);
    expect(r.violations).toEqual([]);
  });
});
