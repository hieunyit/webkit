import '@testing-library/jest-dom/vitest';
import { describe, expect, it } from 'vitest';
import { screen, waitFor, within, act } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { checkRoutePermissions, jsonResponse, renderModule } from '@hieunyit/webkit-testkit';
import inventory from '@webkit-plugin/inventory';
import showcase from './modules/showcase';

const item = { id: '01900000-0000-7000-8000-00000000a001', name: 'pg-main-01', kind: 'database', status: 'active', labels: { env: 'prod' }, scope_id: null, version: 1 };

describe('inventory module with @hieunyit/webkit-testkit', () => {
  it('4.2: every declared route is 403 without its permission and not 403 with it', async () => {
    const res = await checkRoutePermissions(inventory, { api: { '/resources': { items: [item] } } });
    expect(res.length).toBeGreaterThan(0);
    for (const r of res) {
      expect(r.deniedWithout, r.path).toBe(true);
      expect(r.allowedWith, r.path).toBe(true);
    }
    // the demo-only /showcase page moved to the demo app's own module (inventory is a plugin now)
    const demo = await checkRoutePermissions(showcase, { api: {} });
    expect(demo.find((r) => r.path === '/showcase')?.permission).toBeNull();
  });

  it('5.1: filter/sort state is restored from the URL and follows back/forward', async () => {
    const r = renderModule(inventory, {
      path: '/resources?env=prod&q=pg&order=-name',
      permissions: ['resource:read'],
      api: { '/resources': { items: [item] } },
    });
    expect(await screen.findByText('pg-main-01')).toBeInTheDocument();
    await waitFor(() => {
      const last = r.api.calls.filter((c) => c.path === '/resources').at(-1);
      expect(last?.query).toMatch(/label=env(%3A|:)prod/);
      expect(last?.query).toContain('q=pg');
      expect(last?.query).toContain('order_by=-name');
    });
    // Giá trị không hợp lệ trên URL bị validate về mặc định
    await act(async () => {
      r.history.push('/resources?env=evil');
    });
    await waitFor(() => {
      const last = r.api.calls.filter((c) => c.path === '/resources').at(-1);
      expect(last?.query).not.toContain('evil');
    });
    await act(async () => {
      r.history.back();
    });
    await waitFor(() => {
      expect(r.history.location.search).toContain('env=prod');
      expect(screen.getByTestId('wk-filter-chip-env')).toHaveTextContent(/prod/i);
      expect(screen.getByDisplayValue('pg')).toBeInTheDocument();
    });
  });

  it('opens localized details with a keyboard for readers and copies the full resource ID', async () => {
    const user = userEvent.setup();
    const r = renderModule(inventory, {
      path: '/resources?env=prod',
      permissions: ['resource:read'],
      api: { '/resources': { items: [item] }, [`/resources/${item.id}`]: item },
    });
    const link = await screen.findByRole('link', { name: item.name });
    const breadcrumb = () => screen.getByRole('navigation', { name: 'Đường dẫn' });
    const row = within(screen.getByRole('row', { name: new RegExp(item.name) }));
    const nameCell = within(row.getByRole('cell', { name: new RegExp(`^${item.name}`) }));
    expect(breadcrumb()).toHaveTextContent('Tài nguyên');
    expect(nameCell.getByText('PROD')).toBeInTheDocument();
    expect(nameCell.getByText('Đang hoạt động')).toBeInTheDocument();
    expect(row.queryByText(item.id)).not.toBeInTheDocument();
    expect(row.queryByRole('button', { name: `Sửa ${item.name}` })).not.toBeInTheDocument();

    link.focus();
    await user.keyboard('{Enter}');
    expect(await screen.findByRole('heading', { name: item.name })).toBeInTheDocument();
    expect(breadcrumb()).toHaveTextContent('Chi tiết tài nguyên');
    expect(screen.getByText('Cơ sở dữ liệu')).toBeInTheDocument();
    expect(screen.queryByText(item.id)).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Sửa tài nguyên' })).not.toBeInTheDocument();
    expect(r.api.calls).toEqual(expect.arrayContaining([expect.objectContaining({ method: 'GET', path: `/resources/${item.id}` })]));
    await user.click(screen.getByRole('button', { name: `Sao chép ID ${item.id}` }));
    expect(await navigator.clipboard.readText()).toBe(item.id);

    await user.click(screen.getByRole('button', { name: 'Về danh sách tài nguyên' }));
    expect(await screen.findByRole('link', { name: item.name })).toBeInTheDocument();
    expect(r.history.location.search).toContain('env=prod');
  });

  it('opens the write dialog from the dedicated row action', async () => {
    const user = userEvent.setup();
    const r = renderModule(inventory, {
      path: '/resources',
      permissions: ['resource:read', 'resource:write'],
      api: { '/resources': { items: [item] }, [`PATCH /resources/${item.id}`]: item },
    });
    await user.click(await screen.findByRole('button', { name: `Sửa ${item.name}` }));
    const dialog = within(await screen.findByRole('dialog', { name: 'Sửa tài nguyên' }));
    await user.selectOptions(dialog.getByLabelText('Môi trường'), 'staging');
    await user.click(dialog.getByRole('button', { name: 'Lưu' }));
    await waitFor(() => expect(r.api.calls).toEqual(expect.arrayContaining([
      expect.objectContaining({ method: 'PATCH', path: `/resources/${item.id}`, body: { name: item.name, labels: { env: 'staging' } } }),
    ])));
    expect(r.history.location.pathname).toBe('/resources');
  });

  it('separates a filtered zero result from an empty list with one create button', async () => {
    const user = userEvent.setup();
    renderModule(inventory, {
      path: '/resources?env=prod',
      permissions: ['resource:read', 'resource:write'],
      api: { '/resources': { items: [] } },
    });
    const empty = within(await screen.findByTestId('wk-empty-state'));
    expect(empty.getByText('Không có kết quả phù hợp')).toBeInTheDocument();
    await user.click(empty.getByRole('button', { name: 'Xoá bộ lọc' }));
    expect(await screen.findByText('Chưa có tài nguyên nào')).toBeInTheDocument();
    expect(screen.getAllByRole('button', { name: 'Thêm tài nguyên' })).toHaveLength(1);
  });

  it('retries a failed list request without showing an empty state', async () => {
    const user = userEvent.setup();
    let fail = true;
    renderModule(inventory, {
      path: '/resources',
      permissions: ['resource:read'],
      api: { '/resources': () => fail ? jsonResponse({ status: 500, code: 'internal_error' }, 500) : { items: [item] } },
    });
    const error = within(await screen.findByTestId('wk-error-state'));
    expect(screen.queryByTestId('wk-empty-state')).not.toBeInTheDocument();
    fail = false;
    await user.click(error.getByRole('button', { name: 'Thử lại' }));
    expect(await screen.findByRole('link', { name: item.name })).toBeInTheDocument();
  });

});
