import type { Meta, StoryObj } from '@storybook/react';
import { DataTable } from '../components/DataTable';

const many = Array.from({ length: 8 }, (_, i) => ({ id: `u${i + 10}`, name: `Người dùng ${i + 1}`, status: i % 3 ? 'Hoạt động' : 'Bị khoá' }));
const bulkActions = [
  { id: 'disable', label: 'Vô hiệu hoá', variant: 'danger' as const, supportsFilter: true, onAction: () => undefined },
  { id: 'resend', label: 'Gửi lại lời mời', onAction: () => undefined },
];

interface Row {
  id: string;
  name: string;
  status: string;
}
const rows: Row[] = [
  { id: 'u1', name: 'Alice', status: 'Hoạt động' },
  { id: 'u2', name: 'Bob', status: 'Bị khoá' },
];

const meta = { title: 'Data/DataTable', component: DataTable<Row> } satisfies Meta<typeof DataTable<Row>>;
export default meta;
type Story = StoryObj<typeof meta>;

const columns = [
  { id: 'name', accessorKey: 'name', header: 'Tên' },
  { id: 'status', accessorKey: 'status', header: 'Trạng thái' },
];

export const Default: Story = {
  args: { tableId: 'sb.users', data: rows, columns, enableSelection: true, totalSize: 2 },
};
export const Loading: Story = { args: { tableId: 'sb.loading', data: [], columns, isLoading: true } };
export const Empty: Story = { args: { tableId: 'sb.empty', data: [], columns } };

/**
 * Bảng có chọn dòng: ô chọn đầu dòng, chọn cả trang (ô tiêu đề), Shift+click chọn dải, Esc bỏ chọn.
 * Chọn đủ trang và có action `supportsFilter` → banner "Chọn tất cả N kết quả khớp bộ lọc".
 */
export const Selectable: Story = {
  args: { tableId: 'sb.selectable', data: many, columns, enableSelection: true, totalSize: 1234, bulkActions },
};

/** Client side mode supplies search, sort and pagination when the full result set is already loaded. */
export const ClientSide: Story = {
  args: { tableId: 'sb.client-side', data: many, columns, clientSide: true, searchValue: 'Người dùng' },
};

/** CSV export built into the table for data already loaded in this table. */
export const CsvExport: Story = {
  args: { tableId: 'sb.csv-export', data: rows, columns, enableCsvExport: true },
};
