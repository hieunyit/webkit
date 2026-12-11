import type { Meta, StoryObj } from '@storybook/react';
import { Plus } from 'lucide-react';
import { Button } from '../components/primitives';

const meta = {
  title: 'Primitives/Button',
  component: Button,
  args: { children: 'Lưu thay đổi' },
  argTypes: {
    variant: { control: 'select', options: ['primary', 'secondary', 'outline', 'ghost', 'danger'] },
    size: { control: 'select', options: ['sm', 'md', 'lg', 'icon'] },
  },
} satisfies Meta<typeof Button>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Primary: Story = {};
export const Outline: Story = { args: { variant: 'outline' } };
export const Ghost: Story = { args: { variant: 'ghost' } };
export const Danger: Story = { args: { variant: 'danger', children: 'Vô hiệu hoá' } };
export const WithIcon: Story = {
  render: (args) => (
    <Button {...args}>
      <Plus className="h-4 w-4" aria-hidden="true" />
      Mời người dùng
    </Button>
  ),
};
export const DisabledWithReason: Story = {
  args: { disabledReason: 'Cần quyền user:manage', showDisabledReasonInline: true },
};
