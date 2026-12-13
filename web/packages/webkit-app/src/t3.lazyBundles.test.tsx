import React, { Suspense } from 'react';
import { describe, expect, it, vi } from 'vitest';
import '@testing-library/jest-dom/vitest';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { I18nextProvider, useTranslation } from 'react-i18next';
import { createWebkitI18n } from '@hieunyit/webkit-core';

// Chunk i18n tải lỗi (mất mạng, bản deploy cũ): phải ra trang lỗi thử lại được, không treo và tải lại vô hạn.
const load = vi.hoisted(() => ({ calls: 0, fail: true }));
vi.mock('./i18n/settings.vi.json', () => ({
  get default() {
    load.calls += 1;
    if (load.fail) throw new Error('chunk failed');
    return { t3: { ok: 'Đã tải' } };
  },
}));
import { RequireBundle } from './i18n/lazyBundles';

class Boundary extends React.Component<{ children: React.ReactNode }, { failed: boolean }> {
  state = { failed: false };
  static getDerivedStateFromError() {
    return { failed: true };
  }
  render() {
    return this.state.failed ? <button onClick={() => this.setState({ failed: false })}>retry</button> : this.props.children;
  }
}
function Text() {
  return <p>{useTranslation('core').t('t3.ok')}</p>;
}

describe('TestT_3 lazyBundles', () => {
  it('lỗi tải: hiện lỗi một lần, không lặp; thử lại thì tải được', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => undefined);
    render(
      <I18nextProvider i18n={createWebkitI18n('vi')}>
        <Boundary>
          <Suspense fallback="…">
            <RequireBundle name="settings">
              <Text />
            </RequireBundle>
          </Suspense>
        </Boundary>
      </I18nextProvider>,
    );
    const retry = await screen.findByRole('button', { name: 'retry' });
    const calls = load.calls;
    await act(async () => void (await new Promise((r) => setTimeout(r, 100))));
    expect(load.calls).toBe(calls);
    load.fail = false;
    fireEvent.click(retry);
    expect(await screen.findByText('Đã tải')).toBeInTheDocument();
  });
});
