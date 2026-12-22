import type { Meta, StoryObj } from '@storybook/react';
import { useState } from 'react';
import { z } from 'zod';
import { useTranslation } from 'react-i18next';
import { ApiError } from '@hieunyit/webkit-core';
import { Button, Input } from '../components/primitives';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { Conflict412Dialog } from '../components/Conflict412Dialog';
import { FormField } from '../components/FormField';
import { FormErrorSummary, applyProblemErrorsToForm, useConflict412, useWebkitForm, versionIfMatch } from '../components/Form';
import { NavigationGuardContext, type NavigationGuardComponent } from '../components/NavigationGuard';
import { FormDialog, FormPage } from '../templates/PageTemplates';

const meta = { title: 'Form/Concurrency & unsaved changes', component: Conflict412Dialog } satisfies Meta<typeof Conflict412Dialog>;
export default meta;
type Story = StoryObj<typeof meta>;

/** Hộp so sánh 412 (UI-07): giá trị của bạn cạnh bản mới trên máy chủ, nút "Tải bản mới nhất". */
export const Conflict412: Story = {
  args: {
    open: true,
    onClose: () => undefined,
    onReloadLatest: () => undefined,
    localValues: { name: 'Vận hành', description: 'Nhóm trực ca đêm' },
    serverValues: { name: 'Vận hành (mới)', description: 'Nhóm trực ca đêm' },
    fieldLabels: { name: 'Tên nhóm', description: 'Mô tả' },
  },
  // Dialog vẽ qua portal: giữ một phần tử trong #storybook-root để công cụ axe biết story đã vẽ xong.
  render: (args) => (
    <>
      <p className="text-sm">Lưu nhóm gặp 412</p>
      <Conflict412Dialog {...args} />
    </>
  ),
};

const schema = z.object({ name: z.string().min(1), description: z.string() });

/** FormDialog + useConflict412: lần lưu đầu gặp 412, hộp so sánh tự hiện; tải bản mới rồi lưu lại thì thành công. */
export const EditFormWith412: Story = {
  args: Conflict412.args,
  render: function Render() {
    const [open, setOpen] = useState(true);
    const [errors, setErrors] = useState<string[]>([]);
    const [serverVersion, setServerVersion] = useState(7);
    const [saved, setSaved] = useState<string | null>(null);
    const form = useWebkitForm(schema, { defaultValues: { name: 'Vận hành', description: 'Nhóm ops' } });
    const conflict = useConflict412({
      form,
      initialIfMatch: versionIfMatch(6),
      loadLatest: async () => ({
        values: { name: 'Vận hành (mới)', description: 'Nhóm ops' },
        etag: versionIfMatch(serverVersion),
      }),
      fieldLabels: { name: 'Tên nhóm', description: 'Mô tả' },
    });
    const onSubmit = form.handleSubmit(async (values) => {
      setErrors([]);
      try {
        if (conflict.ifMatch !== versionIfMatch(serverVersion)) {
          throw new ApiError({ status: 412, problem: { type: 'about:blank', title: 'Precondition failed', status: 412, code: 'etag_mismatch' } as never });
        }
        setServerVersion((v) => v + 1);
        setSaved(values.name);
        setOpen(false);
      } catch (err) {
        if (await conflict.handle(err)) return;
        setErrors(applyProblemErrorsToForm(err, form.setError));
      }
    });
    return (
      <>
        <Button onClick={() => setOpen(true)}>Sửa nhóm</Button>
        {saved && <p className="mt-2 text-sm">Đã lưu: {saved}</p>}
        <FormDialog
          open={open}
          onClose={() => setOpen(false)}
          title="Sửa nhóm"
          isDirty={form.formState.isDirty}
          isSubmitting={form.formState.isSubmitting}
          onSubmit={onSubmit}
          conflict={conflict}
        >
          <FormErrorSummary errors={errors} />
          <FormField label="Tên nhóm">
            <Input {...form.register('name')} />
          </FormField>
          <FormField label="Mô tả">
            <Input {...form.register('description')} />
          </FormField>
        </FormDialog>
      </>
    );
  },
};

/** Guard minh hoạ (app thật dùng useBlocker của TanStack Router): hộp xác nhận i18n khi rời form chưa lưu. */
const DemoGuard: NavigationGuardComponent = ({ when }) => {
  const { t } = useTranslation('core');
  const [asking, setAsking] = useState(false);
  return (
    <>
      <Button variant="outline" onClick={() => (when ? setAsking(true) : undefined)}>
        Đi tới trang khác
      </Button>
      <ConfirmDialog
        open={asking}
        onClose={() => setAsking(false)}
        onConfirm={() => setAsking(false)}
        title={t('errors.unsavedTitle')}
        description={t('errors.unsavedDesc')}
        confirmLabel={t('errors.unsavedLeave')}
      />
    </>
  );
};

/** FormPage có thay đổi chưa lưu: điều hướng nội bộ bị chặn và hỏi xác nhận. */
export const UnsavedChangesGuard: Story = {
  args: Conflict412.args,
  render: function Render() {
    const form = useWebkitForm(schema, { defaultValues: { name: 'Vận hành', description: '' } });
    return (
      <NavigationGuardContext.Provider value={DemoGuard}>
        <FormPage title="Hồ sơ nhóm" isDirty={form.formState.isDirty} onSubmit={(e) => e.preventDefault()}>
          <FormField label="Tên nhóm" description="Sửa ô này rồi bấm 'Đi tới trang khác'.">
            <Input {...form.register('name')} />
          </FormField>
        </FormPage>
      </NavigationGuardContext.Provider>
    );
  },
};
