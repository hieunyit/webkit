import React from 'react';
import { beforeEach, describe, expect, it } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { DataTable } from './index';

const columns = [
  { id: 'name', accessorKey: 'name', header: 'Tên' },
  { id: 'id', accessorKey: 'id', header: 'ID', meta: { nowrap: true, defaultHidden: true } },
  { id: 'note', accessorKey: 'note', header: 'Ghi chú', meta: { hideOnMobile: true } },
];
const data = [{ id: 'row-1', name: 'Một', note: 'n' }];
const headers = () => screen.getAllByRole('columnheader').map((h) => h.textContent);

describe('DataTable: gợi ý bố cục cột', () => {
  beforeEach(() => localStorage.clear());

  it('cột defaultHidden ẩn lúc đầu, bật được, và "đặt lại" đưa về mặc định', () => {
    render(<DataTable tableId="base1" data={data} columns={columns} />);
    expect(headers()).toEqual(['Tên', 'Ghi chú']);
    fireEvent.click(screen.getByRole('button', { name: /columns|cột/i }));
    fireEvent.click(screen.getByRole('checkbox', { name: 'ID' }));
    expect(headers()).toEqual(['Tên', 'ID', 'Ghi chú']);
    expect(screen.getByRole('cell', { name: 'row-1' })).toHaveClass('whitespace-nowrap');
    fireEvent.click(screen.getByRole('button', { name: /reset|đặt lại/i }));
    expect(headers()).toEqual(['Tên', 'Ghi chú']);
  });

  it('bố cục người dùng đã lưu được ưu tiên hơn mặc định', () => {
    render(<DataTable tableId="base1-saved" data={data} columns={columns} initialPrefs={{ visibility: { note: false }, order: [], sizing: {} }} />);
    expect(headers()).toEqual(['Tên', 'ID']);
  });

  it('cột hideOnMobile mang lớp ẩn ở màn hình hẹp', () => {
    render(<DataTable tableId="base1-m" data={data} columns={columns} />);
    expect(screen.getByRole('columnheader', { name: 'Ghi chú' })).toHaveClass('max-md:hidden');
  });
});
