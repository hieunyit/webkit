import React, { useEffect, useMemo, useState } from 'react';
import { Controller, type FieldValues, type Path } from 'react-hook-form';
import { z, type ZodType } from 'zod';
import { FormField } from './FormField';
import { Badge, Input, Select, Switch, Textarea } from './primitives';
import { FormErrorSummary, applyProblemErrorsToForm, useWebkitForm, type Conflict412Guard } from './Form';
import { FormPage } from '../templates/PageTemplates';

type I18nText = { vi?: string; en?: string };

/**
 * Tập con JSON Schema mà form tự sinh hỗ trợ (cài đặt plugin, plugin-contract §6 `settings_schema`):
 * string (enum, format email/uri, min/maxLength, pattern), integer/number (minimum/maximum), boolean,
 * array các string (mỗi dòng một giá trị), object lồng (fieldset). Trường bí mật (`x-secret`/`writeOnly`/
 * `format: password`) chỉ đặt qua biến môi trường nên không bao giờ có ô nhập.
 */
export interface JsonSchemaProp {
  type?: 'string' | 'integer' | 'number' | 'boolean' | 'array' | 'object';
  title?: string;
  description?: string;
  'x-label'?: I18nText;
  'x-description'?: I18nText;
  /** Tên biến môi trường đặt giá trị bí mật (vd. WEBKIT_PLUGIN_BILLING_API_KEY). */
  'x-env'?: string;
  'x-secret'?: boolean;
  writeOnly?: boolean;
  readOnly?: boolean;
  enum?: Array<string | number>;
  format?: string;
  pattern?: string;
  minLength?: number;
  maxLength?: number;
  minimum?: number;
  maximum?: number;
  minItems?: number;
  maxItems?: number;
  default?: unknown;
  items?: JsonSchemaProp;
  properties?: Record<string, JsonSchemaProp>;
  required?: string[];
}

export interface JsonObjectSchema extends JsonSchemaProp {
  properties?: Record<string, JsonSchemaProp>;
  required?: string[];
}

const UNSAFE_KEYS = new Set(['__proto__', 'constructor', 'prototype']);

export function isSecretProp(p: JsonSchemaProp): boolean {
  return p['x-secret'] === true || p.writeOnly === true || p.format === 'password';
}

function propToZod(p: JsonSchemaProp): ZodType {
  if (p.enum) {
    const allowed = p.enum;
    return z.any().refine((v) => allowed.includes(v as never), { message: 'not_in_enum' });
  }
  switch (p.type) {
    case 'boolean':
      return z.boolean();
    case 'integer':
    case 'number': {
      let n = p.type === 'integer' ? z.number().int() : z.number();
      if (p.minimum !== undefined) n = n.min(p.minimum);
      if (p.maximum !== undefined) n = n.max(p.maximum);
      return n;
    }
    case 'array': {
      let a = z.array(p.items ? propToZod(p.items) : z.string());
      if (p.minItems !== undefined) a = a.min(p.minItems);
      if (p.maxItems !== undefined) a = a.max(p.maxItems);
      // Ô danh sách giữ từng dòng thô khi gõ; bỏ dòng trống và đổi kiểu số lúc validate/gửi.
      const numeric = p.items?.type === 'integer' || p.items?.type === 'number';
      return z.preprocess(
        (v) =>
          Array.isArray(v)
            ? v
                .map((x) => (typeof x === 'string' ? x.trim() : x))
                .filter((x) => x !== '')
                .map((x) => (numeric && typeof x === 'string' ? Number(x) : x))
            : v,
        a,
      );
    }
    case 'object':
      return jsonSchemaToZod(p);
    default: {
      let s = z.string();
      if (p.minLength !== undefined) s = s.min(p.minLength);
      if (p.maxLength !== undefined) s = s.max(p.maxLength);
      if (p.pattern) {
        try {
          s = s.regex(new RegExp(p.pattern));
        } catch {
          // Ignore malformed regex pattern in schema
        }
      }
      if (p.format === 'email') s = s.email();
      if (p.format === 'uri' || p.format === 'url') s = s.url();
      return s;
    }
  }
}

/** JSON Schema (object) → zod object. Bỏ qua trường bí mật và readOnly (không có ô nhập). */
export function jsonSchemaToZod(schema: JsonObjectSchema): z.ZodObject<Record<string, ZodType>> {
  const shape: Record<string, ZodType> = {};
  const required = new Set(schema.required ?? []);
  for (const [key, p] of Object.entries(schema.properties ?? {})) {
    if (UNSAFE_KEYS.has(key) || isSecretProp(p) || p.readOnly) continue;
    const base = propToZod(p);
    shape[key] = required.has(key) ? base : base.optional().nullable();
  }
  return z.object(shape);
}

function editableDefaults(schema: JsonObjectSchema, values: Record<string, unknown> | undefined): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  for (const [key, p] of Object.entries(schema.properties ?? {})) {
    if (UNSAFE_KEYS.has(key) || isSecretProp(p) || p.readOnly) continue;
    const own = values && Object.prototype.hasOwnProperty.call(values, key) ? values[key] : undefined;
    const v = own ?? p.default;
    out[key] =
      p.type === 'object'
        ? editableDefaults(p, (v ?? {}) as Record<string, unknown>)
        : p.type === 'boolean'
          ? Boolean(v)
          : v ?? (p.type === 'array' ? [] : undefined);
  }
  return out;
}

/** Merge-patch (RFC 7396) chỉ gồm khoá đã đổi; xoá trắng ô tuỳ chọn → null (trở về mặc định). */
export function diffMergePatch(before: Record<string, unknown>, after: Record<string, unknown>): Record<string, unknown> {
  const patch: Record<string, unknown> = {};
  for (const [k, v] of Object.entries(after)) {
    if (UNSAFE_KEYS.has(k)) continue;
    const prev = Object.prototype.hasOwnProperty.call(before, k) ? before[k] : undefined;
    if (v && typeof v === 'object' && !Array.isArray(v) && prev && typeof prev === 'object' && !Array.isArray(prev)) {
      const sub = diffMergePatch(prev as Record<string, unknown>, v as Record<string, unknown>);
      if (Object.keys(sub).length) patch[k] = sub;
    } else if (JSON.stringify(v ?? null) !== JSON.stringify(prev ?? null)) {
      patch[k] = v === undefined ? null : v;
    }
  }
  return patch;
}

export interface SchemaFormMessages {
  /** Ô bí mật: "Đặt qua biến môi trường". */
  secretEnv: string;
  /** Gợi ý tên biến môi trường, vd. (name) => `Biến: ${name}`. */
  secretEnvVar?: (name: string) => string;
  /** Gợi ý ô danh sách: "Mỗi dòng một giá trị". */
  listHint?: string;
  /** Lựa chọn trống của select không bắt buộc. */
  emptyOption?: string;
}

export interface SchemaFormProps {
  schema: JsonObjectSchema;
  values?: Record<string, unknown>;
  title: string;
  description?: string;
  locale?: 'vi' | 'en';
  messages: SchemaFormMessages;
  /** Nhận merge-patch các khoá đã đổi. Ném ApiError 422 thì lỗi tự gắn vào ô (pointer `/key`). */
  onSubmit: (patch: Record<string, unknown>) => Promise<void> | void;
  readOnly?: boolean;
  submitLabel?: string;
  conflict?: Conflict412Guard;
  banner?: React.ReactNode;
}

/**
 * Form tự sinh từ JSON Schema, dựng trên FormPage + zod (validate phía client cùng luật với server), lỗi 422 của
 * server gắn vào ô, chỉ gửi các khoá đã đổi (merge-patch). Trường bí mật hiện "Đặt qua biến môi trường".
 */
export function SchemaForm({
  schema,
  values,
  title,
  description,
  locale = 'vi',
  messages,
  onSubmit,
  readOnly = false,
  submitLabel,
  conflict,
  banner,
}: SchemaFormProps) {
  const zodSchema = useMemo(() => jsonSchemaToZod(schema), [schema]);
  const initial = useMemo(() => editableDefaults(schema, values), [schema, values]);
  const form = useWebkitForm<FieldValues>(zodSchema as unknown as ZodType<FieldValues>, { defaultValues: initial });
  const [summary, setSummary] = useState<string[]>([]);
  // Giá trị server đổi (tải lại sau 412, lưu xong): nạp lại form.
  useEffect(() => form.reset(initial), [form, initial]);
  const text = (plain: string | undefined, i18n: I18nText | undefined) => i18n?.[locale] || i18n?.vi || i18n?.en || plain;

  const submit = form.handleSubmit(async (data) => {
    setSummary([]);
    try {
      await onSubmit(diffMergePatch(initial, data));
      form.reset(data);
    } catch (err) {
      if (conflict && (await conflict.handle(err, data))) return;
      setSummary(applyProblemErrorsToForm(err, form.setError));
    }
  });

  const errorOf = (name: string): string | undefined => {
    let cur: unknown = form.formState.errors;
    for (const seg of name.split('.')) {
      if (UNSAFE_KEYS.has(seg) || !cur || typeof cur !== 'object' || !Object.prototype.hasOwnProperty.call(cur, seg)) {
        return undefined;
      }
      cur = (cur as Record<string, unknown>)[seg];
    }
    return (cur as { message?: string } | undefined)?.message;
  };

  const renderProps = (obj: JsonObjectSchema, prefix: string): React.ReactNode =>
    Object.entries(obj.properties ?? {})
      .filter(([key]) => !UNSAFE_KEYS.has(key))
      .map(([key, p]) => {
      const name = `${prefix}${key}`;
      const label = text(p.title, p['x-label']) ?? key;
      const hint = text(p.description, p['x-description']);
      const required = (obj.required ?? []).includes(key);
      if (p.type === 'object' && !isSecretProp(p)) {
        return (
          <fieldset key={name} className="space-y-3 rounded-[var(--wk-r-2)] border border-[var(--wk-border)] p-3">
            <legend className="px-1 text-[length:var(--wk-text-sm)] font-semibold">{label}</legend>
            {renderProps(p, `${name}.`)}
          </fieldset>
        );
      }
      if (isSecretProp(p)) {
        const envHint = p['x-env'] && messages.secretEnvVar ? messages.secretEnvVar(p['x-env']) : undefined;
        return (
          <FormField key={name} label={label} description={[hint, envHint].filter(Boolean).join(' · ') || undefined}>
            <Input readOnly value="" placeholder={messages.secretEnv} data-secret="true" />
          </FormField>
        );
      }
      const disabled = readOnly || p.readOnly;
      const error = errorOf(name);
      const field = name as Path<FieldValues>;
      if (p.type === 'boolean') {
        return (
          <Controller
            key={name}
            control={form.control}
            name={field}
            render={({ field: f }) => (
              <FormField label={label} description={hint} error={error}>
                <Switch checked={Boolean(f.value)} onCheckedChange={f.onChange} disabled={disabled} aria-label={label} />
              </FormField>
            )}
          />
        );
      }
      const numeric = p.type === 'integer' || p.type === 'number';
      const toValue = (v: string) => (v === '' ? undefined : numeric ? Number(v) : v);
      if (p.enum) {
        return (
          <FormField key={name} label={label} description={hint} error={error} required={required}>
            <Select
              disabled={disabled}
              {...form.register(field, { setValueAs: (v) => (v === '' ? undefined : typeof p.enum![0] === 'number' ? Number(v) : v) })}
            >
              {!required && <option value="">{messages.emptyOption ?? '—'}</option>}
              {p.enum.map((o) => (
                <option key={String(o)} value={String(o)}>
                  {String(o)}
                </option>
              ))}
            </Select>
          </FormField>
        );
      }
      if (p.type === 'array') {
        return (
          <Controller
            key={name}
            control={form.control}
            name={field}
            render={({ field: f }) => (
              <FormField label={label} description={hint ?? messages.listHint} error={error} required={required}>
                <Textarea
                  disabled={disabled}
                  value={Array.isArray(f.value) ? (f.value as unknown[]).join('\n') : ''}
                  onChange={(e) => f.onChange(e.target.value.split('\n'))}
                  onBlur={f.onBlur}
                />
              </FormField>
            )}
          />
        );
      }
      const multiline = !numeric && (p.maxLength ?? 0) > 200;
      const common = { disabled, ...form.register(field, { setValueAs: (v: unknown) => (typeof v === 'string' ? toValue(v) : v) }) };
      return (
        <FormField key={name} label={label} description={hint} error={error} required={required}>
          {multiline ? (
            <Textarea maxLength={p.maxLength} {...common} />
          ) : (
            <Input
              type={numeric ? 'number' : p.format === 'email' ? 'email' : p.format === 'uri' || p.format === 'url' ? 'url' : 'text'}
              min={p.minimum}
              max={p.maximum}
              step={p.type === 'integer' ? 1 : undefined}
              maxLength={p.maxLength}
              {...common}
            />
          )}
        </FormField>
      );
    });

  const badgeCount = Object.values(schema.properties ?? {}).filter(isSecretProp).length;
  return (
    <FormPage
      headingLevel={2}
      title={title}
      description={description}
      isSubmitting={form.formState.isSubmitting}
      isDirty={form.formState.isDirty}
      submitDisabled={readOnly || !form.formState.isDirty}
      submitLabel={submitLabel}
      onSubmit={(e) => void submit(e)}
      conflict={conflict}
      banner={
        <>
          {banner}
          <FormErrorSummary errors={summary} />
        </>
      }
      footerStart={badgeCount > 0 ? <Badge>{messages.secretEnv}</Badge> : undefined}
    >
      {renderProps(schema, '')}
    </FormPage>
  );
}
