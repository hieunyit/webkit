import type { Meta, StoryObj } from '@storybook/react';
import { DataTable } from '../components/DataTable';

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
