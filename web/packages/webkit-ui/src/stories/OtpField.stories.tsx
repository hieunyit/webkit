import type { Meta, StoryObj } from '@storybook/react';
import { useState } from 'react';
import { OtpField } from '../components/OtpInput';

const meta = { title: 'Forms/OtpField', component: OtpField } satisfies Meta<typeof OtpField>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {
  args: { label: 'Mã 6 số', value: '', onChange: () => undefined },
  render: function Render(args) {
    const [v, setV] = useState('');
    return <OtpField {...args} value={v} onChange={setV} />;
  },
};
