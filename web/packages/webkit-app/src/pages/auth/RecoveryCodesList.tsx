import React, { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Check, Copy, Download } from 'lucide-react';
import { Button } from '@hieunyit/webkit-ui';

interface RecoveryCodesListProps {
  codes: string[];
  /** Tên file khi tải xuống (mặc định `recovery-codes.txt`). */
  fileName?: string;
}

/** Danh sách mã khôi phục (hiện một lần) kèm nút "Sao chép tất cả" và "Tải .txt". Dùng ở EnrollMfa và Cài đặt › Bảo mật. */
export function RecoveryCodesList({ codes, fileName = 'recovery-codes.txt' }: RecoveryCodesListProps) {
  const { t } = useTranslation('core');
  const [copied, setCopied] = useState<'ok' | 'fail' | null>(null);
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  useEffect(() => () => {
    if (timer.current) clearTimeout(timer.current);
  }, []);

  const text = `${t('auth.recoveryFileHeader')}\n\n${codes.join('\n')}\n`;

  const copyAll = async () => {
    try {
      if (!navigator.clipboard) throw new Error('clipboard unavailable');
      await navigator.clipboard.writeText(codes.join('\n'));
      setCopied('ok');
    } catch {
      setCopied('fail');
    }
    if (timer.current) clearTimeout(timer.current);
    timer.current = setTimeout(() => setCopied(null), 2000);
  };

  const download = () => {
    const blob = new Blob([text], { type: 'text/plain;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = fileName;
    document.body.appendChild(a);
    a.click();
    a.remove();
    URL.revokeObjectURL(url);
  };

  return (
    <div className="space-y-2">
      <ul
        aria-label={t('auth.recoveryCodesTitle')}
        data-testid="wk-recovery-codes"
        className="grid grid-cols-[repeat(auto-fit,minmax(min(100%,9rem),1fr))] gap-2 rounded-[var(--wk-r-2)] border border-[var(--wk-border)] bg-[var(--wk-subtle)] p-3 font-mono text-[length:var(--wk-text-xs)]"
      >
        {codes.map((c) => (
          <li key={c} className="select-all [overflow-wrap:anywhere]">{c}</li>
        ))}
      </ul>
      <div className="flex flex-wrap items-center gap-2">
        <Button type="button" size="sm" variant="outline" onClick={() => void copyAll()}>
          {copied === 'ok' ? <Check className="h-4 w-4" aria-hidden="true" /> : <Copy className="h-4 w-4" aria-hidden="true" />}
          {t('auth.recoveryCopyAll')}
        </Button>
        <Button type="button" size="sm" variant="outline" onClick={download}>
          <Download className="h-4 w-4" aria-hidden="true" />
          {t('auth.recoveryDownload')}
        </Button>
        <span role="status" aria-live="polite" className="text-[length:var(--wk-text-xs)] text-[var(--wk-muted-fg)]">
          {copied === 'ok' ? t('auth.recoveryCopied') : copied === 'fail' ? t('auth.recoveryCopyFailed') : ''}
        </span>
      </div>
    </div>
  );
}
