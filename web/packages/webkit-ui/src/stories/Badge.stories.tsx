import type { Meta, StoryObj } from '@storybook/react';
import { Badge, EnvBadge, StatusDot } from '../components/primitives';

const meta = { title: 'Primitives/Badge', component: Badge } satisfies Meta<typeof Badge>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Variants: Story = {
  render: () => (
    <div className="flex flex-wrap items-center gap-2">
      <Badge>Mặc định</Badge>
      <Badge variant="primary">Đã mời</Badge>
      <Badge variant="success" dot>
        Hoạt động
      </Badge>
      <Badge variant="warning" dot>
        Bị khoá
      </Badge>
      <Badge variant="danger" dot>
        Lỗi
      </Badge>
    </div>
  ),
};
export const StatusDots: Story = {
  render: () => (
    <div className="flex flex-col gap-2">
      <StatusDot tone="success">Hoạt động</StatusDot>
      <StatusDot tone="primary">Đã mời</StatusDot>
      <StatusDot tone="warning">Bị khoá</StatusDot>
      <StatusDot tone="muted">Vô hiệu hoá</StatusDot>
    </div>
  ),
};
export const Environments: Story = {
  render: () => (
    <div className="flex gap-2">
      <EnvBadge env="dev" />
      <EnvBadge env="staging" />
      <EnvBadge env="prod" />
    </div>
  ),
};
