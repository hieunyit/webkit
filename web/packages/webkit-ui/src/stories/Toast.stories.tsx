import type { Meta, StoryObj } from '@storybook/react';
import { Button } from '../components/primitives';
import { ToastProvider, useToast } from '../components/Toast';

function Demo({ tone }: { tone: 'default' | 'success' | 'danger' | 'warning' }) {
  const { toast } = useToast();
  return (
    <Button onClick={() => toast({ title: 'Đã lưu thay đổi', description: 'Hồ sơ người dùng đã cập nhật.', tone })}>
      Hiện thông báo
    </Button>
  );
}

const meta = {
  title: 'Overlay/Toast',
  component: Demo,
  decorators: [
    (Story) => (
      <ToastProvider>
        <Story />
      </ToastProvider>
    ),
  ],
} satisfies Meta<typeof Demo>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Success: Story = { args: { tone: 'success' } };
export const Danger: Story = { args: { tone: 'danger' } };
