import type { Meta, StoryObj } from '@storybook/react';
import { Button, Card, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from '../components/primitives';

const meta = { title: 'Primitives/Card', component: Card } satisfies Meta<typeof Card>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {
  render: () => (
    <Card className="max-w-md">
      <CardHeader bordered>
        <CardTitle>Mật khẩu</CardTitle>
        <CardDescription>Đổi lần cuối 3 tháng trước.</CardDescription>
      </CardHeader>
      <CardContent>Nên dùng mật khẩu dài và không trùng với dịch vụ khác.</CardContent>
      <CardFooter>
        <Button variant="outline">Đổi mật khẩu</Button>
      </CardFooter>
    </Card>
  ),
};
