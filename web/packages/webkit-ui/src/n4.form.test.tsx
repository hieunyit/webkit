import React, { useState } from 'react';
import { describe, expect, it, vi } from 'vitest';
import '@testing-library/jest-dom/vitest';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { I18nextProvider } from 'react-i18next';
import { z } from 'zod';
import { ApiError, ERROR_CODES, createWebkitI18n } from '@hieunyit/webkit-core';
import {
  FormDialog,
  FormErrorSummary,
  FormField,
  FormPage,
  Input,
  NavigationGuardContext,
  UnsavedChangesGuard,
  applyProblemErrorsToForm,
  flattenFormValues,
  isConflict412,
  useConflict412,
  useWebkitForm,
  versionIfMatch,
} from './index';

function withI18n(ui: React.ReactElement) {
  return render(<I18nextProvider i18n={createWebkitI18n('vi')}>{ui}</I18nextProvider>);
}

const conflictError = () =>
  new ApiError({
    status: 412,
    problem: { type: 'about:blank', title: 'Precondition failed', status: 412, code: ERROR_CODES.ETAG_MISMATCH } as never,
  });

const schema = z.object({ name: z.string().min(1), description: z.string() });

/** Form sửa kiểu module: FormDialog + useConflict412, PATCH giả lập do test điều khiển. */
function EditForm({ save, latest }: { save: (ifMatch: string | undefined) => Promise<void>; latest: () => { name: string; description: string; version: number } }) {
  const [errors, setErrors] = useState<string[]>([]);
  const form = useWebkitForm(schema, { defaultValues: { name: 'Ops', description: 'old' } });
  const conflict = useConflict412({
    form,
    initialIfMatch: versionIfMatch(1),
    loadLatest: async () => {
      const l = latest();
      return { values: { name: l.name, description: l.description }, etag: versionIfMatch(l.version) };
    },
    fieldLabels: { name: 'Tên', description: 'Mô tả' },
  });
  const onSubmit = form.handleSubmit(async () => {
    try {
      await save(conflict.ifMatch);
    } catch (err) {
      if (await conflict.handle(err)) return;
      setErrors(applyProblemErrorsToForm(err, form.setError));
    }
  });
  return (
    <FormDialog open onClose={() => undefined} title="Sửa nhóm" onSubmit={onSubmit} conflict={conflict} isDirty={form.formState.isDirty}>
      <FormErrorSummary errors={errors} />
      <FormField label="Tên">
        <Input {...form.register('name')} />
      </FormField>
      <FormField label="Mô tả">
        <Input {...form.register('description')} />
      </FormField>
      <span data-testid="if-match">{conflict.ifMatch}</span>
    </FormDialog>
  );
}

describe('N4 UI-07: xử lý 412 chuẩn trong FormDialog (useConflict412)', () => {
  it('TestN_10_Conflict412_DialogComparesAndReloadsLatest', async () => {
    const user = userEvent.setup();
    const save = vi.fn(async (_ifMatch: string | undefined) => {
      throw conflictError();
    });
    const latest = vi.fn(() => ({ name: 'Ops team', description: 'server', version: 5 }));
    withI18n(<EditForm save={save} latest={latest} />);

    const name = screen.getByLabelText('Tên');
    await user.clear(name);
    await user.type(name, 'Mine');
    await user.click(screen.getByRole('button', { name: 'Lưu' }));

    // Hộp so sánh được nạp lười và hiện giá trị của người dùng cạnh bản mới trên máy chủ.
    expect(await screen.findByText('Người khác vừa sửa mục này.', { selector: 'h2' })).toBeInTheDocument();
    expect(save).toHaveBeenCalledWith('"v1"');
    expect(screen.getByText('Mine')).toBeInTheDocument();
    expect(screen.getByText('Ops team')).toBeInTheDocument();
    expect(screen.getByText('server')).toBeInTheDocument();
    expect(latest).toHaveBeenCalledTimes(1);

    // "Tải bản mới nhất": form nạp bản server, If-Match lần ghi sau là version mới.
    await user.click(screen.getByRole('button', { name: /Tải bản mới nhất/ }));
    await waitFor(() => expect(screen.queryByText('Bản mới trên máy chủ')).not.toBeInTheDocument());
    expect(screen.getByLabelText('Tên')).toHaveValue('Ops team');
    expect(screen.getByLabelText('Mô tả')).toHaveValue('server');
    expect(screen.getByTestId('if-match')).toHaveTextContent('"v5"');
    // Lỗi 412 không lọt xuống phần tóm tắt lỗi của form.
    expect(screen.queryByTestId('wk-form-error-summary')).not.toBeInTheDocument();
  });

  it('TestN_10_Conflict412_OtherErrorsFallThrough', async () => {
    const user = userEvent.setup();
    const save = vi.fn(async () => {
      throw new ApiError({ status: 409, problem: { type: 'about:blank', title: 'Trùng', status: 409, code: 'conflict', detail: 'Tên đã tồn tại' } as never });
    });
    withI18n(<EditForm save={save} latest={() => ({ name: 'x', description: '', version: 2 })} />);
    await user.click(screen.getByRole('button', { name: 'Lưu' }));
    expect(await screen.findByText('Xung đột với dữ liệu hiện có.')).toBeInTheDocument();
    expect(screen.queryByText('Bản mới trên máy chủ')).not.toBeInTheDocument();
  });

  it('TestR_3_Conflict412_LoadLatestFailureShowsTheError', async () => {
    const user = userEvent.setup();
    const save = vi.fn(async () => {
      throw conflictError();
    });
    const latest = () => {
      throw new Error('offline');
    };
    withI18n(<EditForm save={save} latest={latest} />);
    await user.click(screen.getByRole('button', { name: 'Lưu' }));
    // Không tải được bản mới: lỗi 412 phải hiện ra, không bị nuốt.
    expect(await screen.findByTestId('wk-form-error-summary')).toBeInTheDocument();
    expect(screen.queryByText('Bản mới trên máy chủ')).not.toBeInTheDocument();
  });

  it('TestN_10_Conflict412_Helpers', () => {
    expect(versionIfMatch(3)).toBe('"v3"');
    expect(versionIfMatch(undefined)).toBeUndefined();
    expect(isConflict412(conflictError())).toBe(true);
    expect(isConflict412(new Error('x'))).toBe(false);
    expect(flattenFormValues({ core: { smtp: { port: 25 } }, tags: ['a', 'b'] })).toEqual({ 'core.smtp.port': 25, tags: ['a', 'b'] });
  });
});

describe('N4: cảnh báo rời trang khi form chưa lưu', () => {
  it('TestN_10_UnsavedGuard_UsesAppNavigationGuard', () => {
    const seen: boolean[] = [];
    const Guard = ({ when }: { when: boolean }) => {
      seen.push(when);
      return null;
    };
    const add = vi.spyOn(window, 'addEventListener');
    const { rerender } = withI18n(
      <NavigationGuardContext.Provider value={Guard}>
        <FormPage title="Sửa" onSubmit={() => undefined} isDirty>
          <span>x</span>
        </FormPage>
      </NavigationGuardContext.Provider>,
    );
    expect(seen.at(-1)).toBe(true);
    // Guard của app (useBlocker) lo cả beforeunload: webkit-ui không gắn thêm listener riêng.
    expect(add.mock.calls.some(([type]) => type === 'beforeunload')).toBe(false);
    rerender(
      <I18nextProvider i18n={createWebkitI18n('vi')}>
        <NavigationGuardContext.Provider value={Guard}>
          <FormPage title="Sửa" onSubmit={() => undefined} isDirty isSubmitting>
            <span>x</span>
          </FormPage>
        </NavigationGuardContext.Provider>
      </I18nextProvider>,
    );
    // Đang gửi (lần ghi thành công có thể điều hướng ngay) thì không chặn.
    expect(seen.at(-1)).toBe(false);
    add.mockRestore();
  });

  it('TestN_10_UnsavedGuard_FallsBackToBeforeUnload', () => {
    const add = vi.spyOn(window, 'addEventListener');
    const { unmount } = render(<UnsavedChangesGuard when />);
    expect(add.mock.calls.some(([type]) => type === 'beforeunload')).toBe(true);
    const ev = new Event('beforeunload', { cancelable: true });
    window.dispatchEvent(ev);
    expect(ev.defaultPrevented).toBe(true);
    unmount();
    add.mockRestore();
  });
});
