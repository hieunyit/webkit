import type { Meta, StoryObj } from '@storybook/react';
import { Info } from 'lucide-react';
import { Button } from '../components/primitives';
import { Tooltip } from '../components/Tooltip';

const meta = { title: 'Overlay/Tooltip', component: Tooltip } satisfies Meta<typeof Tooltip>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {
  args: {
    content: 'Chỉ quản trị viên gỡ được liên kết',
    children: (
      <Button variant="ghost" size="icon" aria-label="Thông tin">
        <Info className="h-4 w-4" aria-hidden="true" />
      </Button>
    ),
  },
};
