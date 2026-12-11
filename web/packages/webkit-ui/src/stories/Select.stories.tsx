import type { Meta, StoryObj } from '@storybook/react';
import { Label, Select } from '../components/primitives';

const meta = { title: 'Primitives/Select', component: Select } satisfies Meta<typeof Select>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {
  render: () => (
    <div className="flex max-w-xs flex-col gap-1.5">
      <Label htmlFor="sb-sel">Ngôn ngữ</Label>
      <Select id="sb-sel" defaultValue="vi">
        <option value="vi">Tiếng Việt</option>
        <option value="en">English</option>
      </Select>
    </div>
  ),
};
export const Invalid: Story = {
  render: () => (
    <div className="flex max-w-xs flex-col gap-1.5">
      <Label htmlFor="sb-sel2">Nhóm</Label>
      <Select id="sb-sel2" aria-invalid>
        <option value="">Chọn…</option>
      </Select>
    </div>
  ),
};
