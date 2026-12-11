import type { Meta, StoryObj } from '@storybook/react';
import { Tabs } from '../components/Tabs';

const meta = { title: 'Navigation/Tabs', component: Tabs } satisfies Meta<typeof Tabs>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {
  args: {
    tabs: [
      { id: 'users', label: 'Người dùng', badge: 12, content: <p>Danh sách người dùng</p> },
      { id: 'groups', label: 'Nhóm', content: <p>Danh sách nhóm</p> },
      { id: 'sa', label: 'Service account', content: <p>Danh sách service account</p> },
    ],
  },
};
