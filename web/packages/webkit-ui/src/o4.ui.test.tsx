import React, { useState } from 'react';
import { describe, expect, it, vi } from 'vitest';
import '@testing-library/jest-dom/vitest';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { axe } from 'vitest-axe';
import { I18nextProvider } from 'react-i18next';
import { ThemeProvider, createWebkitI18n } from '@hieunyit/webkit-core';
import { ConfirmDialog, CopyableValue, DataTable, Dialog, FormDialog, Input } from './index';

type Row = { id: string; name: string; code: string };
const data: Row[] = [
  { id: 'r1', name: 'Alpha', code: 'A-1' },
  { id: 'r2', name: 'Beta', code: 'B-2' },
];
const columns = [
  { id: 'name', accessorKey: 'name', header: 'Name', size: 120 },
  { id: 'code', accessorKey: 'code', header: 'Code', size: 90, cell: ({ getValue }: { getValue: () => unknown }) => <CopyableValue value={String(getValue())} /> },
  { id: 'note', header: 'Note', cell: () => 'n' },
];

function withI18n(ui: React.ReactNode) {
  return <I18nextProvider i18n={createWebkitI18n('vi')}>{ui}</I18nextProvider>;
}

function renderTable(props: Partial<React.ComponentProps<typeof DataTable<Row>>> = {}) {
  const onRowClick = vi.fn();
  const utils = render(
    withI18n(<DataTable<Row> tableId={`o4.${Math.random()}`} data={data} columns={columns} onRowClick={onRowClick} {...props} />),
  );
  return { ...utils, onRowClick };
}

const rowOf = (text: string) => screen.getByText(text).closest('tr') as HTMLTableRowElement;

describe('O4 C1: DataTable', () => {
  it('TestO_C1_rowKeyboard: dòng có tabIndex, Enter/Space mở dòng; phím trong nút con không mở', async () => {
    const { onRowClick, container } = renderTable();
    const row = rowOf('Alpha');
    expect(row).toHaveAttribute('tabindex', '0');
    expect(row.className).toMatch(/focus-visible/);
    row.focus();
    fireEvent.keyDown(row, { key: 'Enter' });
    fireEvent.keyDown(row, { key: ' ' });
    expect(onRowClick).toHaveBeenCalledTimes(2);
    expect(onRowClick).toHaveBeenCalledWith(data[0]);
    // Enter trên nút copy bên trong dòng không mở dòng.
    const copyBtn = within(row).getByRole('button', { name: /A-1/ });
    fireEvent.keyDown(copyBtn, { key: 'Enter' });
    expect(onRowClick).toHaveBeenCalledTimes(2);
    expect((await axe(container)).violations).toEqual([]);
  });

  it('TestO_C1_copyStopsPropagation: bấm CopyableValue không mở dòng', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.assign(navigator, { clipboard: { writeText } });
    const { onRowClick } = renderTable();
    const row = rowOf('Alpha');
    await act(async () => {
      fireEvent.click(within(row).getByRole('button', { name: /A-1/ }));
    });
    expect(writeText).toHaveBeenCalledWith('A-1');
    expect(onRowClick).not.toHaveBeenCalled();
    fireEvent.click(within(row).getByText('Alpha'));
    expect(onRowClick).toHaveBeenCalledTimes(1);
  });

  it('TestO_C1_columnMenu: click ra ngoài đóng menu; Esc đóng menu mà không bỏ chọn dòng', () => {
    renderTable({ enableSelection: true, onRowClick: undefined });
    fireEvent.click(screen.getByLabelText('Chọn dòng r1'));
    expect(screen.getByTestId('wk-bulk-count')).toBeInTheDocument();
    const colBtn = screen.getByRole('button', { name: 'Cột', expanded: false });
    fireEvent.click(colBtn);
    expect(screen.getByTestId('wk-column-menu')).toBeInTheDocument();
    // click bên trong menu: vẫn mở
    fireEvent.mouseDown(screen.getByTestId('wk-column-menu'));
    expect(screen.getByTestId('wk-column-menu')).toBeInTheDocument();
    fireEvent.mouseDown(document.body);
    expect(screen.queryByTestId('wk-column-menu')).toBeNull();

    fireEvent.click(colBtn);
    const menu = screen.getByTestId('wk-column-menu');
    fireEvent.keyDown(within(menu).getAllByRole('checkbox')[0]!, { key: 'Escape' });
    expect(screen.queryByTestId('wk-column-menu')).toBeNull();
    expect(colBtn).toHaveFocus();
    // Lựa chọn dòng vẫn còn.
    expect((screen.getByLabelText('Chọn dòng r1') as HTMLInputElement).checked).toBe(true);
    // Esc lần nữa (menu đã đóng) mới bỏ chọn.
    fireEvent.keyDown(colBtn, { key: 'Escape' });
    expect((screen.getByLabelText('Chọn dòng r1') as HTMLInputElement).checked).toBe(false);
  });

  it('TestO_C1_pinnedOffsets: nhiều cột ghim có left cộng dồn, không chồng nhau', () => {
    renderTable({ initialPrefs: { pinning: { left: ['name', 'code'], right: [] } } });
    const headers = screen.getAllByRole('columnheader');
    expect(headers[0]).toHaveTextContent('Name');
    expect(headers[0]!.style.left).toBe('0px');
    expect(headers[0]!.style.width).toBe('120px');
    expect(headers[1]).toHaveTextContent('Code');
    expect(headers[1]!.style.left).toBe('120px');
    // Cột không ghim: không sticky/left.
    expect(headers[2]!.style.left).toBe('');
    const cells = rowOf('Alpha').querySelectorAll('td');
    expect((cells[1] as HTMLElement).style.left).toBe('120px');
  });

  it('TestO_C1_pinnedWithSelection: cột chọn luôn ghim đầu, cột ghim tiếp theo lệch đúng 40px', () => {
    renderTable({ enableSelection: true, initialPrefs: { pinning: { left: ['code'], right: [] } } });
    const headers = screen.getAllByRole('columnheader');
    expect(headers[0]!.style.left).toBe('0px');
    expect(headers[1]).toHaveTextContent('Code');
    expect(headers[1]!.style.left).toBe('40px');
  });

  it('TestO_C1_density: theo tuỳ chọn tài khoản (ThemeProvider), đổi ở bảng thì đổi tuỳ chọn', async () => {
    window.localStorage.setItem('wk.density', 'compact');
    const { container } = render(
      withI18n(
        <ThemeProvider brand={{ name: 'x' } as never}>
          <DataTable<Row> tableId="o4.density" data={data} columns={columns} />
        </ThemeProvider>,
      ),
    );
    const root = container.querySelector('[data-table-id="o4.density"]')!;
    expect(root).toHaveAttribute('data-density', 'compact');
    const btn = screen.getByRole('button', { name: 'Mật độ hiển thị' });
    expect(btn).toHaveAttribute('aria-pressed', 'true');
    fireEvent.click(btn);
    await waitFor(() => expect(root).toHaveAttribute('data-density', 'comfortable'));
    expect(window.localStorage.getItem('wk.density')).toBe('comfortable');
    expect(document.documentElement.getAttribute('data-density')).toBe('comfortable');
    window.localStorage.removeItem('wk.density');
  });
});

function DirtyForm({ onClose }: { onClose: () => void }) {
  const [v, setV] = useState('');
  return (
    <FormDialog open onClose={onClose} title="Sửa" isDirty={v !== ''} onSubmit={(e) => e.preventDefault()}>
      <label>
        Tên
        <Input value={v} onChange={(e) => setV(e.target.value)} />
      </label>
    </FormDialog>
  );
}

describe('O4 C2: Dialog', () => {
  it('TestO_C2_discardWarning: X/Huỷ/Esc khi đang nhập dở thì hỏi trước khi đóng', async () => {
    const onClose = vi.fn();
    render(withI18n(<DirtyForm onClose={onClose} />));
    // Chưa nhập: Huỷ đóng ngay.
    fireEvent.click(screen.getByRole('button', { name: 'Huỷ' }));
    expect(onClose).toHaveBeenCalledTimes(1);

    fireEvent.change(screen.getByLabelText('Tên'), { target: { value: 'abc' } });
    fireEvent.click(screen.getByRole('button', { name: 'Huỷ' }));
    expect(onClose).toHaveBeenCalledTimes(1);
    const ask = await screen.findByRole('dialog', { name: 'Bỏ thay đổi chưa lưu?' });
    fireEvent.click(within(ask).getByRole('button', { name: 'Tiếp tục sửa' }));
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Bỏ thay đổi chưa lưu?' })).toBeNull());
    expect(onClose).toHaveBeenCalledTimes(1);

    // Esc trên hộp chính cũng hỏi.
    fireEvent.keyDown(screen.getByLabelText('Tên'), { key: 'Escape' });
    const ask2 = await screen.findByRole('dialog', { name: 'Bỏ thay đổi chưa lưu?' });
    expect((await axe(document.body)).violations).toEqual([]);
    fireEvent.click(within(ask2).getByRole('button', { name: 'Bỏ thay đổi' }));
    expect(onClose).toHaveBeenCalledTimes(2);
  });

  it('TestO_C2_confirmEnter: ConfirmDialog có ô gõ để xác nhận là <form>, Enter gửi khi khớp', async () => {
    const onConfirm = vi.fn();
    render(withI18n(<ConfirmDialog open onClose={() => undefined} onConfirm={onConfirm} title="Xoá" requireConfirmText="xoa" error="Lỗi lần trước" />));
    const input = screen.getByLabelText(/xoa/);
    expect(input.closest('form')).not.toBeNull();
    expect(screen.getByRole('alert')).toHaveTextContent('Lỗi lần trước');
    fireEvent.submit(input.closest('form')!);
    expect(onConfirm).not.toHaveBeenCalled();
    fireEvent.change(input, { target: { value: 'xoa' } });
    fireEvent.submit(input.closest('form')!);
    expect(onConfirm).toHaveBeenCalledTimes(1);
    expect((await axe(document.body)).violations).toEqual([]);
  });

  it('TestO_C2_dialogFormNoBubble: form trong hộp thoại không gửi form cha (portal)', () => {
    const outer = vi.fn((e: React.FormEvent) => e.preventDefault());
    const inner = vi.fn((e: React.FormEvent) => e.preventDefault());
    render(
      withI18n(
        <form onSubmit={outer}>
          <Dialog open onClose={() => undefined} title="Trong" onSubmit={inner} footer={<button type="submit">Gửi</button>}>
            <Input aria-label="x" />
          </Dialog>
        </form>,
      ),
    );
    fireEvent.click(screen.getByRole('button', { name: 'Gửi' }));
    expect(inner).toHaveBeenCalledTimes(1);
    expect(outer).not.toHaveBeenCalled();
  });
});
