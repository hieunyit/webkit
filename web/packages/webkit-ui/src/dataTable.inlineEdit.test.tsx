import React from 'react';
import { describe, expect, it, vi } from 'vitest';
import '@testing-library/jest-dom/vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { I18nextProvider } from 'react-i18next';
import { createWebkitI18n } from '@hieunyit/webkit-core';
import { DataTable } from './index';

type Row = { id: string; name: string };
const data: Row[] = [{ id: 'r0', name: 'Row 0' }];
const columns = [{ id: 'name', accessorKey: 'name', header: 'Name', meta: { editable: true } }];

function setup(onInlineEdit: (row: Row, col: string, value: string) => Promise<void>) {
  render(
    <I18nextProvider i18n={createWebkitI18n('vi')}>
      <DataTable<Row> tableId="t.inline" data={data} columns={columns} onInlineEdit={onInlineEdit} />
    </I18nextProvider>,
  );
  fireEvent.doubleClick(screen.getByText('Row 0'));
  const input = screen.getByDisplayValue('Row 0');
  fireEvent.change(input, { target: { value: 'New' } });
  return input;
}

describe('DataTable inline edit', () => {
  it('Enter then blur while the save is pending submits once', async () => {
    let release: () => void = () => undefined;
    const onInlineEdit = vi.fn(() => new Promise<void>((r) => (release = r)));
    const input = setup(onInlineEdit);
    fireEvent.keyDown(input, { key: 'Enter' });
    fireEvent.blur(input);
    fireEvent.keyDown(input, { key: 'Enter' });
    release();
    await waitFor(() => expect(screen.queryByDisplayValue('New')).toBeNull());
    expect(onInlineEdit).toHaveBeenCalledTimes(1);
  });

  it('a failed save keeps the editor open and can be retried', async () => {
    const onInlineEdit = vi.fn().mockRejectedValueOnce(new Error('boom')).mockResolvedValue(undefined);
    const input = setup(onInlineEdit);
    fireEvent.keyDown(input, { key: 'Enter' });
    await waitFor(() => expect(onInlineEdit).toHaveBeenCalledTimes(1));
    expect(screen.getByDisplayValue('New')).toBeInTheDocument();
    fireEvent.keyDown(screen.getByDisplayValue('New'), { key: 'Enter' });
    await waitFor(() => expect(onInlineEdit).toHaveBeenCalledTimes(2));
  });

  it('blur after a failed save does not resend the rejected value; a changed value or Enter does', async () => {
    const onInlineEdit = vi.fn().mockRejectedValueOnce(new Error('boom')).mockResolvedValue(undefined);
    const input = setup(onInlineEdit);
    fireEvent.keyDown(input, { key: 'Enter' });
    await waitFor(() => expect(onInlineEdit).toHaveBeenCalledTimes(1));
    fireEvent.blur(screen.getByDisplayValue('New'));
    fireEvent.blur(screen.getByDisplayValue('New'));
    await new Promise((r) => setTimeout(r, 20));
    expect(onInlineEdit).toHaveBeenCalledTimes(1);
    expect(screen.getByDisplayValue('New')).toBeInTheDocument();
    fireEvent.change(screen.getByDisplayValue('New'), { target: { value: 'Newer' } });
    fireEvent.blur(screen.getByDisplayValue('Newer'));
    await waitFor(() => expect(onInlineEdit).toHaveBeenCalledTimes(2));
  });

  it('Escape cancels without saving', () => {
    const onInlineEdit = vi.fn().mockResolvedValue(undefined);
    const input = setup(onInlineEdit);
    fireEvent.keyDown(input, { key: 'Escape' });
    fireEvent.blur(input);
    expect(onInlineEdit).not.toHaveBeenCalled();
  });
});
