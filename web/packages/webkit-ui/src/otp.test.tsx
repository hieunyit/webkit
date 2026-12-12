import React, { useState } from 'react';
import { describe, expect, it } from 'vitest';
import '@testing-library/jest-dom/vitest';
import { render, screen, fireEvent } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { I18nextProvider } from 'react-i18next';
import { createWebkitI18n } from '@hieunyit/webkit-core';
import { OtpField } from './index';

function Harness({ onValue }: { onValue?: (v: string) => void }) {
  const [v, setV] = useState('');
  return (
    <OtpField
      label="Mã xác thực"
      value={v}
      onChange={(x) => {
        setV(x);
        onValue?.(x);
      }}
    />
  );
}
const setup = (onValue?: (v: string) => void) =>
  render(
    <I18nextProvider i18n={createWebkitI18n('vi')}>
      <Harness onValue={onValue} />
    </I18nextProvider>,
  );
const cells = () => screen.getAllByRole('textbox') as HTMLInputElement[];

describe('OtpField', () => {
  it('có 6 ô, một nhóm có label, thuộc tính a11y', () => {
    setup();
    expect(cells()).toHaveLength(6);
    expect(screen.getByRole('group', { name: 'Mã xác thực' })).toBeInTheDocument();
    expect(cells()[0]).toHaveAttribute('autocomplete', 'one-time-code');
    expect(cells()[0]).toHaveAttribute('inputmode', 'numeric');
  });

  it('gõ tự chuyển ô, bỏ ký tự không phải số', async () => {
    const user = userEvent.setup();
    let last = '';
    setup((v) => (last = v));
    await user.click(cells()[0]!);
    await user.keyboard('4a81');
    expect(last).toBe('481');
    expect(cells()[3]).toHaveFocus();
  });

  it('dán cả mã vào ô bất kỳ', () => {
    let last = '';
    setup((v) => (last = v));
    fireEvent.paste(cells()[2]!, { clipboardData: { getData: () => '12 34-56' } });
    expect(last).toBe('123456');
    expect(cells().map((c) => c.value).join('')).toBe('123456');
    expect(cells()[5]).toHaveFocus();
  });

  it('Backspace xoá ô rồi lùi về ô trước', async () => {
    const user = userEvent.setup();
    let last = '';
    setup((v) => (last = v));
    await user.click(cells()[0]!);
    await user.keyboard('12');
    expect(cells()[2]).toHaveFocus();
    await user.keyboard('{Backspace}');
    expect(last).toBe('1');
    expect(cells()[1]).toHaveFocus();
  });
});
