import React, { useEffect, useId, useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { X } from 'lucide-react';
import { useAuth } from '@hieunyit/webkit-core';
import { Input, Select } from '@hieunyit/webkit-ui';
import { parseScope } from './scope';

interface ScopeOption {
  id: string;
  label: string;
  detail?: string;
}

interface ScopePickerProps {
  /** `module.loại:id` đang chọn ('' = toàn hệ thống). */
  value: string;
  onChange: (scope: string) => void;
  disabled?: boolean;
  /**
   * Lọc đối tượng theo các quyền này: chỉ hiện nơi người dùng có ít nhất một quyền (vd. quyền của token đang tạo).
   * Bỏ trống = member:manage (gán role). Mảng rỗng: chưa tìm, nhắc chọn quyền trước.
   */
  permissions?: string[];
  // FormField truyền xuống qua cloneElement.
  id?: string;
  'aria-invalid'?: boolean;
  'aria-describedby'?: string;
}

const UUID_RE = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const DEBOUNCE_MS = 250;
const LIMIT = 10;

function useDebounced(value: string, ms: number) {
  const [v, setV] = useState(value);
  useEffect(() => {
    const h = setTimeout(() => setV(value), ms);
    return () => clearTimeout(h);
  }, [value, ms]);
  return v;
}

/**
 * Ô chọn phạm vi của một lần gán role: chọn loại (GET /scope-kinds) rồi tìm đối tượng theo tên (GET /scopes:search), chỉ
 * hiện những đối tượng người đang gán có member:manage. Để trống loại = toàn hệ thống. Dán thẳng một UUID vẫn dùng
 * được. Giá trị ra là `module.loại:id` như ô nhập cũ. Mẫu combobox ARIA 1.2: ↑/↓, Enter chọn, Esc đóng.
 */
export function ScopePicker({
  value,
  onChange,
  disabled,
  permissions,
  id,
  'aria-invalid': ariaInvalid,
  'aria-describedby': describedBy,
}: ScopePickerProps) {
  const { t, i18n } = useTranslation('core');
  const { api } = useAuth();
  const autoId = useId();
  const inputId = id ?? autoId;
  const listId = `${inputId}-listbox`;
  const [kind, setKind] = useState('');
  const [text, setText] = useState('');
  const [picked, setPicked] = useState<ScopeOption | null>(null);
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(0);
  const q = useDebounced(text.trim(), DEBOUNCE_MS);

  const kinds = useQuery({
    queryKey: ['scope-kinds'],
    staleTime: 5 * 60_000,
    queryFn: async () => (await api.GET('/scope-kinds', { query: { page_size: 200 } })).items,
  });
  const lang = i18n.language?.startsWith('en') ? 'en' : 'vi';

  // Form reset ('' từ ngoài) bỏ lựa chọn cũ; một giá trị có sẵn chọn đúng loại của nó.
  useEffect(() => {
    if (!value) {
      setPicked(null);
      return;
    }
    const s = parseScope(value);
    if (s) setKind(`${s.module}.${s.type}`);
  }, [value]);

  const needPermission = permissions !== undefined && permissions.length === 0;
  const search = useQuery({
    queryKey: ['scope-picker', kind, q, permissions ?? null],
    enabled: !disabled && !value && kind !== '' && open && !needPermission && !UUID_RE.test(q),
    staleTime: 30_000,
    queryFn: async (): Promise<ScopeOption[]> => {
      const res = await api.GET('/scopes:search', { query: { kind, q: q || undefined, limit: LIMIT, permission: permissions } });
      return res.items.map((s) => ({ id: s.id, label: s.name || t('admin.scopePicker.unnamed') }));
    },
  });

  const options = useMemo<ScopeOption[]>(() => {
    const raw = text.trim();
    if (UUID_RE.test(raw)) return [{ id: raw, label: t('admin.scopePicker.useId', { id: raw }) }];
    return search.data ?? [];
  }, [search.data, text, t]);
  useEffect(() => setActive(0), [options]);

  const choose = (opt: ScopeOption) => {
    // A pasted id has no name: show a plain label, not the id.
    setPicked(UUID_RE.test(text.trim()) && opt.id === text.trim() ? { id: opt.id, label: t('admin.scopePicker.selected') } : opt);
    setOpen(false);
    setText('');
    onChange(`${kind}:${opt.id}`);
  };
  const clear = () => {
    setPicked(null);
    onChange('');
  };

  const kindLabel = (k: string) => {
    const found = kinds.data?.find((x) => `${x.module}.${x.type}` === k);
    return found ? found.label[lang] : k;
  };

  const kindSelect = (
    <Select
      aria-label={t('admin.scopePicker.kind')}
      value={kind}
      disabled={disabled || Boolean(value)}
      onChange={(e) => {
        setKind(e.target.value);
        setText('');
        if (value) onChange('');
      }}
    >
      <option value="">{t('admin.scopePicker.global')}</option>
      {(kinds.data ?? []).map((k) => (
        <option key={`${k.module}.${k.type}`} value={`${k.module}.${k.type}`}>
          {k.label[lang]}
        </option>
      ))}
    </Select>
  );

  if (value) {
    const s = parseScope(value);
    const shown = picked && s && picked.id === s.id ? picked : { id: s?.id ?? value, label: t('admin.scopePicker.selected') };
    return (
      <div className="space-y-2">
        {kindSelect}
        <div
          className="flex min-h-9 items-center justify-between gap-2 rounded-[var(--wk-r-2)] border border-[var(--wk-border)] px-3 py-1.5 text-[length:var(--wk-text-sm)]"
          data-testid="wk-scope-picked"
        >
          <span className="min-w-0">
            <span className="font-semibold">{shown.label}</span>
            <span className="ml-2 text-[var(--wk-muted-fg)]">{kindLabel(kind)}</span>
          </span>
          <button
            type="button"
            id={inputId}
            onClick={clear}
            disabled={disabled}
            aria-label={t('admin.scopePicker.clear', { label: shown.label })}
            className="inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-[var(--wk-r-1)] text-[var(--wk-muted-fg)] hover:bg-[var(--wk-subtle)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--wk-focus)]"
          >
            <X className="h-4 w-4" aria-hidden="true" />
          </button>
        </div>
      </div>
    );
  }

  if (kind === '') return kindSelect;

  const showList = open;
  const status = search.isError
    ? 'error'
    : needPermission && options.length === 0
      ? 'need-permission'
      : options.length === 0
      ? search.isFetching || q !== text.trim()
        ? 'loading'
        : 'empty'
      : 'ok';
  const activeOpt = status === 'ok' ? options[active] : undefined;

  return (
    <div className="space-y-2">
      {kindSelect}
      <div className="relative">
        <Input
          id={inputId}
          role="combobox"
          aria-label={id ? undefined : t('admin.scopePicker.placeholder', { kind: kindLabel(kind) })}
          aria-autocomplete="list"
          aria-expanded={showList}
          aria-controls={listId}
          aria-activedescendant={showList && activeOpt ? `${listId}-${active}` : undefined}
          aria-invalid={ariaInvalid}
          aria-describedby={describedBy}
          autoComplete="off"
          disabled={disabled}
          value={text}
          placeholder={t('admin.scopePicker.placeholder', { kind: kindLabel(kind) })}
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
            aria-label={t('admin.scopePicker.placeholder', { kind: kindLabel(kind) })}
            className="absolute left-0 right-0 top-full z-20 mt-1 max-h-64 overflow-y-auto rounded-[var(--wk-r-2)] border border-[var(--wk-border)] bg-[var(--wk-surface)] py-1 [box-shadow:var(--wk-shadow-2)]"
          >
            {status === 'ok' &&
              options.map((o, i) => (
                <li
                  key={o.id}
                  id={`${listId}-${i}`}
                  role="option"
                  aria-selected={i === active}
                  onMouseDown={(e) => {
                    e.preventDefault();
                    choose(o);
                  }}
                  onMouseEnter={() => setActive(i)}
                  className={`flex cursor-pointer flex-col px-3 py-2 text-[length:var(--wk-text-sm)] ${i === active ? 'bg-[var(--wk-subtle)]' : ''}`}
                >
                  <span className="font-semibold">{o.label}</span>
                  {o.detail && <span className="truncate text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">{o.detail}</span>}
                </li>
              ))}
            {status !== 'ok' && (
              <li role="presentation" className="px-3 py-2 text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">
                {status === 'error'
                  ? t('admin.scopePicker.error')
                  : status === 'need-permission'
                    ? t('admin.scopePicker.needPermission')
                    : status === 'loading'
                      ? t('app.loading')
                      : t('admin.scopePicker.noResults')}
              </li>
            )}
          </ul>
        )}
      </div>
    </div>
  );
}
