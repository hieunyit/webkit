import type { Meta, StoryObj } from '@storybook/react';
import { useState } from 'react';
import { Button } from '../components/primitives';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { Dialog } from '../components/Dialog';
import { Input } from '../components/primitives';

const meta = { title: 'Overlay/Dialog', component: Dialog } satisfies Meta<typeof Dialog>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Basic: Story = {
  args: { open: true, onClose: () => undefined, title: 'Mời người dùng', children: null },
  render: function Render() {
    const [open, setOpen] = useState(true);
    return (
      <>
        <Button onClick={() => setOpen(true)}>Mở hộp thoại</Button>
        <Dialog
          open={open}
          onClose={() => setOpen(false)}
          title="Mời người dùng"
          description="Người nhận sẽ có 7 ngày để chấp nhận lời mời."
          footer={
            <>
              <Button variant="outline" onClick={() => setOpen(false)}>
                Huỷ
              </Button>
              <Button onClick={() => setOpen(false)}>Gửi lời mời</Button>
            </>
          }
        >
          <label className="flex flex-col gap-1.5 text-sm">
            Email
            <Input type="email" />
          </label>
        </Dialog>
      </>
    );
  },
};
export const Confirm: Story = {
  args: { open: true, onClose: () => undefined, title: '', children: null },
  render: () => (
    <ConfirmDialog
      open
      onClose={() => undefined}
      onConfirm={() => undefined}
      title="Vô hiệu hoá bob@x.io"
      affectedCount={1}
      requireConfirmText="bob@x.io"
    />
  ),
};

export const PresetSizes: Story = {
  args: { open: false, onClose: () => undefined, title: 'Dialog size', children: null },
  render: function Render() {
    const [size, setSize] = useState<'sm' | 'md' | 'lg' | 'xl' | 'full'>('md');
    const [open, setOpen] = useState(false);
    return (
      <div className="flex flex-wrap gap-2">
        {(['sm', 'md', 'lg', 'xl', 'full'] as const).map((preset) => (
          <Button key={preset} variant="outline" onClick={() => { setSize(preset); setOpen(true); }}>{preset}</Button>
        ))}
        <Dialog open={open} onClose={() => setOpen(false)} title={`Dialog size: ${size}`} size={size}>
          Dialog layout at the selected preset size.
        </Dialog>
      </div>
    );
  },
};
