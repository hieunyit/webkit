import type { Meta, StoryObj } from '@storybook/react';
import { Checkbox, Input, Label, Switch, Textarea } from '../components/primitives';
import { useState } from 'react';

const meta = { title: 'Primitives/Input', component: Input } satisfies Meta<typeof Input>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {
  render: (args) => (
    <div className="flex max-w-sm flex-col gap-1.5">
      <Label htmlFor="sb-email">Email</Label>
      <Input id="sb-email" placeholder="ten@congty.vn" {...args} />
    </div>
  ),
};
export const Invalid: Story = {
  render: () => (
    <div className="flex max-w-sm flex-col gap-1.5">
      <Label htmlFor="sb-bad">Email</Label>
      <Input id="sb-bad" aria-invalid defaultValue="khong-hop-le" />
    </div>
  ),
};
export const ReadOnly: Story = {
  render: () => (
    <div className="flex max-w-sm flex-col gap-1.5">
      <Label htmlFor="sb-ro">Mã người dùng</Label>
      <Input id="sb-ro" readOnly defaultValue="usr_01J9" />
    </div>
  ),
};
export const TextareaAndChecks: Story = {
  render: function Render() {
    const [on, setOn] = useState(true);
    return (
      <div className="flex max-w-sm flex-col gap-3">
        <Label htmlFor="sb-ta">Ghi chú</Label>
        <Textarea id="sb-ta" />
        <label className="flex items-center gap-2 text-sm">
          <Checkbox /> Nhớ thiết bị này
        </label>
        <Switch checked={on} onCheckedChange={setOn} aria-label="Thông báo email" />
      </div>
    );
  },
};
