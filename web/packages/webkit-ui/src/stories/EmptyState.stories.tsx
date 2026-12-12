import type { Meta, StoryObj } from '@storybook/react';
import { ApiError } from '@hieunyit/webkit-core';
import { EmptyState, ErrorState, ForbiddenState } from '../components/DataStates';

const meta = { title: 'Feedback/EmptyState', component: EmptyState } satisfies Meta<typeof EmptyState>;
export default meta;
type Story = StoryObj<typeof meta>;

export const First: Story = { args: { createLabel: 'Tạo mới', onCreate: () => undefined } };
export const Filtered: Story = { args: { filtered: true, onClearFilters: () => undefined } };
export const Error: Story = {
  render: () => (
    <ErrorState
      error={
        new ApiError({
          status: 500,
          requestId: 'req_01J9XYZ',
          problem: { type: 'about:blank', title: 'Lỗi máy chủ', status: 500, code: 'internal' },
        })
      }
      onRetry={() => undefined}
    />
  ),
};
export const Forbidden: Story = { render: () => <ForbiddenState requiredPermission="user:manage" /> };
