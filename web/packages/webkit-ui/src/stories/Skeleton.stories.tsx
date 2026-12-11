import type { Meta, StoryObj } from '@storybook/react';
import { LoadingState } from '../components/DataStates';
import { Skeleton } from '../components/primitives';

const meta = { title: 'Feedback/Skeleton', component: Skeleton } satisfies Meta<typeof Skeleton>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Bars: Story = {
  render: () => (
    <div className="flex max-w-sm flex-col gap-2">
      <Skeleton className="h-4 w-1/2" />
      <Skeleton className="h-4 w-full" />
      <Skeleton className="h-4 w-3/4" />
    </div>
  ),
};
export const TableLoading: Story = { render: () => <LoadingState rows={4} /> };
