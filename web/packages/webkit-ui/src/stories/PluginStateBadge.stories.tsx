import type { Meta, StoryObj } from '@storybook/react';
import { PLUGIN_STATES, PluginStateBadge } from '../components/PluginStateBadge';

const LABELS: Record<string, string> = {
  enabled: 'Đang bật',
  disabled: 'Đang tắt',
  pending_approval: 'Chờ duyệt năng lực',
  failed: 'Lỗi khởi động',
  tripped: 'Ngắt tự động',
  missing: 'Không có trong bản build',
};

const meta = {
  title: 'Plugin/PluginStateBadge',
  component: PluginStateBadge,
  args: { state: 'enabled', label: LABELS.enabled! },
} satisfies Meta<typeof PluginStateBadge>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Enabled: Story = {};

export const AllStates: Story = {
  render: () => (
    <div className="flex flex-wrap items-center gap-2">
      {PLUGIN_STATES.map((s) => (
        <PluginStateBadge key={s} state={s} label={LABELS[s]!} />
      ))}
    </div>
  ),
};

export const WithReason: Story = {
  args: { state: 'tripped', label: LABELS.tripped!, title: 'Quá 20 lỗi 5xx trong 60 giây' },
};
