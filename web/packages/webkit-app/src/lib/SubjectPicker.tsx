import React, { useEffect, useId, useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { X } from 'lucide-react';
import { useAuth } from '@hieunyit/webkit-core';
import { Input } from '@hieunyit/webkit-ui';

type SubjectKind = 'user' | 'group' | 'service_account';

interface SubjectOption {
  id: string;
  label: string;
  detail?: string;
}

interface SubjectPickerProps {
  kind: SubjectKind;
  /** id đang chọn ('' = chưa chọn). */
  value: string;
  onChange: (id: string, option?: SubjectOption) => void;
  disabled?: boolean;
  placeholder?: string;
  /** Nhãn hiển thị cho `value` có sẵn từ đầu (vd. chủ sở hữu mặc định là người đang đăng nhập). */
  valueOption?: SubjectOption;
  // FormField truyền xuống qua cloneElement.
  id?: string;
  'aria-invalid'?: boolean;
  'aria-describedby'?: string;
  /** Khi dùng ngoài FormField (vd. ô lọc của danh sách). */
  'aria-label'?: string;
}

const UUID_RE = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const DEBOUNCE_MS = 250;
const LIMIT = 8;

function useDebounced(value: string, ms: number) {
  const [v, setV] = useState(value);
  useEffect(() => {
    const h = setTimeout(() => setV(value), ms);
    return () => clearTimeout(h);
  }, [value, ms]);
  return v;
}

/**
 * Ô chọn chủ thể (user / group / service account) có tìm kiếm: gõ ≥2 ký tự để tìm bằng API danh sách
 * (`q` cho /users và /groups; /service-accounts không có `q` nên lọc theo tên phía client trên 200 bản ghi đầu).
 * Dán thẳng một UUID vẫn dùng được. Mẫu combobox ARIA 1.2: ↑/↓ chọn, Enter chọn, Esc đóng.
 */
export function SubjectPicker({
  kind,
  value,
  onChange,
  disabled,
  placeholder,
  valueOption,
  id,
  'aria-invalid': ariaInvalid,
  'aria-describedby': describedBy,
  'aria-label': ariaLabel,
}: SubjectPickerProps) {
  const { t } = useTranslation('core');
  const { api } = useAuth();
  const autoId = useId();
  const inputId = id ?? autoId;
  const listId = `${inputId}-listbox`;
  const [text, setText] = useState('');
  const [picked, setPicked] = useState<SubjectOption | null>(null);
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(0);
  const q = useDebounced(text.trim(), DEBOUNCE_MS);

  // Đổi loại chủ thể hoặc form reset ('' từ ngoài) thì bỏ lựa chọn cũ.
  useEffect(() => {
    if (!value) setPicked(null);
  }, [value]);
  useEffect(() => {
    setText('');
    setPicked(null);
  }, [kind]);

  const enabled = !disabled && !value && q.length >= 2 && !UUID_RE.test(q);
  const search = useQuery({
    queryKey: ['subject-picker', kind, kind === 'service_account' ? '' : q],
    enabled,
    staleTime: 30_000,
    queryFn: async (): Promise<SubjectOption[]> => {
      if (kind === 'user') {
        const res = await api.GET('/users', { query: { q, page_size: LIMIT } });
        return res.items.map((u) => ({ id: u.id, label: u.name || u.email, detail: u.email }));
      }
      if (kind === 'group') {
        const res = await api.GET('/groups', { query: { q, page_size: LIMIT } });
        return res.items.map((g) => ({ id: g.id, label: g.name, detail: g.description || undefined }));
      }
      const res = await api.GET('/service-accounts', { query: { page_size: 200 } });
      return res.items.map((s) => ({ id: s.id, label: s.name, detail: s.description || undefined }));
    },
  });

  const options = useMemo<SubjectOption[]>(() => {
    if (UUID_RE.test(text.trim())) return [{ id: text.trim(), label: t('admin.subjectPicker.useId', { id: text.trim() }) }];
    const items = search.data ?? [];
    if (kind !== 'service_account') return items;
    const needle = q.toLowerCase();
    return items.filter((o) => `${o.label} ${o.detail ?? ''}`.toLowerCase().includes(needle)).slice(0, LIMIT);
  }, [search.data, kind, q, text, t]);

  useEffect(() => setActive(0), [options]);

  const choose = (opt: SubjectOption) => {
    // A pasted id has no name: show a plain label, not the id.
    setPicked(UUID_RE.test(text.trim()) && opt.id === text.trim() ? { id: opt.id, label: t('admin.subjectPicker.selected') } : opt);
    setOpen(false);
    setText('');
    onChange(opt.id, opt);
  };
  const clear = () => {
    setPicked(null);
    onChange('');
  };

  const shown = value ? (picked?.id === value ? picked : valueOption?.id === value ? valueOption : { id: value, label: t('admin.subjectPicker.selected') }) : null;
  if (shown) {
    const picked = shown;
    return (
      <div
        className="flex min-h-9 items-center justify-between gap-2 rounded-[var(--wk-r-2)] border border-[var(--wk-border)] px-3 py-1.5 text-[length:var(--wk-text-sm)]"
        data-testid="wk-subject-picked"
      >
        <span className="min-w-0">
          <span className="font-semibold">{picked.label}</span>
          {picked.detail && <span className="ml-2 text-[var(--wk-muted-fg)]">{picked.detail}</span>}
        </span>
        <button
          type="button"
          id={inputId}
          onClick={clear}
          disabled={disabled}
          aria-label={t('admin.subjectPicker.clear', { label: picked.label })}
          className="inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-[var(--wk-r-1)] text-[var(--wk-muted-fg)] hover:bg-[var(--wk-subtle)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--wk-focus)]"
        >
          <X className="h-4 w-4" aria-hidden="true" />
        </button>
      </div>
    );
  }

  const showList = open && text.trim().length >= 2;
  const status = search.isError
    ? 'error'
    : options.length === 0
      ? search.isFetching || q !== text.trim()
        ? 'loading'
        : 'empty'
      : 'ok';
  const activeOpt = status === 'ok' ? options[active] : undefined;

  return (
    <div className="relative">
      <Input
        id={inputId}
        role="combobox"
        aria-autocomplete="list"
        aria-expanded={showList}
        aria-controls={listId}
        aria-activedescendant={showList && activeOpt ? `${listId}-${active}` : undefined}
        aria-invalid={ariaInvalid}
        aria-describedby={describedBy}
        aria-label={ariaLabel}
        autoComplete="off"
        disabled={disabled}
        value={text}
        placeholder={placeholder ?? t(`admin.subjectPicker.placeholder.${kind}`)}
        onChange={(e) => {
          setText(e.target.value);
          setOpen(true);
        }}
        onFocus={() => setOpen(true)}
        onBlur={() => setOpen(false)}
        onKeyDown={(e) => {
          if (e.key === 'ArrowDown' && options.length > 0) {
            e.preventDefault();
            setOpen(true);
            setActive((i) => (i + 1) % options.length);
          } else if (e.key === 'ArrowUp' && options.length > 0) {
            e.preventDefault();
            setActive((i) => (i - 1 + options.length) % options.length);
          } else if (e.key === 'Enter' && showList) {
            // Chọn mục đang trỏ, không gửi form.
            e.preventDefault();
            if (activeOpt) choose(activeOpt);
          } else if (e.key === 'Escape' && showList) {
            e.preventDefault();
            e.stopPropagation();
            setOpen(false);
          }
        }}
      />
      {showList && (
        <ul
          id={listId}
          role="listbox"
          aria-label={t(`admin.subjectPicker.placeholder.${kind}`)}
          className="absolute left-0 right-0 top-full z-20 mt-1 max-h-64 overflow-y-auto rounded-[var(--wk-r-2)] border border-[var(--wk-border)] bg-[var(--wk-surface)] py-1 [box-shadow:var(--wk-shadow-2)]"
        >
          {status === 'ok' &&
            options.map((o, i) => (
              <li
                key={o.id}
                id={`${listId}-${i}`}
                role="option"
                aria-selected={i === active}
                // mousedown: chọn trước khi input mất focus (blur đóng danh sách).
                onMouseDown={(e) => {
                  e.preventDefault();
                  choose(o);
                }}
                onMouseEnter={() => setActive(i)}
                className={`flex cursor-pointer flex-col px-3 py-2 text-[length:var(--wk-text-sm)] ${i === active ? 'bg-[var(--wk-subtle)]' : ''}`}
              >
                <span className="font-semibold">{o.label}</span>
                {o.detail && <span className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{o.detail}</span>}
              </li>
            ))}
          {status !== 'ok' && (
            <li role="presentation" className="px-3 py-2 text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">
              {status === 'error' ? t('admin.subjectPicker.error') : status === 'loading' ? t('app.loading') : t('admin.subjectPicker.noResults')}
            </li>
          )}
        </ul>
      )}
    </div>
  );
}
