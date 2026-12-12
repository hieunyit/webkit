import React, { useState } from 'react';
import type { Meta, StoryObj } from '@storybook/react';
import { Plus } from 'lucide-react';
import { HubPage, ListPage, DetailPage, type HubTab } from '../templates/PageTemplates';
import { Button } from '../components/primitives';

interface Row {
  id: string;
  name: string;
  status: string;
}
const rows: Row[] = [
  { id: 'u1', name: 'Alice Nguyễn', status: 'active' },
  { id: 'u2', name: 'Bob Trần', status: 'locked' },
];
const columns = [
  { id: 'name', accessorKey: 'name', header: 'Tên' },
  { id: 'status', accessorKey: 'status', header: 'Trạng thái' },
];

function UsersList({ onOpen }: { onOpen: (id: string) => void }) {
  const [status, setStatus] = useState('');
  return (
    <ListPage<Row>
      searchValue=""
      onSearchChange={() => undefined}
      filters={[
        {
          key: 'status',
          label: 'Trạng thái',
          value: status,
          options: [
            { value: 'active', label: 'Hoạt động' },
            { value: 'locked', label: 'Bị khoá' },
          ],
          onChange: setStatus,
        },
      ]}
      tableProps={{
        tableId: 'sb.hub.users',
        data: status ? rows.filter((r) => r.status === status) : rows,
        columns,
        onRowClick: (r) => onOpen(r.id),
      }}
    />
  );
}

/** Hub quản trị mẫu: header (h1, mô tả, thao tác chính bên phải), thanh tab cuộn ngang, mở chi tiết có nút quay lại. */
function HubDemo({ manyTabs = false, initialDetail = '' }: { manyTabs?: boolean; initialDetail?: string }) {
  const [tab, setTab] = useState('users');
  const [detail, setDetail] = useState(initialDetail);
  const open = rows.find((r) => r.id === detail);
  const extra: HubTab[] = manyTabs
    ? ['Mẫu email', 'Quyền riêng tư', 'Lịch sử nhập/xuất', 'Tác vụ nền', 'Token lâu không dùng'].map((label, i) => ({
        id: `extra-${i}`,
        label,
        content: <p>{label}</p>,
      }))
    : [];
  return (
    <HubPage
      title="Danh tính và truy cập"
      description="Quản lý người dùng, nhóm và service account"
      activeTab={tab}
      onTabChange={setTab}
      detail={
        open ? (
          <DetailPage
            onBack={() => setDetail('')}
            backLabel="Người dùng"
            title={open.name}
            copyableId={open.id}
            actions={<Button variant="danger">Vô hiệu hoá</Button>}
            tabs={[{ id: 'overview', label: 'Tổng quan', content: <p>Thông tin {open.name}</p> }]}
          />
        ) : undefined
      }
      tabs={[
        {
          id: 'users',
          label: 'Người dùng',
          badge: rows.length,
          content: <UsersList onOpen={setDetail} />,
          actions: (
            <Button>
              <Plus className="h-4 w-4" aria-hidden="true" />
              Mời người dùng
            </Button>
          ),
        },
        { id: 'groups', label: 'Nhóm', content: <p>Danh sách nhóm</p>, actions: <Button>Tạo nhóm</Button> },
        ...extra,
      ]}
    />
  );
}

const meta = { title: 'Templates/HubPage', component: HubDemo } satisfies Meta<typeof HubDemo>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = { args: {} };

/** 6+ tab ở độ rộng tablet: thanh tab cuộn ngang, không gãy dòng. */
export const ManyTabsTablet: Story = {
  args: { manyTabs: true },
  parameters: { viewport: { defaultViewport: 'tablet' } },
  decorators: [
    (Story) => (
      <div style={{ maxWidth: 640 }}>
        <Story />
      </div>
    ),
  ],
};

/** Chi tiết đang mở: thay header + tab, luôn có nút quay lại. */
export const DetailOpen: Story = { args: { initialDetail: 'u1' } };
