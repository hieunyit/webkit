import type { Meta, StoryObj } from '@storybook/react';
import { Card } from '../components/primitives';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '../components/Table';

const meta = { title: 'Data/Table', component: Table } satisfies Meta<typeof Table>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {
  render: () => (
    <Card className="overflow-clip">
      <Table>
        <caption className="sr-only">Người dùng</caption>
        <TableHeader>
          <TableRow>
            <TableHead scope="col">Tên</TableHead>
            <TableHead scope="col">Email</TableHead>
            <TableHead scope="col">Trạng thái</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          <TableRow>
            <TableCell>Alice</TableCell>
            <TableCell>alice@x.io</TableCell>
            <TableCell>Hoạt động</TableCell>
          </TableRow>
          <TableRow selected>
            <TableCell>Bob</TableCell>
            <TableCell>bob@x.io</TableCell>
            <TableCell>Bị khoá</TableCell>
          </TableRow>
        </TableBody>
      </Table>
    </Card>
  ),
};
