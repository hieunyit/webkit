import React, { Suspense, lazy, useCallback, useEffect, useRef, useState } from 'react';
import {
  useForm,
  type DefaultValues,
  type FieldValues,
  type Path,
  type Resolver,
  type UseFormReturn,
  type UseFormSetError,
} from 'react-hook-form';
import { zodResolver } from '@hookform/resolvers/zod';
import type { ZodType } from 'zod';
import {
  describeError,
  describeFieldError,
  generateIdempotencyKey,
  isApiError,
  type ApiProblem,
  type ErrorTranslate,
  SESSION_LOST_EVENT,
  getDraftOwner,
} from '@hieunyit/webkit-core';
import { Alert } from './primitives';
import type { Conflict412DialogProps } from './Conflict412Dialog';

// Hộp so sánh 412 chỉ tải khi có xung đột (chunk riêng, không vào bundle ban đầu).
const LazyConflict412Dialog = /* @__PURE__ */ lazy(() => import('./Conflict412Dialog').then((m) => ({ default: m.Conflict412Dialog })));

export function jsonPointerToFieldPath(pointer: string): string {
  return pointer
    .replace(/^\//, '')
    .split('/')
    .map((seg) => seg.replace(/~1/g, '/').replace(/~0/g, '~'))
    .join('.');
}

/**
 * Gắn lỗi 422 của server vào ô form; trả các lỗi không gắn được (hiện ở FormErrorSummary).
 * O2: thông điệp dịch từ `errors[].code` (`validation.<code>`) và `code` của problem (`errors.<code>`), không dùng
 * `message`/`detail` tiếng Anh làm thông điệp chính. Lỗi ở gốc body (`pointer: ""`) và lỗi tham số query/path
 * (`parameter`) không thuộc ô nào nên vào danh sách trả về. `translate` mặc định là bộ dịch của createWebkitI18n.
 */
export function applyProblemErrorsToForm<TFieldValues extends FieldValues>(
  error: unknown,
  setError: UseFormSetError<TFieldValues>,
  knownFields?: string[],
  translate?: ErrorTranslate,
): string[] {
  const unmapped: string[] = [];
  if (!isApiError(error)) {
    if (error instanceof Error) unmapped.push(error.message);
    return unmapped;
  }

  const problem: ApiProblem = error.problem;
  if (!problem.errors || problem.errors.length === 0) {
    unmapped.push(describeError(error, translate).message);
    return unmapped;
  }

  const knownSet = knownFields ? new Set(knownFields) : null;
  for (const fieldErr of problem.errors) {
    const message = describeFieldError(fieldErr, translate);
    if (fieldErr.pointer) {
      const path = jsonPointerToFieldPath(fieldErr.pointer);
      if (path && (!knownSet || knownSet.has(path))) {
        setError(path as Path<TFieldValues>, {
          type: fieldErr.code || 'server',
          message,
        });
        continue;
      }
    }
    unmapped.push(fieldErr.parameter ? `${fieldErr.parameter}: ${message}` : message);
  }
  return unmapped;
}

const DRAFT_PREFIX = 'wk:draft:';
/** Field names never written to a draft: credentials, one-time codes and secrets. */
const SENSITIVE_FIELD = /pass|secret|token|code|otp|key|pin/i;

function withoutSensitive(value: unknown): unknown {
  if (Array.isArray(value)) return value.map(withoutSensitive);
  if (isPlainObject(value)) {
    const out: Record<string, unknown> = {};
    for (const [k, v] of Object.entries(value)) if (!SENSITIVE_FIELD.test(k)) out[k] = withoutSensitive(v);
    return out;
  }
  return value;
}

function isPlainObject(value: unknown): value is Record<string, unknown> {
  return Boolean(value) && typeof value === 'object' && Object.getPrototypeOf(value) === Object.prototype;
}

/** Draft over current values, object by object: a subtree left out of the draft (a sensitive name) keeps its value. */
function mergeDraft(current: unknown, draft: unknown): unknown {
  if (!isPlainObject(current) || !isPlainObject(draft)) return draft;
  const out: Record<string, unknown> = { ...current };
  for (const [k, v] of Object.entries(draft)) out[k] = mergeDraft(current[k], v);
  return out;
}

interface StoredDraft {
  owner: string;
  values: Record<string, unknown>;
}

function readDraft(key: string): StoredDraft | null {
  try {
    const raw = sessionStorage.getItem(DRAFT_PREFIX + key);
    if (raw === null) return null;
    sessionStorage.removeItem(DRAFT_PREFIX + key);
    const v = JSON.parse(raw) as unknown;
    if (!isPlainObject(v) || typeof v.owner !== 'string' || !isPlainObject(v.values)) return null;
    return { owner: v.owner, values: v.values };
  } catch {
    return null;
  }
}

export function useWebkitForm<TFieldValues extends FieldValues>(
  schema: ZodType<TFieldValues, any>,
  options?: {
    defaultValues?: NoInfer<DefaultValues<TFieldValues>>;
    /**
     * Keeps unsaved edits across a lost session: when the app dispatches SESSION_LOST_EVENT and the form is dirty, its
     * values (without credential, code, token or secret fields) go to sessionStorage under this key with the signed-in
     * user's id (getDraftOwner), and the next form mounted with the same key restores them once, only for that user.
     * Use a key unique to the edited object, e.g. `group:${id}`.
     */
    draftKey?: string;
    /** With draftKey: the form loads server data with reset(), so restore over that first reset instead of on mount. */
    draftAfterReset?: boolean;
  },
): UseFormReturn<TFieldValues> {
  const form = useForm<TFieldValues>({
    resolver: zodResolver(schema as ZodType<TFieldValues, FieldValues>) as unknown as Resolver<TFieldValues>,
    defaultValues: options?.defaultValues,
  });
  const draftKey = options?.draftKey;
  // formState is a proxy: reading isDirty during render subscribes to it, so the session-lost handler sees it.
  if (draftKey) void form.formState.isDirty;
  const pending = useRef<StoredDraft | null | undefined>(undefined);
  if (pending.current === undefined) pending.current = draftKey ? readDraft(draftKey) : null;
  const formRef = useRef(form);
  formRef.current = form;

  useEffect(() => {
    if (!draftKey) return undefined;
    const save = () => {
      const f = formRef.current;
      const owner = getDraftOwner();
      if (!f.formState.isDirty || owner === null) return;
      try {
        const draft: StoredDraft = { owner, values: withoutSensitive(f.getValues()) as Record<string, unknown> };
        sessionStorage.setItem(DRAFT_PREFIX + draftKey, JSON.stringify(draft));
      } catch {
        // storage full or disabled: the edits are lost as before
      }
    };
    window.addEventListener(SESSION_LOST_EVENT, save);
    return () => window.removeEventListener(SESSION_LOST_EVENT, save);
  }, [draftKey]);

  const apply = useCallback((reset: UseFormReturn<TFieldValues>['reset']) => {
    const draft = pending.current;
    if (!draft) return;
    pending.current = null;
    if (draft.owner !== getDraftOwner()) return; // someone else signed in on this tab: drop the draft
    reset(mergeDraft(formRef.current.getValues(), draft.values) as TFieldValues, { keepDefaultValues: true });
  }, []);

  const afterReset = Boolean(options?.draftAfterReset);
  useEffect(() => {
    if (!afterReset) apply(form.reset);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- once, on mount
  }, []);

  // react-hook-form keeps one form object and refreshes its formState on every render, so wrap reset in place
  // (a copy of the object would freeze formState). The original reset is kept from the first render.
  const originalReset = useRef(form.reset);
  if (draftKey && afterReset && form.reset === originalReset.current) {
    const reset = originalReset.current;
    form.reset = ((values, keep) => {
      reset(values, keep);
      apply(reset);
    }) as UseFormReturn<TFieldValues>['reset'];
  }
  return form;
}

export function useIdempotencyKey(resetTrigger?: unknown): {
  key: string;
  rotate: () => string;
} {
  const keyRef = useRef<string>(generateIdempotencyKey());
  const prevTrigger = useRef<unknown>(resetTrigger);
  if (prevTrigger.current !== resetTrigger) {
    prevTrigger.current = resetTrigger;
    keyRef.current = generateIdempotencyKey();
  }
  return {
    key: keyRef.current,
    rotate: () => {
      keyRef.current = generateIdempotencyKey();
      return keyRef.current;
    },
  };
}

// useUnsavedChangesWarning, UnsavedChangesGuard, NavigationGuardContext: xem ./NavigationGuard.tsx (export qua index).

export function FormErrorSummary({ errors }: { errors: string[] }) {
  if (errors.length === 0) return null;
  return (
    <Alert variant="danger" data-testid="wk-form-error-summary">
      {errors.length === 1 ? (
        <span>{errors[0]}</span>
      ) : (
        <ul className="list-disc space-y-1 pl-4">
          {errors.map((msg, idx) => (
            <li key={idx}>{msg}</li>
          ))}
        </ul>
      )}
    </Alert>
  );
}

// ---------------------------------------------------------------------------------------------
// UI-07 / §5 #13: xử lý 412 (If-Match cũ) chuẩn cho mọi form sửa.
// ---------------------------------------------------------------------------------------------

/** Giá trị If-Match từ trường `version` của đối tượng (ETag dạng `"v<version>"`); không có version thì undefined. */
export function versionIfMatch(version: number | null | undefined): string | undefined {
  return typeof version === 'number' ? `"v${version}"` : undefined;
}

/** Lỗi ghi do If-Match không còn khớp (412 etag_mismatch / precondition_failed). */
export function isConflict412(error: unknown): boolean {
  return isApiError(error) && error.status === 412;
}

/** Trải đối tượng lồng nhau thành khoá dạng `a.b.c` để so từng trường trong hộp xung đột. */
export function flattenFormValues(values: unknown, prefix = ''): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  if (values === null || typeof values !== 'object' || Array.isArray(values)) {
    if (prefix) out[prefix] = values;
    return out;
  }
  for (const [k, v] of Object.entries(values as Record<string, unknown>)) {
    const key = prefix ? `${prefix}.${k}` : k;
    if (v !== null && typeof v === 'object' && !Array.isArray(v)) Object.assign(out, flattenFormValues(v, key));
    else out[key] = v;
  }
  return out;
}

/** Bản mới nhất trên server: giá trị theo hình dạng form và ETag/If-Match dùng cho lần ghi tiếp theo. */
export interface Conflict412Latest<TValues> {
  values: TValues;
  /** If-Match của bản mới nhất (vd. `versionIfMatch(obj.version)`); bỏ trống để client dùng ETag đã cache. */
  etag?: string;
}

export interface UseConflict412Options<TValues> {
  /** GET lại đối tượng và trả về giá trị theo hình dạng form (+ ETag). Gọi khi gặp 412. */
  loadLatest: () => Promise<Conflict412Latest<TValues>>;
  /** Form react-hook-form: lấy giá trị đang nhập và nạp lại bản mới khi bấm "Tải bản mới nhất". */
  form?: { getValues: () => TValues; reset: (values: TValues) => void };
  /** Nhãn hiển thị theo khoá (dạng `a.b`). Có nhãn thì hộp chỉ so các khoá có nhãn. */
  fieldLabels?: Record<string, string>;
  /** Thay hành vi "Tải bản mới nhất" (mặc định: `form.reset(latest.values)`). */
  onReloadLatest?: (latest: Conflict412Latest<TValues>) => void;
  /** Tiêu đề hộp (mặc định: tiêu đề 412). */
  title?: string;
  /** If-Match ban đầu cho form mở sẵn khi mount (tương đương gọi `begin` ngay). */
  initialIfMatch?: string;
}

export interface Conflict412Guard {
  /**
   * Gọi trong `catch` của lần ghi. Lỗi là 412: GET bản mới, mở hộp so sánh và trả `true` (caller dừng xử lý).
   * Lỗi khác: trả `false` để caller xử lý như thường. `localValues` mặc định là `form.getValues()`.
   */
  handle: (error: unknown, localValues?: unknown) => Promise<boolean>;
  /** Chụp If-Match lúc mở form (vd. `versionIfMatch(obj.version)`): lần ghi so với đúng bản người dùng đã thấy. */
  begin: (etag: string | undefined) => void;
  /** If-Match cho lần ghi (bản đã chụp, hoặc bản mới sau "Tải bản mới nhất"); undefined: client dùng ETag cache. */
  ifMatch: string | undefined;
  /** Hộp so sánh đang mở. */
  open: boolean;
  /** Phần tử hộp so sánh (nạp lười). `FormDialog`/`FormPage` nhận qua prop `conflict` và tự vẽ. */
  dialog: React.ReactNode;
}

/**
 * Xử lý 412 chuẩn cho form sửa có If-Match (UI-07): so sánh giá trị đang nhập với bản trên server,
 * nút "Tải bản mới nhất" nạp lại form và cập nhật If-Match. Dùng cùng `FormDialog`/`FormPage` (`conflict={guard}`)
 * để module có hộp này mà không phải tự viết.
 *
 * ```tsx
 * const conflict = useConflict412({ form, loadLatest: async () => { const r = await api.GET(...); return { values: toForm(r), etag: versionIfMatch(r.version) }; } });
 * const onSubmit = form.handleSubmit(async (v) => {
 *   try { await api.PATCH(path, { body: v, ifMatch: conflict.ifMatch }); }
 *   catch (err) { if (await conflict.handle(err)) return; setErrors(applyProblemErrorsToForm(err, form.setError)); }
 * });
 * <FormDialog conflict={conflict} ...>
 * ```
 */
export function useConflict412<TValues = Record<string, unknown>>(opts: UseConflict412Options<TValues>): Conflict412Guard {
  const optsRef = useRef(opts);
  optsRef.current = opts;
  const [ifMatch, setIfMatch] = useState<string | undefined>(opts.initialIfMatch);
  const [state, setState] = useState<{
    local: Record<string, unknown>;
    server: Record<string, unknown>;
    latest: Conflict412Latest<TValues>;
  } | null>(null);

  const pick = useCallback((flat: Record<string, unknown>) => {
    const labels = optsRef.current.fieldLabels;
    if (!labels) return flat;
    const out: Record<string, unknown> = {};
    for (const k of Object.keys(labels)) out[k] = flat[k];
    return out;
  }, []);

  const handle = useCallback(
    async (error: unknown, localValues?: unknown) => {
      if (!isConflict412(error)) return false;
      const o = optsRef.current;
      const local = localValues ?? o.form?.getValues() ?? {};
      let latest: Conflict412Latest<TValues>;
      try {
        latest = await o.loadLatest();
      } catch {
        return false;
      }
      setState({ local: pick(flattenFormValues(local)), server: pick(flattenFormValues(latest.values)), latest });
      return true;
    },
    [pick],
  );

  const close = useCallback(() => setState(null), []);
  const stateRef = useRef(state);
  stateRef.current = state;
  const reload = useCallback(() => {
    const cur = stateRef.current;
    setState(null);
    if (!cur) return;
    const o = optsRef.current;
    setIfMatch(cur.latest.etag);
    if (o.onReloadLatest) o.onReloadLatest(cur.latest);
    else o.form?.reset(cur.latest.values);
  }, []);

  const dialogProps: Conflict412DialogProps | null = state
    ? {
        open: true,
        onClose: close,
        localValues: state.local,
        serverValues: state.server,
        fieldLabels: opts.fieldLabels,
        onReloadLatest: reload,
        title: opts.title,
      }
    : null;

  const dialog = dialogProps ? (
    <Suspense fallback={null}>
      <LazyConflict412Dialog {...dialogProps} />
    </Suspense>
  ) : null;

  return { handle, begin: setIfMatch, ifMatch, open: Boolean(state), dialog };
}
