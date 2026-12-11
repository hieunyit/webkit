import type { Meta, StoryObj } from '@storybook/react';
import { FormField } from '../components/FormField';
import { Input } from '../components/primitives';

const meta = { title: 'Forms/FormField', component: FormField } satisfies Meta<typeof FormField>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {
  args: { label: 'Tên hiển thị', required: true, description: 'Hiện trong danh sách người dùng.', children: <Input /> },
};
export const WithError: Story = {
  args: { label: 'Email', error: 'Email không hợp lệ', children: <Input defaultValue="abc" /> },
};
