import type { Meta, StoryObj } from '@storybook/react';
import { CopyableValue, RelativeTime } from '../components/primitives';

const meta = { title: 'Primitives/CopyableValue', component: CopyableValue } satisfies Meta<typeof CopyableValue>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = { args: { value: 'req_01J9XYZ' } };
export const WithRelativeTime: Story = {
  args: { value: 'req_01J9XYZ' },
  render: () => <RelativeTime value={new Date(Date.now() - 3 * 3600_000)} />,
};
