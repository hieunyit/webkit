import React, { useState } from 'react';
import { describe, expect, it, vi } from 'vitest';
import '@testing-library/jest-dom/vitest';
import { act, fireEvent, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { I18nextProvider } from 'react-i18next';
import { axe } from 'vitest-axe';
import { createWebkitI18n } from '@hieunyit/webkit-core';
import { Button, Card, CardContent, DataRegion, DetailPage, FormPage, HubPage, ListPage, Wizard } from './index';

function withI18n(ui: React.ReactElement) {
  const i18n = createWebkitI18n('vi');
  return render(<I18nextProvider i18n={i18n}>{ui}</I18nextProvider>);
}

const rows = [
  { id: 'a', name: 'Alice', status: 'active' },
  { id: 'b', name: 'Bob', status: 'locked' },
];
const columns = [{ id: 'name', accessorKey: 'name', header: 'Tên' }];

describe('O3 HubPage', () => {
  it('header có h1, mô tả, thao tác của tab đang mở; đổi tab đổi thao tác; không dùng portal', async () => {
    function Demo() {
      const [tab, setTab] = useState('users');
      return (
        <HubPage
          title="IAM"
          description="Người dùng và nhóm"
          activeTab={tab}
          onTabChange={setTab}
          tabs={[
            { id: 'users', label: 'Người dùng', content: <p>DS người dùng</p>, actions: <Button>Mời</Button> },
            { id: 'groups', label: 'Nhóm', content: <p>DS nhóm</p>, actions: <Button>Tạo nhóm</Button> },
          ]}
        />
      );
    }
    const { container } = withI18n(<Demo />);
    expect(screen.getByRole('heading', { level: 1, name: 'IAM' })).toBeInTheDocument();
    expect(screen.getByText('Người dùng và nhóm')).toBeInTheDocument();
    const actions = screen.getByTestId('wk-hub-actions');
    expect(within(actions).getByRole('button', { name: 'Mời' })).toBeInTheDocument();
    await userEvent.setup().click(screen.getByRole('tab', { name: 'Nhóm' }));
    expect(within(screen.getByTestId('wk-hub-actions')).getByRole('button', { name: 'Tạo nhóm' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Mời' })).toBeNull();
    expect(screen.queryByRole('combobox', { name: 'Chọn mục' })).not.toBeInTheDocument();
    expect((await axe(container)).violations).toEqual([]);
  });

  it('chuyển sang bộ chọn khi thiếu chỗ rồi khôi phục thanh tab khi đủ chỗ', async () => {
    let measure!: () => void;
    vi.stubGlobal('ResizeObserver', class {
      constructor(cb: () => void) { measure = cb; }
      observe() {}
      disconnect() {}
    });
    try {
      function Demo() {
        const [tab, setTab] = useState('a');
        return (
          <HubPage title="IAM" activeTab={tab} onTabChange={setTab} tabs={[
            { id: 'a', label: 'Nhóm', content: 'A' },
            { id: 'b', label: 'Người dùng', content: 'B' },
          ]} />
        );
      }
      withI18n(<Demo />);
      const list = screen.getByRole('tablist');
      let width = 360;
      Object.defineProperty(list, 'clientWidth', { get: () => width });
      Object.defineProperty(list, 'scrollWidth', { value: 880 });
      act(() => measure());
      const picker = screen.getByRole('combobox', { name: 'Chọn mục' });
      expect(screen.queryByRole('tablist')).not.toBeInTheDocument();
      await userEvent.setup().selectOptions(picker, 'b');
      expect(picker).toHaveValue('b');
      expect(screen.getByRole('tabpanel')).toHaveTextContent('B');
      width = 1000;
      act(() => measure());
      expect(screen.queryByRole('combobox', { name: 'Chọn mục' })).not.toBeInTheDocument();
      expect(screen.getByRole('tab', { name: 'Người dùng' })).toHaveAttribute('aria-selected', 'true');
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it('detail thay header + thanh tab', () => {
    withI18n(
      <HubPage
        title="IAM"
        activeTab="users"
        onTabChange={() => undefined}
        tabs={[{ id: 'users', label: 'Người dùng', content: <p>DS</p>, actions: <Button>Mời</Button> }]}
        detail={<DetailPage title="Alice" onBack={() => undefined} tabs={[{ id: 'o', label: 'Tổng quan', content: <p>x</p> }]} />}
      />,
    );
    expect(screen.queryByRole('heading', { name: 'IAM' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Mời' })).toBeNull();
    expect(screen.getByRole('heading', { level: 1, name: 'Alice' })).toBeInTheDocument();
  });
});

describe('O3 DetailPage', () => {
  it('luôn có nút quay lại khi có onBack; không tab thì render children', async () => {
    const onBack = vi.fn();
    withI18n(
      <DetailPage title="core.user.login" onBack={onBack} backLabel="Quay lại nhật ký">
        <p>chi tiết</p>
      </DetailPage>,
    );
    await userEvent.setup().click(screen.getByRole('button', { name: 'Quay lại nhật ký' }));
    expect(onBack).toHaveBeenCalled();
    expect(screen.getByText('chi tiết')).toBeInTheDocument();
  });
});

describe('O3 ListPage', () => {
  it('tìm phía máy chủ không có kết quả cho phép xoá từ khoá', async () => {
    const change = vi.fn();
    withI18n(<ListPage searchValue="abc" onSearchChange={change} tableProps={{ tableId: 't.search', data: [], columns }} />);
    expect(await screen.findByText('Không có kết quả phù hợp')).toBeInTheDocument();
    await userEvent.setup().click(screen.getByRole('button', { name: 'Xoá bộ lọc' }));
    expect(change).toHaveBeenCalledWith('');
  });

  it('xoá bộ lọc huỷ từ khoá đang chờ gửi lên máy chủ', async () => {
    const change = vi.fn();
    const reset = vi.fn();
    withI18n(<ListPage
      searchValue=""
      onSearchChange={change}
      searchDebounceMs={250}
      filterChips={[{ key: 'status', label: 'Trạng thái', value: 'Bị khoá', onRemove: vi.fn() }]}
      onClearAllFilters={reset}
      tableProps={{ tableId: 't.debounce', data: rows, columns }}
    />);
    const input = await screen.findByRole('textbox', { name: 'Tìm kiếm' });
    vi.useFakeTimers();
    try {
      fireEvent.change(input, { target: { value: 'abc' } });
      fireEvent.click(screen.getByRole('button', { name: 'Xoá bộ lọc' }));
      act(() => { vi.advanceTimersByTime(250); });
      expect(reset).toHaveBeenCalledOnce();
      expect(change).not.toHaveBeenCalled();
      expect(input).toHaveValue('');
    } finally {
      vi.useRealTimers();
    }
  });

  it('description hiện cả khi không có title', () => {
    withI18n(<ListPage description="Danh mục quyền" tableProps={{ tableId: 't.desc', data: rows, columns }} />);
    expect(screen.getByText('Danh mục quyền')).toBeInTheDocument();
  });

  it('một mẫu lọc: chưa áp dụng -> "+ nhãn"; đã áp dụng -> chỉ chip (không kèm dropdown)', async () => {
    function Demo() {
      const [status, setStatus] = useState('');
      return (
        <ListPage
          filters={[
            {
              key: 'status',
              label: 'Trạng thái',
              value: status,
              options: [
                { value: 'active', label: 'Hoạt động' },
                { value: 'locked', label: 'Bị khoá' },
              ],
              onChange: setStatus,
            },
          ]}
          tableProps={{ tableId: 't.filters', data: status ? rows.filter((r) => r.status === status) : rows, columns }}
        />
      );
    }
    withI18n(<Demo />);
    const user = userEvent.setup();
    await user.selectOptions(screen.getByTestId('wk-add-filter-status'), 'locked');
    expect(screen.getByTestId('wk-filter-chip-status')).toHaveTextContent('Bị khoá');
    expect(screen.queryByTestId('wk-add-filter-status')).toBeNull();
    expect(screen.queryByText('Alice')).toBeNull();
    await user.click(screen.getByRole('button', { name: /Trạng thái/ }));
    expect(screen.getByTestId('wk-add-filter-status')).toBeInTheDocument();
    expect(screen.getByText('Alice')).toBeInTheDocument();
  });

  it('title cấp 2 khi nằm trong hub', () => {
    withI18n(<ListPage headingLevel={2} title="Mục con" tableProps={{ tableId: 't.h2', data: rows, columns }} />);
    expect(screen.getByRole('heading', { level: 2, name: 'Mục con' })).toBeInTheDocument();
  });
});

describe('O3 FormPage / Wizard / Card', () => {
  it('FormPage nhúng: h2 trong thẻ, banner + footerStart, submitDisabled', () => {
    withI18n(
      <FormPage headingLevel={2} title="Cài đặt" onSubmit={(e) => e.preventDefault()} submitDisabled banner={<p>cảnh báo</p>} footerStart={<Button>Gửi thử</Button>}>
        <input aria-label="x" />
      </FormPage>,
    );
    expect(screen.getByRole('heading', { level: 2, name: 'Cài đặt' })).toBeInTheDocument();
    expect(screen.getByText('cảnh báo')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Gửi thử' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Lưu' })).toBeDisabled();
  });

  it('Wizard không title thì không vẽ h1 (dùng trong Dialog đã có tiêu đề)', () => {
    withI18n(<Wizard onFinish={() => undefined} steps={[{ id: 's', title: 'Bước 1', content: <p>x</p> }]} />);
    expect(screen.queryByRole('heading', { level: 1 })).toBeNull();
  });

  it('Card bỏ viền khung con (.wk-frame) để không có 2 lớp viền', () => {
    const { container } = withI18n(
      <Card>
        <CardContent>
          <DataRegion isLoading>{null}</DataRegion>
        </CardContent>
      </Card>,
    );
    const card = container.firstElementChild as HTMLElement;
    expect(card.className).toContain('[&_.wk-frame]:border-transparent');
    expect(container.querySelector('.wk-frame')).not.toBeNull();
  });
});
