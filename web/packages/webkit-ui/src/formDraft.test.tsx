import React, { useEffect } from 'react';
import { afterEach, describe, expect, it } from 'vitest';
import { act, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { z } from 'zod';
import { SESSION_LOST_EVENT } from '@hieunyit/webkit-core';
import { useWebkitForm } from './components/Form';

const schema = z.object({ name: z.string(), password: z.string(), note: z.object({ text: z.string(), otp_code: z.string() }) });
const defaults = { name: '', password: '', note: { text: '', otp_code: '' } };

function Editor({ draftKey, server }: { draftKey?: string; server?: typeof defaults }) {
  const form = useWebkitForm(schema, { defaultValues: defaults, draftKey, draftAfterReset: Boolean(server) });
  useEffect(() => {
    if (server) form.reset(server);
  }, [server, form]);
  return (
    <form>
      <input aria-label="name" {...form.register('name')} />
      <input aria-label="password" {...form.register('password')} />
      <input aria-label="text" {...form.register('note.text')} />
      <input aria-label="otp" {...form.register('note.otp_code')} />
    </form>
  );
}

afterEach(() => sessionStorage.clear());

describe('useWebkitForm draftKey', () => {
  it('lưu bản nháp khi mất phiên, bỏ trường nhạy cảm, khôi phục một lần khi mở lại', async () => {
    const user = userEvent.setup();
    const { unmount } = render(<Editor draftKey="k1" />);
    await user.type(screen.getByLabelText('name'), 'Alice');
    await user.type(screen.getByLabelText('password'), 'hunter2');
    await user.type(screen.getByLabelText('text'), 'hello');
    await user.type(screen.getByLabelText('otp'), '123456');
    act(() => {
      window.dispatchEvent(new Event(SESSION_LOST_EVENT));
    });
    const stored = JSON.parse(sessionStorage.getItem('wk:draft:k1')!);
    expect(stored).toEqual({ name: 'Alice', note: { text: 'hello' } });
    unmount();

    const again = render(<Editor draftKey="k1" />);
    expect(screen.getByLabelText('name')).toHaveValue('Alice');
    expect(screen.getByLabelText('text')).toHaveValue('hello');
    expect(screen.getByLabelText('password')).toHaveValue('');
    expect(sessionStorage.getItem('wk:draft:k1')).toBeNull();
    again.unmount();
    render(<Editor draftKey="k1" />);
    expect(screen.getByLabelText('name')).toHaveValue('');
  });

  it('form chưa sửa thì không lưu; không có draftKey thì không lưu', async () => {
    render(<Editor draftKey="k2" />);
    act(() => {
      window.dispatchEvent(new Event(SESSION_LOST_EVENT));
    });
    expect(sessionStorage.getItem('wk:draft:k2')).toBeNull();
  });

  it('draftAfterReset: bản nháp đè lên dữ liệu server nạp bằng reset()', async () => {
    sessionStorage.setItem('wk:draft:k3', JSON.stringify({ name: 'Draft name' }));
    render(<Editor draftKey="k3" server={{ name: 'Server name', password: '', note: { text: 'server text', otp_code: '' } }} />);
    expect(await screen.findByDisplayValue('Draft name')).toBeInTheDocument();
    expect(screen.getByLabelText('text')).toHaveValue('server text');
  });
});
