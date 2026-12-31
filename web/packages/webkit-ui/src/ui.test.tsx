import React from 'react';
import { describe, expect, it, vi } from 'vitest';
import '@testing-library/jest-dom/vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { I18nextProvider } from 'react-i18next';
import { z } from 'zod';
import { ApiError, ERROR_CODES, createWebkitI18n } from '@hieunyit/webkit-core';
import {
  Button,
  ConfirmDialog,
  Conflict412Dialog,
  DataRegion,
  DataTable,
  DetailPage,
  Dialog,
  EnvBadge,
  FormErrorSummary,
  FormField,
  FormPage,
  Input,
  SafeExternalLink,
  Switch,
  Wizard,
  applyProblemErrorsToForm,
  useWebkitForm,
} from './index';

function withI18n(ui: React.ReactElement) {
  const i18n = createWebkitI18n('vi');
  return render(<I18nextProvider i18n={i18n}>{ui}</I18nextProvider>);
}

describe('UI-04 Four data states & UI-05 primitives', () => {
  it('links a switch to its field description and allows keyboard focus', async () => {
    withI18n(
      <FormField label="Notifications" description="Daily digest">
        <Switch checked onCheckedChange={vi.fn()} />
      </FormField>,
    );
    await userEvent.setup().tab();
    const toggle = screen.getByRole('switch', { name: 'Notifications' });
    expect(toggle).toHaveFocus();
    expect(toggle).toHaveAccessibleDescription('Daily digest');
  });

  it('renders loading, empty (initial & filtered), error with request_id, and forbidden states', () => {
    const onCreate = vi.fn();
    const onClear = vi.fn();
    const onRetry = vi.fn();

    const { rerender } = withI18n(
      <DataRegion isLoading={true}>
        <div>content</div>
      </DataRegion>,
    );
    expect(screen.getByTestId('wk-loading-state')).toBeInTheDocument();

    const i18n = createWebkitI18n('vi');
    rerender(
      <I18nextProvider i18n={i18n}>
        <DataRegion isLoading={false} isEmpty={true} filtered={false} onCreate={onCreate}>
          <div>content</div>
        </DataRegion>
      </I18nextProvider>,
    );
    expect(screen.getByTestId('wk-empty-state')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Tạo mới' }));
    expect(onCreate).toHaveBeenCalledTimes(1);

    rerender(
      <I18nextProvider i18n={i18n}>
        <DataRegion
          isLoading={false}
          isEmpty={true}
          filtered={true}
          onClearFilters={onClear}
          emptyTitle="Chưa có nhóm nào"
          emptyDescription="Tạo nhóm đầu tiên"
        >
          <div>content</div>
        </DataRegion>
      </I18nextProvider>,
    );
    // A filtered empty list says "no match", not the page's "nothing yet" title.
    expect(screen.getByText('Không có kết quả phù hợp')).toBeInTheDocument();
    expect(screen.queryByText('Chưa có nhóm nào')).not.toBeInTheDocument();
    expect(screen.queryByText('Tạo nhóm đầu tiên')).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Xoá bộ lọc' }));
    expect(onClear).toHaveBeenCalledTimes(1);

    const apiErr = new ApiError({
      status: 500,
      requestId: 'req-xyz-999',
      problem: { type: 'x', title: 'Server error', status: 500, code: ERROR_CODES.INTERNAL },
    });
    rerender(
      <I18nextProvider i18n={i18n}>
        <DataRegion isLoading={false} error={apiErr} onRetry={onRetry}>
          <div>content</div>
        </DataRegion>
      </I18nextProvider>,
    );
    expect(screen.getByTestId('wk-error-state')).toBeInTheDocument();
    expect(screen.getByText('req-xyz-999')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Thử lại' }));
    expect(onRetry).toHaveBeenCalledTimes(1);

    rerender(
      <I18nextProvider i18n={i18n}>
        <DataRegion isLoading={false} error={apiErr} compact onRetry={onRetry}>
          <div>content</div>
        </DataRegion>
      </I18nextProvider>,
    );
    expect(screen.getByTestId('wk-error-state')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Thử lại' }));
    expect(onRetry).toHaveBeenCalledTimes(2);

    rerender(
      <I18nextProvider i18n={i18n}>
        <DataRegion isLoading={false} isForbidden={true} requiredPermission="audit:read" scope="global">
          <div>content</div>
        </DataRegion>
      </I18nextProvider>,
    );
    expect(screen.getByTestId('wk-forbidden-state')).toBeInTheDocument();
    expect(screen.getByText(/audit:read/)).toBeInTheDocument();
  });

  it('UI-05 & 5.4: EnvBadge always shows PROD text; SafeExternalLink blocks javascript:; ConfirmDialog enforces typing', () => {
    const onConfirm = vi.fn();
    withI18n(
      <div>
        <EnvBadge env="production" />
        <SafeExternalLink href="https://example.com">Valid Link</SafeExternalLink>
        <SafeExternalLink href="javascript:alert(1)">Bad Link</SafeExternalLink>
        <Button disabledReason="Missing permission">Locked Action</Button>
        <ConfirmDialog
          open={true}
          onClose={() => undefined}
          onConfirm={onConfirm}
          title="Delete item"
          affectedCount={3}
          requireConfirmText="prod-db"
        />
      </div>,
    );

    expect(screen.getByText('PROD')).toHaveAttribute('data-env-tier', 'prod');
    const validLink = screen.getByRole('link', { name: /Valid Link/, hidden: true });
    expect(validLink).toHaveAttribute('rel', 'noopener noreferrer');
    expect(screen.queryByRole('link', { name: /Bad Link/ })).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Locked Action', hidden: true })).toBeDisabled();

    const confirmBtn = screen.getByRole('button', { name: 'Xác nhận' });
    expect(confirmBtn).toBeDisabled();
    fireEvent.change(screen.getByPlaceholderText('prod-db'), { target: { value: 'prod-db' } });
    expect(confirmBtn).not.toBeDisabled();
    fireEvent.click(confirmBtn);
    expect(onConfirm).toHaveBeenCalledTimes(1);
  });
});

describe('UI-06 DataTable & UI-07 Form 422/412 & UI-03 Templates', () => {
  it('keeps selection first when moving a data column to the left edge', () => {
    withI18n(
      <DataTable
        tableId="test.reorder"
        enableSelection
        data={[{ id: '1', name: 'Alpha' }]}
        columns={[{ id: 'name', accessorKey: 'name', header: 'Name' }, { id: 'id', accessorKey: 'id', header: 'ID' }]}
      />,
    );
    fireEvent.click(screen.getByRole('button', { name: 'Cột' }));
    const move = screen.getByRole('button', { name: 'Chuyển ID sang trái' });
    fireEvent.click(move);
    fireEvent.click(move);
    const cells = screen.getAllByRole('columnheader');
    expect(cells[0]?.querySelector('input[type=checkbox]')).toBeInTheDocument();
    expect(cells[1]).toHaveTextContent('ID');
    expect(cells[2]).toHaveTextContent('Name');
  });

  it('UI-06: DataTable supports sorting, selection, bulk actions, CSV export and persists column prefs', () => {
    const onOrderBy = vi.fn();
    const onBulk = vi.fn();
    const onExport = vi.fn();

    withI18n(
      <DataTable
        tableId="test.items"
        data={[
          { id: '1', name: 'Alpha' },
          { id: '2', name: 'Beta' },
        ]}
        columns={[{ id: 'name', accessorKey: 'name', header: 'Name' }]}
        enableSelection
        bulkActions={[{ id: 'archive', label: 'Archive', onAction: onBulk }]}
        orderBy=""
        onOrderByChange={onOrderBy}
        onExportCsv={onExport}
      />,
    );

    fireEvent.click(screen.getByRole('button', { name: 'Name' }));
    expect(onOrderBy).toHaveBeenCalledWith('name');

    fireEvent.click(screen.getByLabelText('Chọn dòng 1'));
    expect(screen.getByTestId('wk-bulk-bar')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Archive' }));
    expect(onBulk).toHaveBeenCalledWith([{ id: '1', name: 'Alpha' }], expect.objectContaining({ selection: { kind: 'ids', rows: [{ id: '1', name: 'Alpha' }] } }));

    fireEvent.click(screen.getByRole('button', { name: 'Xuất CSV' }));
    expect(onExport).toHaveBeenCalledTimes(1);
    // Bố cục chỉ được lưu (cache cục bộ, server nếu có) khi người dùng đổi cột.
    expect(window.localStorage.getItem('wk.table.test.items')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Cột' }));
    fireEvent.click(screen.getByRole('checkbox', { name: 'Name' }));
    expect(window.localStorage.getItem('wk.table.test.items')).toBeTruthy();
  });

  it('UI-07: maps 422 RFC 9457 pointer errors to fields and shows unmapped errors + 412 dialog', async () => {
    const schema = z.object({ email: z.string() });
    function TestForm() {
      const form = useWebkitForm(schema, { defaultValues: { email: '' } });
      const [unmapped, setUnmapped] = React.useState<string[]>([]);
      const trigger422 = () => {
        const err = new ApiError({
          status: 422,
          problem: {
            type: 'x',
            title: 'Validation failed',
            status: 422,
            code: ERROR_CODES.VALIDATION_FAILED,
            errors: [
              { pointer: '/email', code: 'invalid_format', message: 'Email không hợp lệ' },
              { parameter: 'scope', code: 'invalid_format', message: 'Scope invalid' },
            ],
          },
        });
        setUnmapped(applyProblemErrorsToForm(err, form.setError, ['email']));
      };
      return (
        <div>
          <FormErrorSummary errors={unmapped} />
          <FormField label="Email" error={form.formState.errors.email?.message}>
            <Input {...form.register('email')} />
          </FormField>
          <button type="button" onClick={trigger422}>
            Trigger 422
          </button>
          <Conflict412Dialog
            open={true}
            onClose={() => undefined}
            localValues={{ name: 'Mine' }}
            serverValues={{ name: 'Theirs' }}
            onReloadLatest={() => undefined}
          />
        </div>
      );
    }

    withI18n(<TestForm />);
    fireEvent.click(screen.getByText('Trigger 422'));
    expect(await screen.findByText('Sai định dạng.')).toBeInTheDocument();
    expect(screen.getByText('scope: Sai định dạng.')).toBeInTheDocument();
    expect(screen.getByText('Mine')).toBeInTheDocument();
    expect(screen.getByText('Theirs')).toBeInTheDocument();
  });

  it('UI-03: DetailPage includes History tab and Wizard steps forward', () => {
    const onFinish = vi.fn();
    withI18n(
      <div>
        <DetailPage
          title="Server 01"
          tabs={[{ id: 'info', label: 'Info', content: <div>Details</div> }]}
          history={{
            events: [
              {
                id: 'ev1',
                occurred_at: '2026-12-10T02:15:00Z',
                action: 'resource.create',
                module: 'inventory',
                result: 'success',
                actor: { type: 'user', name: 'Alice' },
                target: { type: 'resource', id: 'r1', name: 'r1' },
                request_id: 'req-1',
                ip: '127.0.0.1',
                user_agent: 'test',
              },
            ],
          }}
        />
        <Wizard
          title="Import"
          onFinish={onFinish}
          steps={[
            { id: 's1', title: 'Step 1', content: <div>Upload</div> },
            { id: 's2', title: 'Step 2', content: <div>Confirm</div> },
          ]}
        />
      </div>,
    );

    fireEvent.click(screen.getByRole('tab', { name: /Lịch sử/ }));
    expect(screen.getByText('resource.create')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Tiếp theo' }));
    expect(screen.getByText('Confirm')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Hoàn tất' }));
    expect(onFinish).toHaveBeenCalledTimes(1);
  });
});

describe('UI-10 Dialog focus trap', () => {
  it('moves focus in, cycles Tab/Shift+Tab inside, and restores focus on close', async () => {
    function Host() {
      const [open, setOpen] = React.useState(false);
      return (
        <>
          <button onClick={() => setOpen(true)}>opener</button>
          <Dialog open={open} onClose={() => setOpen(false)} title="T" footer={<button>last</button>}>
            <input aria-label="field" />
          </Dialog>
        </>
      );
    }
    withI18n(<Host />);
    const opener = screen.getByText('opener');
    opener.focus();
    fireEvent.click(opener);
    const field = screen.getByLabelText('field');
    await waitFor(() => expect(field).toHaveFocus());
    const last = screen.getByText('last');
    const user = userEvent.setup();
    await user.tab();
    expect(last).toHaveFocus();
    await user.tab();
    expect(screen.getByRole('button', { name: /Đóng|Close/ })).toHaveFocus();
    await user.tab({ shift: true });
    expect(last).toHaveFocus();
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    await waitFor(() => expect(opener).toHaveFocus(), { timeout: 2000 });
  });

  it('EnvBadge shows unknown environments by name instead of forcing DEV', () => {
    render(<EnvBadge env="uat" />);
    expect(screen.getByText('UAT')).toBeInTheDocument();
  });
});

describe('UI-11 Form and Dialog consistency', () => {
  it('supports standard dialog size presets while custom widths remain available', () => {
    const { rerender } = withI18n(<Dialog open onClose={() => undefined} title="Small" size="sm">content</Dialog>);
    expect(screen.getByRole('dialog')).toHaveClass('max-w-[420px]');
    const i18n = createWebkitI18n('vi');
    rerender(<I18nextProvider i18n={i18n}><Dialog open onClose={() => undefined} title="Wide" size="xl">content</Dialog></I18nextProvider>);
    expect(screen.getByRole('dialog')).toHaveClass('max-w-5xl');
    rerender(<I18nextProvider i18n={i18n}><Dialog open onClose={() => undefined} title="Custom" size="sm" maxWidthClass="max-w-4xl">content</Dialog></I18nextProvider>);
    expect(screen.getByRole('dialog')).toHaveClass('max-w-4xl');
  });

  it('asks before discarding dirty FormPage values from Cancel', () => {
    const onCancel = vi.fn();
    withI18n(<FormPage title="Edit" isDirty onCancel={onCancel} onSubmit={(e) => e.preventDefault()}><Input aria-label="Name" /></FormPage>);
    fireEvent.click(screen.getByRole('button', { name: 'Huỷ' }));
    expect(screen.getByText('Bỏ thay đổi chưa lưu?')).toBeInTheDocument();
    expect(onCancel).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'Bỏ thay đổi' }));
    expect(onCancel).toHaveBeenCalledTimes(1);
  });
});
