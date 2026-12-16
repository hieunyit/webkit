import React, { useState } from 'react';
import type { Meta, StoryObj } from '@storybook/react';
import { Plus } from 'lucide-react';
import { Badge, Button, Card, CardContent, CardHeader, CardTitle, Input, Select } from '../components/primitives';
import { FormField } from '../components/FormField';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '../components/Table';
import { Dialog } from '../components/Dialog';
import { DataTable } from '../components/DataTable';
import { DetailPage, FormPage, HubPage, ListPage } from '../templates/PageTemplates';

type Person = { id: string; name: string; email: string; status: 'active' | 'invited' };
const people: Person[] = [
  { id: 'u-101', name: 'Nguyễn Minh Anh', email: 'minh.anh@example.com', status: 'active' },
  { id: 'u-102', name: 'Trần Quốc Bảo', email: 'quoc.bao@example.com', status: 'invited' },
  { id: 'u-103', name: 'Lê Thu Hà', email: 'thu.ha@example.com', status: 'active' },
];

const meta = { title: 'Golden patterns/Enterprise pages' } satisfies Meta;
export default meta;
type Story = StoryObj<typeof meta>;

export const ListWithFilters: Story = {
  render: () => {
    const [status, setStatus] = useState('');
    const rows = status ? people.filter((p) => p.status === status) : people;
    return (
      <ListPage<Person>
        title="Người dùng"
        description="Quản lý danh tính, trạng thái và quyền truy cập."
        searchValue=""
        onSearchChange={() => undefined}
        searchPlaceholder="Tìm theo tên hoặc email"
        filters={[{ key: 'status', label: 'Trạng thái', value: status, options: [{ value: 'active', label: 'Đang hoạt động' }, { value: 'invited', label: 'Đang chờ' }], onChange: setStatus }]}
        primaryAction={<Button><Plus className="h-4 w-4" aria-hidden="true" /> Mời người dùng</Button>}
        tableProps={{
          tableId: 'golden.users', data: rows,
          columns: [
            { accessorKey: 'name', header: 'Họ và tên' },
            { accessorKey: 'email', header: 'Email' },
            { accessorKey: 'status', header: 'Trạng thái', cell: ({ getValue }) => <Badge variant={String(getValue()) === 'active' ? 'success' : 'warning'}>{String(getValue()) === 'active' ? 'Đang hoạt động' : 'Đang chờ'}</Badge> },
          ],
        }}
      />
    );
  },
};

export const DetailWithHistory: Story = {
  render: () => (
    <DetailPage
      title="Nguyễn Minh Anh"
      subtitle="minh.anh@example.com"
      backLabel="Người dùng"
      onBack={() => undefined}
      copyableId="u-101"
      statusBadge={<Badge variant="success">Đang hoạt động</Badge>}
      tabs={[
        { id: 'overview', label: 'Tổng quan', content: <Card><CardHeader bordered><CardTitle>Thông tin tài khoản</CardTitle></CardHeader><CardContent className="grid gap-4 sm:grid-cols-2"><div><p className="text-xs text-[var(--wk-muted-fg)]">Email</p><p>minh.anh@example.com</p></div><div><p className="text-xs text-[var(--wk-muted-fg)]">Nhóm</p><p>Vận hành</p></div></CardContent></Card> },
        { id: 'history', label: 'Lịch sử thay đổi', content: <Card><CardHeader bordered><CardTitle>Hoạt động gần đây</CardTitle></CardHeader><CardContent className="p-0"><Table><TableHeader><TableRow><TableHead>Thời điểm</TableHead><TableHead>Thao tác</TableHead><TableHead>Người thực hiện</TableHead><TableHead>Kết quả</TableHead></TableRow></TableHeader><TableBody><TableRow><TableCell>16/12/2026 09:42</TableCell><TableCell>Cập nhật nhóm</TableCell><TableCell>Quản trị viên</TableCell><TableCell><Badge variant="success">Thành công</Badge></TableCell></TableRow><TableRow><TableCell>12/12/2026 14:08</TableCell><TableCell>Mời người dùng</TableCell><TableCell>Quản trị viên</TableCell><TableCell><Badge variant="success">Thành công</Badge></TableCell></TableRow></TableBody></Table></CardContent></Card> },
      ]}
    />
  ),
};

export const HubWithForm: Story = {
  render: () => {
    const [tab, setTab] = useState('overview');
    return (
      <HubPage
        title="Cấu hình tổ chức"
        description="Quản lý thông tin hiển thị và thành viên tổ chức."
        activeTab={tab}
        onTabChange={setTab}
        tabs={[
          { id: 'overview', label: 'Tổng quan', content: <Card><CardContent className="p-5">Thông tin và chỉ số tổ chức.</CardContent></Card> },
          { id: 'settings', label: 'Cài đặt', content: <FormPage title="Thông tin tổ chức" headingLevel={2} submitLabel="Lưu thay đổi" onSubmit={(e) => e.preventDefault()}><FormField label="Tên tổ chức" required><Input defaultValue="Công ty Example" /></FormField><FormField label="Múi giờ"><Select defaultValue="Asia/Ho_Chi_Minh"><option value="Asia/Ho_Chi_Minh">(UTC+07:00) Việt Nam</option></Select></FormField></FormPage> },
        ]}
      />
    );
  },
};

export const LargeDialogWithTable: Story = {
  render: () => {
    const [open, setOpen] = useState(true);
    return (
      <div className="min-h-[36rem]">
        <Button variant="outline" onClick={() => setOpen(true)}>Chọn thành viên</Button>
        <Dialog open={open} onClose={() => setOpen(false)} title="Thêm thành viên vào nhóm" description="Chọn người dùng cần thêm. Quyền của nhóm sẽ áp dụng ngay sau khi lưu." size="xl" footer={<><Button variant="outline" onClick={() => setOpen(false)}>Huỷ</Button><Button onClick={() => setOpen(false)}>Thêm 2 thành viên</Button></>}>
          <div className="space-y-4">
            <FormField label="Tìm người dùng"><Input type="search" placeholder="Tên hoặc email" /></FormField>
            <Table><TableHeader><TableRow><TableHead><input type="checkbox" aria-label="Chọn tất cả người dùng" /></TableHead><TableHead>Người dùng</TableHead><TableHead>Email</TableHead><TableHead>Trạng thái</TableHead></TableRow></TableHeader><TableBody>{people.map((p) => <TableRow key={p.id}><TableCell><input type="checkbox" aria-label={`Chọn ${p.name}`} defaultChecked={p.id !== 'u-102'} /></TableCell><TableCell>{p.name}</TableCell><TableCell>{p.email}</TableCell><TableCell><Badge variant={p.status === 'active' ? 'success' : 'warning'}>{p.status === 'active' ? 'Đang hoạt động' : 'Đang chờ'}</Badge></TableCell></TableRow>)}</TableBody></Table>
          </div>
        </Dialog>
      </div>
    );
  },
};
