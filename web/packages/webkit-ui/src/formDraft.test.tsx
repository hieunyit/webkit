import React, { useEffect } from 'react';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { act, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { z } from 'zod';
import { SESSION_LOST_EVENT, setDraftOwner } from '@hieunyit/webkit-core';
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

beforeEach(() => setDraftOwner('u1'));
afterEach(() => {
  sessionStorage.clear();
  setDraftOwner(null);
});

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
    expect(stored).toEqual({ owner: 'u1', values: { name: 'Alice', note: { text: 'hello' } } });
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
    sessionStorage.setItem('wk:draft:k3', JSON.stringify({ owner: 'u1', values: { name: 'Draft name' } }));
    render(<Editor draftKey="k3" server={{ name: 'Server name', password: '', note: { text: 'server text', otp_code: '' } }} />);
    expect(await screen.findByDisplayValue('Draft name')).toBeInTheDocument();
    expect(screen.getByLabelText('text')).toHaveValue('server text');
  });

  it('một trường con bị bỏ khỏi nháp vẫn giữ giá trị hiện tại (gộp sâu)', async () => {
    sessionStorage.setItem('wk:draft:k4', JSON.stringify({ owner: 'u1', values: { note: { text: 'draft text' } } }));
    render(<Editor draftKey="k4" server={{ name: 'S', password: '', note: { text: 'server text', otp_code: '999' } }} />);
    expect(await screen.findByDisplayValue('draft text')).toBeInTheDocument();
    expect(screen.getByLabelText('otp')).toHaveValue('999');
    expect(screen.getByLabelText('name')).toHaveValue('S');
  });

  it('người khác đăng nhập trên cùng tab thì không khôi phục và bỏ nháp; chưa biết người dùng thì không lưu', async () => {
    sessionStorage.setItem('wk:draft:k5', JSON.stringify({ owner: 'someone-else', values: { name: 'Their edits' } }));
    render(<Editor draftKey="k5" />);
    expect(screen.getByLabelText('name')).toHaveValue('');
    expect(sessionStorage.getItem('wk:draft:k5')).toBeNull();

    setDraftOwner(null);
    const user = userEvent.setup();
    await user.type(screen.getByLabelText('name'), 'x');
    act(() => {
      window.dispatchEvent(new Event(SESSION_LOST_EVENT));
    });
    expect(sessionStorage.getItem('wk:draft:k5')).toBeNull();
  });
});
