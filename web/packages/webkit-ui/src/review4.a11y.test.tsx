import React from 'react';
import { describe, expect, it, vi } from 'vitest';
import '@testing-library/jest-dom/vitest';
import { fireEvent, render, screen, within } from '@testing-library/react';
import { axe } from 'vitest-axe';
import { I18nextProvider } from 'react-i18next';
import { createWebkitI18n } from '@hieunyit/webkit-core';
import {
  Alert,
  ConfirmDialog,
  DataTable,
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuTrigger,
  Input,
  Select,
  Switch,
  Textarea,
} from './index';

const withI18n = (ui: React.ReactNode) => <I18nextProvider i18n={createWebkitI18n('vi')}>{ui}</I18nextProvider>;

describe('review4 a11y', () => {
  it('form controls use the control border token', () => {
    const { container } = render(
      <>
        <Input aria-label="i" />
        <Textarea aria-label="t" />
        <Select aria-label="s" />
      </>,
    );
    for (const el of Array.from(container.children)) expect(el.className).toContain('border-[var(--wk-control-border)]');
  });

  it('Alert role follows the variant and the caller can override it', () => {
    render(
      <>
        <Alert variant="danger">d</Alert>
        <Alert variant="warning">w</Alert>
        <Alert variant="info">i</Alert>
        <Alert variant="success">s</Alert>
        <Alert>n</Alert>
        <Alert variant="info" role="alert">o</Alert>
      </>,
    );
    expect(screen.getAllByRole('alert').map((el) => el.textContent)).toEqual(['d', 'w', 'o']);
    expect(screen.getAllByRole('status').map((el) => el.textContent)).toEqual(['i', 's', 'n']);
  });

  it('Switch forwards its ref', () => {
    const ref = React.createRef<HTMLButtonElement>();
    render(<Switch ref={ref} aria-label="s" checked={false} onCheckedChange={() => undefined} />);
    expect(ref.current).toBe(screen.getByRole('switch'));
  });

  it('two ConfirmDialogs do not share an input id', () => {
    render(
      withI18n(
        <>
          <ConfirmDialog open onClose={() => undefined} onConfirm={() => undefined} title="A" requireConfirmText="aaa" />
          <ConfirmDialog open onClose={() => undefined} onConfirm={() => undefined} title="B" requireConfirmText="bbb" />
        </>,
      ),
    );
    const inputs = Array.from(document.querySelectorAll('input'));
    expect(inputs).toHaveLength(2);
    expect(inputs[0]!.id).not.toBe(inputs[1]!.id);
    for (const input of inputs) expect(document.querySelector(`label[for="${input.id}"]`)).not.toBeNull();
  });

  it('DropdownMenuCheckboxItem styles its box from the item state Radix sets', () => {
    render(
      <DropdownMenu open>
        <DropdownMenuTrigger>m</DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuCheckboxItem checked>on</DropdownMenuCheckboxItem>
        </DropdownMenuContent>
      </DropdownMenu>,
    );
    const item = screen.getByRole('menuitemcheckbox');
    expect(item).toHaveAttribute('data-state', 'checked');
    expect(item).toHaveClass('group');
    const box = item.querySelector('[aria-hidden="true"]')!;
    expect(box.className).toContain('group-data-[state=checked]:bg-[var(--wk-primary)]');
  });

  it('DataTable: resize handle is a keyboard separator, column menu buttons use the header text', async () => {
    const onPrefsChange = vi.fn();
    const { container } = render(
      withI18n(
        <DataTable
          tableId={`r4.${Math.random()}`}
          data={[{ id: '1', display_name: 'Alpha' }]}
          columns={[{ id: 'display_name', accessorKey: 'display_name', header: 'Name', size: 120 }]}
          onPrefsChange={onPrefsChange}
        />,
      ),
    );
    const handle = screen.getByRole('separator', { name: 'Đổi độ rộng cột Name' });
    expect(handle).toHaveAttribute('aria-orientation', 'vertical');
    expect(handle).toHaveAttribute('tabindex', '0');
    expect(screen.getByRole('columnheader', { name: 'Name' })).toBeInTheDocument();
    const before = Number(handle.getAttribute('aria-valuenow'));
    fireEvent.keyDown(handle, { key: 'ArrowRight' });
    expect(handle).toHaveAttribute('aria-valuenow', String(before + 10));
    fireEvent.keyDown(handle, { key: 'ArrowLeft' });
    fireEvent.keyDown(handle, { key: 'ArrowLeft' });
    expect(handle).toHaveAttribute('aria-valuenow', String(before - 10));
    expect(onPrefsChange.mock.calls.at(-1)![1].sizing).toEqual({ display_name: before - 10 });

    fireEvent.click(screen.getByRole('button', { name: 'Cột' }));
    const menu = screen.getByTestId('wk-column-menu');
    for (const name of ['Chuyển Name sang trái', 'Chuyển Name sang phải', 'Ghim Name']) {
      expect(within(menu).getByRole('button', { name })).toHaveClass('h-6', 'w-6');
    }
    expect((await axe(container)).violations).toEqual([]);
  });
});
