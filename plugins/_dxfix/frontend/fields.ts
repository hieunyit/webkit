// Custom fields of DX fixture (generated from --fields). The server checks the same rules (backend/fields.go) and the
// OpenAPI schema DxfixAttributes describes them: change the three together.
import { z } from 'zod';
import type { components } from './api/schema';

export type Item = components['schemas']['DxfixItem'];
export type FieldType = 'string' | 'integer' | 'number' | 'boolean' | 'enum';
export interface FieldDef {
  name: string;
  type: FieldType;
  required: boolean;
  values?: readonly string[];
}

export const FIELDS: readonly FieldDef[] = [];

/** Form values: inputs hold text, checkboxes booleans. */
export interface FormValues {
  name: string;
  status: 'active' | 'archived';
  attributes: Record<string, string | boolean>;
}

const blank = (f: FieldDef) => (f.type === 'boolean' ? false : '');

export function emptyValues(): FormValues {
  return { name: '', status: 'active', attributes: Object.fromEntries(FIELDS.map((f) => [f.name, blank(f)])) };
}

export function toFormValues(item: Item): FormValues {
  const attrs = item.attributes as Record<string, unknown>;
  return {
    name: item.name,
    status: item.status,
    attributes: Object.fromEntries(
      FIELDS.map((f) => {
        const v = attrs[f.name];
        return [f.name, v === undefined || v === null ? blank(f) : f.type === 'boolean' ? Boolean(v) : String(v)];
      }),
    ),
  };
}

/** The attributes to send. Empty optional inputs are left out on create, and sent as null (removed) on edit. */
export function toAttributes(values: FormValues, forPatch: boolean): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  for (const f of FIELDS) {
    const v = values.attributes[f.name];
    if (f.type === 'boolean') out[f.name] = Boolean(v);
    else if (typeof v === 'string' && v.trim() === '') {
      if (forPatch && !f.required) out[f.name] = null;
    } else if (f.type === 'integer' || f.type === 'number') out[f.name] = Number(v);
    else out[f.name] = typeof v === 'string' ? v.trim() : v;
  }
  return out;
}

/** The zod schema of the form; messages come from the plugin's i18n (validation.*). */
export function formSchema(t: (key: string) => string) {
  const attr = (f: FieldDef): z.ZodTypeAny => {
    if (f.type === 'boolean') return z.boolean();
    const empty = (v: string) => v.trim() === '';
    let s = z.string().refine((v) => !f.required || !empty(v), t('validation.required'));
    if (f.type === 'string') s = s.refine((v) => v.length <= 4000, t('validation.tooLong'));
    if (f.type === 'integer') s = s.refine((v) => empty(v) || /^-?\d+$/.test(v.trim()), t('validation.integer'));
    if (f.type === 'number') s = s.refine((v) => empty(v) || Number.isFinite(Number(v)), t('validation.number'));
    if (f.type === 'enum') s = s.refine((v) => empty(v) || (f.values ?? []).includes(v), t('validation.choice'));
    return s;
  };
  return z.object({
    name: z.string().trim().min(1, t('validation.required')).max(120, t('validation.nameLength')),
    status: z.enum(['active', 'archived']),
    attributes: z.object(Object.fromEntries(FIELDS.map((f) => [f.name, attr(f)]))),
  });
}

/** Display text of a value in the list (choices and yes/no are translated, numbers localized). */
export function display(f: FieldDef, value: unknown, t: (key: string) => string, locale: string): string {
  if (value === undefined || value === null || value === '') return '—';
  if (f.type === 'boolean') return t(value ? 'boolean.true' : 'boolean.false');
  if (f.type === 'enum') return t(`values.${f.name}.${String(value)}`);
  if (f.type === 'integer' || f.type === 'number') return new Intl.NumberFormat(locale).format(Number(value));
  return String(value);
}
