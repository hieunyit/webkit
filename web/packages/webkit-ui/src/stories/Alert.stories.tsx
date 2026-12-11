import type { Meta, StoryObj } from '@storybook/react';
import { Alert } from '../components/primitives';

const meta = { title: 'Feedback/Alert', component: Alert } satisfies Meta<typeof Alert>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Variants: Story = {
  render: () => (
    <div className="flex max-w-xl flex-col gap-3">
      <Alert variant="info">Thao tác này cần nhập lại mã MFA.</Alert>
      <Alert variant="warning">Cấu hình bảo mật đang nới.</Alert>
      <Alert variant="danger">Email hoặc mật khẩu không đúng.</Alert>
      <Alert variant="success">Đã lưu.</Alert>
    </div>
  ),
};
