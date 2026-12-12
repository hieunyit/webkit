import type { Meta, StoryObj } from '@storybook/react';
import { ApiError } from '@hieunyit/webkit-core';
import { UploadField, type UploadFn } from '../components/UploadField';

/** Giả lập upload: tiến độ 10%/200 ms; file tên "virus" trả lỗi file_infected. */
const fakeUpload: UploadFn<{ id: string }> = (file, o) =>
  new Promise((resolve, reject) => {
    let p = 0;
    const timer = setInterval(() => {
      p += 10;
      o.onProgress({ percent: p });
      if (p >= 100) {
        clearInterval(timer);
        if (file.name.includes('virus')) {
          reject(new ApiError({ status: 422, problem: { type: 'about:blank', title: 'x', status: 422, code: 'file_infected', request_id: '' } }));
        } else {
          resolve({ id: file.name });
        }
      }
    }, 200);
    o.signal.addEventListener('abort', () => {
      clearInterval(timer);
      reject(new DOMException('Aborted', 'AbortError'));
    });
  });

const meta = {
  title: 'Form/UploadField',
  component: UploadField<{ id: string }>,
  args: { upload: fakeUpload, maxBytes: 10 * 1024 * 1024, accept: 'image/*,application/pdf' },
} satisfies Meta<typeof UploadField<{ id: string }>>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {};
export const Multiple: Story = { args: { multiple: true } };
export const Disabled: Story = { args: { disabled: true } };
