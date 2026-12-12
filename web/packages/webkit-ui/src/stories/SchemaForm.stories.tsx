import type { Meta, StoryObj } from '@storybook/react';
import { SchemaForm, type JsonObjectSchema } from '../components/SchemaForm';

const schema: JsonObjectSchema = {
  type: 'object',
  required: ['base_url', 'page_size'],
  properties: {
    base_url: { type: 'string', format: 'uri', 'x-label': { vi: 'Địa chỉ API', en: 'API base URL' } },
    page_size: { type: 'integer', minimum: 1, maximum: 200, 'x-label': { vi: 'Số dòng mỗi trang', en: 'Page size' } },
    mode: { type: 'string', enum: ['sync', 'async'], 'x-label': { vi: 'Chế độ', en: 'Mode' } },
    notify: { type: 'boolean', 'x-label': { vi: 'Gửi thông báo', en: 'Send notifications' } },
    tags: { type: 'array', items: { type: 'string' }, 'x-label': { vi: 'Nhãn', en: 'Tags' } },
    api_key: {
      type: 'string',
      'x-secret': true,
      'x-env': 'WEBKIT_PLUGIN_BILLING_API_KEY',
      'x-label': { vi: 'Khoá API', en: 'API key' },
    },
  },
};

const messages = {
  secretEnv: 'Đặt qua biến môi trường',
  secretEnvVar: (n: string) => `Biến: ${n}`,
  listHint: 'Mỗi dòng một giá trị',
};

const meta = {
  title: 'Plugin/SchemaForm',
  component: SchemaForm,
  args: {
    schema,
    values: { base_url: 'https://billing.example.com', page_size: 50, mode: 'sync', notify: true, tags: ['a', 'b'] },
    title: 'Cài đặt plugin billing',
    messages,
    onSubmit: () => undefined,
  },
} satisfies Meta<typeof SchemaForm>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {};
export const ReadOnly: Story = { args: { readOnly: true } };
export const Empty: Story = { args: { values: {} } };
