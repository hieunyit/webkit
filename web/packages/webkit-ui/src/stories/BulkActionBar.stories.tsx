import type { Meta, StoryObj } from '@storybook/react';
import { Archive, Trash2 } from 'lucide-react';
import { BulkActionBar } from '../components/BulkActionBar';

const meta = {
  title: 'Data/BulkActionBar',
  component: BulkActionBar,
  args: {
    count: 12,
    onClear: () => undefined,
    actions: [
      { id: 'archive', label: 'Lưu trữ', icon: Archive, onClick: () => undefined },
      { id: 'delete', label: 'Xoá', icon: Trash2, variant: 'danger', onClick: () => undefined },
    ],
  },
} satisfies Meta<typeof BulkActionBar>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {};
/** Action thiếu quyền: nút khoá, lý do hiện ngay cạnh (đọc được bằng bàn phím/trình đọc màn hình). */
export const PermissionGated: Story = {
  args: {
    actions: [
      { id: 'archive', label: 'Lưu trữ', icon: Archive, onClick: () => undefined },
      { id: 'delete', label: 'Xoá', icon: Trash2, variant: 'danger', disabledReason: 'Cần quyền resource:archive', onClick: () => undefined },
    ],
  },
};
/** Đã chọn "tất cả N kết quả khớp bộ lọc". */
export const AllMatching: Story = { args: { count: 1234, countLabel: 'Đã chọn tất cả 1.234 kết quả' } };
