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
    // PR-06 (G13): the labels come from the core_api catalog (risk L3, personal data name + e-mail)
    expect(pii[0]!.closest('li')).toHaveTextContent('users_contact');
    expect(pii[0]!).toHaveTextContent('personal data: name, e-mail');
    expect(within(row).getByTestId('wk-capability-risk')).toHaveAttribute('data-risk', 'L3');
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

// PR-06 (gap G13): risk and personal data come from contracts/core-api/catalog.yaml, not from a hard-coded list.
describe('TestPR06_CatalogRiskLabels', () => {
  it('labels every L2+ core_read view and notify with the catalog risk, L1 views stay unlabeled', () => {
    render(
      <I18nextProvider i18n={i18n()}>
        <CapabilityList caps={{ core_read: ['users_public', 'group_members_public', 'stats_jobs'], notify: true } as never} />
      </I18nextProvider>,
    );
    const row = document.querySelector('[data-kind="core_read"]') as HTMLElement;
    const risks = within(row).getAllByTestId('wk-capability-risk');
    expect(risks.map((b) => [b.closest('li')?.querySelector('code')?.textContent, b.getAttribute('data-risk')])).toEqual([
      ['group_members_public', 'L2'],
      ['stats_jobs', 'L2'],
    ]);
    expect(within(row).getByTestId('wk-capability-pii')).toHaveTextContent('personal data: group membership');
    const notify = document.querySelector('[data-kind="notify"]') as HTMLElement;
    expect(within(notify).getByTestId('wk-capability-risk')).toHaveAttribute('data-risk', 'L2');
  });

  it('the approval diff flags an added L2 view', () => {
    const diff = diffCapabilities({ core_read: [] } as never, { core_read: ['stats_audit_daily'] } as never);
    render(
      <I18nextProvider i18n={i18n()}>
        <CapabilityDiffView diff={diff} />
      </I18nextProvider>,
    );
    expect(within(screen.getByTestId('wk-capability-diff')).getByTestId('wk-capability-risk')).toHaveTextContent('Risk L2');
  });
});

describe('datasets_read wildcards', () => {
  it('"*" and "core.*" carry the highest risk of the core datasets they cover; exact ids unchanged, an unmatched module wildcard is unknown', () => {
    render(
      <I18nextProvider i18n={i18n()}>
        <CapabilityList caps={{ datasets_read: ['*', 'core.*', 'core.jobs', 'inventory.*'] } as never} />
      </I18nextProvider>,
    );
    const row = document.querySelector('[data-kind="datasets_read"]') as HTMLElement;
    const labelled = within(row)
      .getAllByTestId('wk-capability-risk')
      .map((b) => [b.closest('li')?.querySelector('code')?.textContent, b.getAttribute('data-risk')]);
    expect(labelled).toEqual([
      ['*', 'L2'],
      ['core.*', 'L2'],
      ['core.jobs', 'L2'],
      ['inventory.*', 'unknown'],
    ]);
  });
});


describe('unmatched datasets_read wildcard', () => {
  it('shows the unknown (highest) risk badge when the wildcard matches no core dataset', () => {
    render(
      <I18nextProvider i18n={i18n()}>
        <CapabilityList caps={{ datasets_read: ['otherplugin.*'] } as never} />
      </I18nextProvider>,
    );
    const row = document.querySelector('[data-kind="datasets_read"]') as HTMLElement;
    const badge = within(row).getByTestId('wk-capability-risk');
    expect(badge).toHaveAttribute('data-risk', 'unknown');
    expect(badge).toHaveTextContent('Risk unknown');
  });
});
