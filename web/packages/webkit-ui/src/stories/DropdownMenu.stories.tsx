import type { Meta, StoryObj } from '@storybook/react';
import { MoreHorizontal } from 'lucide-react';
import { Button } from '../components/primitives';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '../components/DropdownMenu';

const meta = { title: 'Overlay/DropdownMenu', component: DropdownMenu } satisfies Meta<typeof DropdownMenu>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {
  render: () => (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="outline" size="icon" aria-label="Thêm thao tác">
          <MoreHorizontal className="h-4 w-4" aria-hidden="true" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent>
        <DropdownMenuLabel>Người dùng</DropdownMenuLabel>
        <DropdownMenuItem>Khoá</DropdownMenuItem>
        <DropdownMenuItem>Đặt lại MFA</DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem disabled>Xoá (cần quyền)</DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  ),
};
