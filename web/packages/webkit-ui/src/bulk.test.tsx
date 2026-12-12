import React from 'react';
import { describe, expect, it, vi } from 'vitest';
import '@testing-library/jest-dom/vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { axe } from 'vitest-axe';
import { I18nextProvider } from 'react-i18next';
import { createWebkitI18n } from '@hieunyit/webkit-core';
import { BulkActionBar, DataTable, layoutToPrefs, prefsToLayout, type BulkAction } from './index';

type Row = { id: string; name: string };
const data: Row[] = Array.from({ length: 6 }, (_, i) => ({ id: `r${i}`, name: `Row ${i}` }));
const columns = [
  { id: 'name', accessorKey: 'name', header: 'Name' },
  { id: 'status', header: 'Status', cell: () => 'ok' },
];

function renderTable(props: Partial<React.ComponentProps<typeof DataTable<Row>>> = {}) {
  const i18n = createWebkitI18n('vi');
  const onAction = vi.fn();
  const actions: BulkAction<Row>[] = [
    { id: 'ids', label: 'Chỉ id', onAction },
    { id: 'all', label: 'Theo lọc', supportsFilter: true, onAction },
  ];
  const utils = render(
    <I18nextProvider i18n={i18n}>
      <DataTable<Row> tableId="t.bulk" data={data} columns={columns} enableSelection bulkActions={actions} {...props} />
    </I18nextProvider>,
  );
  return { ...utils, onAction };
}

const box = (i: number) => screen.getByLabelText(`Chọn dòng r${i}`) as HTMLInputElement;
const count = () => screen.getByTestId('wk-bulk-count').textContent;

describe('J2 DataTable selection + BulkActionBar', () => {
  it('TestJ_J2_shiftRange: Shift+click chọn cả dải; bỏ chọn bằng Shift+click; header indeterminate', () => {
    renderTable();
    fireEvent.click(box(1));
    fireEvent.click(box(4), { shiftKey: true });
    expect([0, 1, 2, 3, 4, 5].map((i) => box(i).checked)).toEqual([false, true, true, true, true, false]);
    expect(count()).toBe('Đã chọn 4 mục');
    const header = screen.getByLabelText('Chọn tất cả các dòng trên trang') as HTMLInputElement;
    expect(header.indeterminate).toBe(true);
    fireEvent.click(box(2), { shiftKey: true });
    expect([1, 2, 3, 4].map((i) => box(i).checked)).toEqual([true, false, false, false]);
  });

  it('TestJ_J2_esc: Esc trong bảng bỏ chọn; nút X cũng bỏ chọn', () => {
    renderTable();
    fireEvent.click(box(0));
    fireEvent.keyDown(box(0), { key: 'Escape' });
    expect(screen.queryByTestId('wk-bulk-bar')).toBeNull();
    fireEvent.click(box(0));
    fireEvent.click(screen.getByRole('button', { name: 'Bỏ chọn' }));
    expect(screen.queryByTestId('wk-bulk-bar')).toBeNull();
  });

  it('TestJ_J2_selectAllMatching: chọn cả trang → banner "chọn tất cả N"; action không hỗ trợ lọc bị khoá', () => {
    const { onAction } = renderTable({ totalSize: 1234 });
    fireEvent.click(screen.getByLabelText('Chọn tất cả các dòng trên trang'));
    expect(screen.getByTestId('wk-select-all-banner')).toHaveTextContent('Đã chọn cả 6 dòng trên trang này.');
    fireEvent.click(screen.getByRole('button', { name: /Chọn tất cả 1.?234 kết quả/ }));
    expect(count()).toMatch(/Đã chọn tất cả 1.?234 kết quả/);
    expect(screen.getByRole('button', { name: 'Chỉ id' })).toBeDisabled();
    fireEvent.click(screen.getByRole('button', { name: 'Theo lọc' }));
    expect(onAction).toHaveBeenCalledWith([], expect.objectContaining({ selection: { kind: 'filter', count: 1234 } }));
    // Bỏ một dòng → thoát chế độ "tất cả", còn lại 5 dòng đã tải
    fireEvent.click(box(0));
    expect(count()).toBe('Đã chọn 5 mục');
  });

  it('TestJ_J2_noBannerWithoutFilterAction: không action nào hỗ trợ lọc → không có banner', () => {
    const i18n = createWebkitI18n('vi');
    render(
      <I18nextProvider i18n={i18n}>
        <DataTable<Row> tableId="t.nb" data={data} columns={columns} enableSelection totalSize={99} bulkActions={[{ id: 'a', label: 'A', onAction: () => undefined }]} />
      </I18nextProvider>,
    );
    fireEvent.click(screen.getByLabelText('Chọn tất cả các dòng trên trang'));
    expect(screen.queryByTestId('wk-select-all-banner')).toBeNull();
  });

  it('TestJ_J2_resetKey: đổi selectionResetKey (bộ lọc) thì bỏ chọn; chọn giữ qua trang', () => {
    const { rerender } = renderTable({ selectionResetKey: 'a' });
    fireEvent.click(box(0));
    const i18n = createWebkitI18n('vi');
    const page2 = [{ id: 'p2', name: 'P2' }];
    rerender(
      <I18nextProvider i18n={i18n}>
        <DataTable<Row> tableId="t.bulk" data={page2} columns={columns} enableSelection bulkActions={[]} selectionResetKey="a" />
      </I18nextProvider>,
    );
    fireEvent.click(screen.getByLabelText('Chọn dòng p2'));
    expect(count()).toBe('Đã chọn 2 mục');
    rerender(
      <I18nextProvider i18n={i18n}>
        <DataTable<Row> tableId="t.bulk" data={page2} columns={columns} enableSelection bulkActions={[]} selectionResetKey="b" />
      </I18nextProvider>,
    );
    expect(screen.queryByTestId('wk-bulk-bar')).toBeNull();
  });

  it('TestJ_J2_a11y: bảng có chọn + thanh thao tác không vi phạm axe', async () => {
    const { container } = renderTable({ totalSize: 50 });
    fireEvent.click(screen.getByLabelText('Chọn tất cả các dòng trên trang'));
    expect(screen.getByRole('toolbar', { name: 'Thao tác hàng loạt' })).toBeInTheDocument();
    const results = await axe(container);
    expect(results.violations).toEqual([]);
  });

  it('TestJ_J2_bar: BulkActionBar ẩn khi 0, hiện lý do khoá inline', () => {
    const i18n = createWebkitI18n('vi');
    const { rerender } = render(
      <I18nextProvider i18n={i18n}>
        <BulkActionBar count={0} actions={[]} onClear={() => undefined} />
      </I18nextProvider>,
    );
    expect(screen.queryByRole('toolbar')).toBeNull();
    const onClear = vi.fn();
    rerender(
      <I18nextProvider i18n={i18n}>
        <BulkActionBar count={3} actions={[{ id: 'x', label: 'Xoá', disabledReason: 'Thiếu quyền: x:y', onClick: () => undefined }]} onClear={onClear} />
      </I18nextProvider>,
    );
    expect(screen.getByText('Thiếu quyền: x:y')).toBeInTheDocument();
    fireEvent.keyDown(screen.getByRole('toolbar'), { key: 'Escape' });
    expect(onClear).toHaveBeenCalled();
  });

  it('TestJ_J2_layoutConvert: TableColumnPrefs ↔ TableLayoutConfig (mọi cột theo thứ tự + hidden, giới hạn độ rộng)', () => {
    const ids = ['__select', 'name', 'status', 'id'];
    const layout = prefsToLayout(
      { visibility: { status: false }, order: ['__select', 'id', 'name', 'status'], sizing: { name: 10, id: 5000 }, pinning: { left: ['name'] } },
      ids,
    );
    expect(layout).toEqual({ columns: ['id', 'name', 'status'], hidden: ['status'], widths: { name: 40, id: 2000 }, pinned: ['name'] });
    expect(layoutToPrefs(layout, ids)).toEqual({
      visibility: { status: false },
      order: ['__select', 'id', 'name', 'status'],
      sizing: { name: 40, id: 2000 },
      pinning: { left: ['name'], right: [] },
    });
    expect(prefsToLayout({}, ['bad id!', 'ok'])).toEqual({ columns: ['ok'], hidden: [] });
  });

  it('TestJ_J2_layoutNewColumn: cột mới thêm vào code (không có trong columns) HIỆN ở vị trí mặc định', () => {
    // Lưu khi code có name, status, id (đảo thứ tự, ẩn id); sau đó code thêm "email" sau "name" và "created" ở cuối.
    const saved = { columns: ['status', 'name', 'id'], hidden: ['id'] };
    const p = layoutToPrefs(saved, ['__select', 'name', 'email', 'status', 'id', 'created']);
    expect(p.order).toEqual(['__select', 'status', 'name', 'email', 'id', 'created']);
    expect(p.visibility).toEqual({ id: false });
  });

  it('TestJ_J2_layoutLegacy: payload cũ (không có hidden) → cột trong columns hiện, cột vắng mặt ẩn', () => {
    const p = layoutToPrefs({ columns: ['status', 'name'] }, ['__select', 'name', 'status', 'id']);
    expect(p.visibility).toEqual({ id: false });
    expect(p.order).toEqual(['__select', 'status', 'name', 'id']);
  });

  it('TestJ_J2_layoutCache: cache cục bộ cùng dạng server; Đặt lại xoá cache', () => {
    window.localStorage.setItem('wk.table.t.cache', JSON.stringify({ columns: ['status', 'name'], hidden: ['status'] }));
    const i18n = createWebkitI18n('vi');
    render(
      <I18nextProvider i18n={i18n}>
        <DataTable<Row> tableId="t.cache" data={data} columns={columns} />
      </I18nextProvider>,
    );
    expect(screen.queryByRole('columnheader', { name: 'Status' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Cột hiển thị' }));
    fireEvent.click(screen.getByRole('checkbox', { name: 'Status' }));
    expect(JSON.parse(window.localStorage.getItem('wk.table.t.cache')!)).toEqual({ columns: ['status', 'name'], hidden: [] });
    fireEvent.click(screen.getByRole('button', { name: 'Đặt lại cột' }));
    expect(window.localStorage.getItem('wk.table.t.cache')).toBeNull();
  });
});
