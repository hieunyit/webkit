import type { Meta, StoryObj } from '@storybook/react';
import { Button } from '../components/primitives';
import { PageContainer, PageHeader } from '../templates/LayoutPrimitives';

function LayoutExample() {
  return (
    <PageContainer className="space-y-6">
      <PageHeader
        title="Danh tính và truy cập"
        description="Quản lý người dùng, nhóm và chính sách truy cập của tổ chức."
        actions={<Button>Thêm người dùng</Button>}
      />
      <div className="h-48 rounded-[var(--wk-r-2)] border border-dashed border-[var(--wk-border)] bg-[var(--wk-surface)]" />
    </PageContainer>
  );
}

const meta = {
  title: 'Templates/Layout primitives',
  component: LayoutExample,
} satisfies Meta<typeof LayoutExample>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {};
