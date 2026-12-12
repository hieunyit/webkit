import React from 'react';
import { describe, expect, it } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import { I18nextProvider } from 'react-i18next';
import { createWebkitI18n } from '@hieunyit/webkit-core';
import { CapabilityDiffView, CapabilityList, diffCapabilities } from './pages/admin/plugins/capabilities';
import enPlugins from './i18n/plugins.en.json';

// P6 mục 9: core_read users_contact (e-mail người dùng, PII) là năng lực riêng, hiện rõ trong danh sách năng lực và
// phần khác biệt khi duyệt; users_public không mang nhãn PII.
function i18n() {
  const i = createWebkitI18n('en');
  i.addResourceBundle('en', 'core', enPlugins, true, true);
  return i;
}

describe('TestP_6_UsersContactCapabilityShown', () => {
  it('capability list marks users_contact as personal data, users_public not', () => {
    render(
      <I18nextProvider i18n={i18n()}>
        <CapabilityList caps={{ core_read: ['users_public', 'users_contact'] } as never} />
      </I18nextProvider>,
    );
    const row = document.querySelector('[data-kind="core_read"]') as HTMLElement;
    expect(within(row).getByText('users_contact')).toBeInTheDocument();
    expect(within(row).getByText('users_public')).toBeInTheDocument();
    const pii = within(row).getAllByTestId('wk-capability-pii');
    expect(pii).toHaveLength(1);
    expect(pii[0]!.previousSibling?.textContent).toBe('users_contact');
    expect(pii[0]!).toHaveTextContent(enPlugins.plugins.cap.pii);
  });

  it('approval diff shows an added users_contact with the PII label', () => {
    const diff = diffCapabilities({ core_read: ['users_public'] } as never, { core_read: ['users_public', 'users_contact'] } as never);
    expect(diff).toEqual([{ kind: 'core_read', added: ['users_contact'], removed: [] }]);
    render(
      <I18nextProvider i18n={i18n()}>
        <CapabilityDiffView diff={diff} />
      </I18nextProvider>,
    );
    const view = screen.getByTestId('wk-capability-diff');
    expect(view).toHaveTextContent('users_contact');
    expect(within(view).getByTestId('wk-capability-pii')).toBeInTheDocument();
  });
});
