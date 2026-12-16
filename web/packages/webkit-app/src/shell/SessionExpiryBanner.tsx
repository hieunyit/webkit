import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { AlertTriangle } from 'lucide-react';
import type { SessionInfo } from '@hieunyit/webkit-core';

const WARNING_MS = 5 * 60 * 1000;
const CLOCK_MS = 15_000;

export function SessionExpiryBanner({ session, onExtend }: { session: SessionInfo | null; onExtend: () => void }) {
  const { t } = useTranslation('core');
  const [now, setNow] = useState(() => Date.now());
  const idleAt = session?.idle_expires_at ? Date.parse(session.idle_expires_at) : Infinity;
  const absoluteAt = session?.expires_at ? Date.parse(session.expires_at) : Infinity;
  const expiresAt = Math.min(idleAt, absoluteAt);
  const expired = expiresAt <= now;

  useEffect(() => {
    if (!Number.isFinite(expiresAt) || expired) return;
    const timer = window.setInterval(() => setNow(Date.now()), CLOCK_MS);
    return () => window.clearInterval(timer);
  }, [expiresAt, expired]);

  const remaining = expiresAt - now;
  if (!session || !Number.isFinite(remaining) || remaining <= 0 || remaining >= WARNING_MS) return null;

  return (
    <div role="status" className="flex items-center gap-3 border-b border-[var(--wk-border)] bg-[var(--wk-warning-soft)] px-4 py-2 text-[length:var(--wk-text-sm)] text-[var(--wk-fg)]">
      <AlertTriangle className="h-4 w-4 shrink-0 text-[var(--wk-warning)]" aria-hidden="true" />
      <span>{t('banners.sessionExpiring')}</span>
      {idleAt <= absoluteAt && <button type="button" onClick={onExtend} className="ml-auto font-medium text-[var(--wk-primary)] hover:underline">{t('banners.extendSession')}</button>}
    </div>
  );
}
