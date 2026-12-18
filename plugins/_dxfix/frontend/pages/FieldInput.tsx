import { useTranslation } from 'react-i18next';
import type { UseFormReturn } from 'react-hook-form';
import { Checkbox, FormField, Input, Select } from '@hieunyit/webkit-ui';
import type { FieldDef, FormValues } from '../fields';

/** The input of one custom field, registered as attributes.<name> in the form. */
export function FieldInput({ field, form }: { field: FieldDef; form: UseFormReturn<FormValues> }) {
  const { t } = useTranslation('dxfix');
  const label = t(`fields.${field.name}`);
  const path = `attributes.${field.name}` as const;
  const error = form.formState.errors.attributes?.[field.name]?.message;
  if (field.type === 'boolean') {
    return (
      <label className="flex items-center gap-2 text-[length:var(--wk-text-sm)]">
        <Checkbox {...form.register(path)} />
        {label}
      </label>
    );
  }
  return (
    <FormField label={label} required={field.required} error={typeof error === 'string' ? error : undefined}>
      {field.type === 'enum' ? (
        <Select {...form.register(path)}>
          <option value="">{field.required ? t('form.choose') : t('form.none')}</option>
          {(field.values ?? []).map((v) => (
            <option key={v} value={v}>
              {t(`values.${field.name}.${v}`)}
            </option>
          ))}
        </Select>
      ) : (
        <Input
          {...form.register(path)}
          inputMode={field.type === 'integer' ? 'numeric' : field.type === 'number' ? 'decimal' : undefined}
          maxLength={field.type === 'string' ? 4000 : undefined}
        />
      )}
    </FormField>
  );
}
