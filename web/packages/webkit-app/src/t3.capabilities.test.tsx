import React from 'react';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';
import '@testing-library/jest-dom/vitest';
import { render, screen } from '@testing-library/react';
import { I18nextProvider } from 'react-i18next';
import { parse } from 'yaml';
import { createWebkitI18n } from '@hieunyit/webkit-core';
import { CapabilityDiffView, CapabilityList, diffCapabilities } from './pages/admin/plugins/capabilities';
import en from './i18n/plugins.en.json';
import vi from './i18n/plugins.vi.json';

// EXTERNAL-7 mục 5.4. Spec là điểm chung: Go so với spec ở TestT_3_CapabilitiesMatchSpec, giao diện so với spec ở đây.
interface Schema {
  $ref?: string;
  type?: string;
  items?: Schema;
  properties?: Record<string, Schema>;
  enum?: string[];
}
const spec = parse(readFileSync(resolve(__dirname, '../../../../api/core.openapi.yaml'), 'utf8')) as {
  components: { schemas: Record<string, Schema> & { PluginCapabilities: Required<Pick<Schema, 'properties'>> } };
};

// Nested objects are named schemas ($ref '#/components/schemas/<name>'): inline them so every sub-field is sampled.
function deref(s: Schema): Schema {
  const t = s.$ref ? spec.components.schemas[s.$ref.replace('#/components/schemas/', '')]! : s;
  return {
    ...t,
    ...(t.items && { items: deref(t.items) }),
    ...(t.properties && { properties: Object.fromEntries(Object.entries(t.properties).map(([k, p]) => [k, deref(p)])) }),
  };
}
const kinds = deref(spec.components.schemas.PluginCapabilities).properties!;

function sample(s: Schema, n: number): unknown {
  if (s.type === 'array') return [sample(s.items!, n)];
  if (s.type === 'object') return Object.fromEntries(Object.entries(s.properties!).map(([k, p]) => [k, sample(p, n)]));
  if (s.type === 'integer') return 100 + n;
  if (s.type === 'boolean') return true;
  return s.enum ? s.enum[n % s.enum.length] : `v${n}`;
}

function wrap(node: React.ReactNode) {
  const i = createWebkitI18n('en');
  i.addResourceBundle('en', 'core', en, true, true);
  return render(<I18nextProvider i18n={i}>{node}</I18nextProvider>);
}

describe('TestT_3 năng lực plugin: màn hình duyệt hiện đủ những gì backend biết', () => {
  it('mỗi năng lực trong spec có một dòng và có nhãn ở cả hai ngôn ngữ', () => {
    wrap(<CapabilityList caps={{} as never} />);
    const rows = [...document.querySelectorAll('[data-kind]')].map((el) => el.getAttribute('data-kind')!);
    expect(rows.sort()).toEqual(Object.keys(kinds).sort());
    expect(Object.keys(en.plugins.cap.kind).sort()).toEqual(Object.keys(kinds).sort());
    expect(Object.keys(vi.plugins.cap.kind).sort()).toEqual(Object.keys(kinds).sort());
  });

  it.each(Object.entries(kinds))('%s: thêm, hoặc đổi bất kỳ trường con nào, đều hiện ở phần khác biệt', (kind, schema) => {
    const before = sample(schema, 0);
    expect(diffCapabilities({} as never, { [kind]: before } as never).map((d) => d.kind)).toEqual([kind]);
    const fields = (schema.items ?? schema).properties;
    for (const f of Object.keys(fields ?? {})) {
      const after = structuredClone(before) as never;
      const target = (Array.isArray(after) ? after[0] : after) as Record<string, unknown>;
      target[f] = sample(fields![f]!, 1);
      expect(diffCapabilities({ [kind]: before } as never, { [kind]: after } as never), `${kind}.${f}`).toHaveLength(1);
    }
  });

  it('năng lực giao diện chưa biết vẫn hiện, kèm nhãn nhạy cảm', () => {
    const caps = { root_shell: ['x'] } as never;
    const diff = diffCapabilities({} as never, caps);
    expect(diff).toEqual([{ kind: 'root_shell', added: ['x'], removed: [] }]);
    wrap(<CapabilityDiffView diff={diff} />);
    expect(screen.getByTestId('wk-capability-diff')).toHaveTextContent(`root_shell${en.plugins.cap.risk.high}`);
  });

  it('hash lệch nhưng năng lực giống nhau: báo phần khác của manifest đã đổi, không nói "không có khác biệt"', () => {
    wrap(<CapabilityDiffView diff={[]} />);
    expect(screen.getByTestId('wk-capability-diff-other')).toHaveTextContent(/another part of the manifest changed/);
  });
});
