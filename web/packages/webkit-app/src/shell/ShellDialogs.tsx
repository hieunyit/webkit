import React, { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { errorText, type WebkitModule } from '@hieunyit/webkit-core';
import { Alert, Button, Dialog, FormField, Input } from '@hieunyit/webkit-ui';
import { GlobalSearchModal } from './GlobalSearchModal';
import type { AppShellOverlays } from './AppShell';

/** Các hộp thoại toàn cục của shell, tách chunk để không nằm trong bundle ban đầu. */
export default function ShellDialogs({
  modules,
  overlays,
  searchOpen,
  onSearchClose,
  shortcutsOpen,
  onShortcutsClose,
}: {
  modules: WebkitModule[];
  overlays?: AppShellOverlays;
  searchOpen: boolean;
  onSearchClose: () => void;
  shortcutsOpen: boolean;
  onShortcutsClose: () => void;
}) {
  const { t } = useTranslation('core');
  const [reauthCode, setReauthCode] = useState('');
  const [reauthError, setReauthError] = useState<string | null>(null);
  const [reauthBusy, setReauthBusy] = useState(false);
  const [privacyBusy, setPrivacyBusy] = useState(false);
  const [privacyError, setPrivacyError] = useState<string | null>(null);
  return (
    <>
      <GlobalSearchModal open={searchOpen} onClose={onSearchClose} modules={modules} />

      {/* Keyboard Shortcuts (?) */}
      <Dialog open={shortcutsOpen} onClose={onShortcutsClose} title={t('shortcuts.title')}>
        <dl className="space-y-2 text-[length:var(--wk-text-sm)]">
          <div className="flex items-center justify-between">
            <dt>{t('shortcuts.globalSearch')}</dt>
            <dd className="rounded-[var(--wk-r-1)] border border-[var(--wk-border)] bg-[var(--wk-subtle)] px-2 py-0.5 font-mono text-[length:var(--wk-text-xs)]">
              Ctrl K
            </dd>
          </div>
          <div className="flex items-center justify-between">
            <dt>{t('shortcuts.pageSearch')}</dt>
            <dd className="rounded-[var(--wk-r-1)] border border-[var(--wk-border)] bg-[var(--wk-subtle)] px-2 py-0.5 font-mono text-[length:var(--wk-text-xs)]">
              /
            </dd>
          </div>
          <div className="flex items-center justify-between">
            <dt>{t('shortcuts.showHelp')}</dt>
            <dd className="rounded-[var(--wk-r-1)] border border-[var(--wk-border)] bg-[var(--wk-subtle)] px-2 py-0.5 font-mono text-[length:var(--wk-text-xs)]">
              ?
            </dd>
          </div>
          <div className="flex items-center justify-between">
            <dt>{t('shortcuts.closeModal')}</dt>
            <dd className="rounded-[var(--wk-r-1)] border border-[var(--wk-border)] bg-[var(--wk-subtle)] px-2 py-0.5 font-mono text-[length:var(--wk-text-xs)]">
              Esc
            </dd>
          </div>
        </dl>
      </Dialog>

      {/* Re-authentication MFA Modal (UI-08: 403 reauthentication_required) — <form>: Enter gửi mã. */}
      {overlays && (
        <Dialog
          open={overlays.reauthOpen}
          onClose={() => {
            if (reauthBusy) return;
            setReauthCode('');
            setReauthError(null);
            overlays.onReauthCancel();
          }}
          title={t('auth.reauthTitle')}
          description={t('auth.reauthSubtitle')}
          onSubmit={(e) => {
            e.preventDefault();
            const code = reauthCode.trim();
            if (!code || reauthBusy) return;
            setReauthError(null);
            setReauthBusy(true);
            void overlays
              .onReauthSubmit(code)
              .then(() => setReauthCode(''))
              .catch((err) => setReauthError(errorText(err, t)))
              .finally(() => setReauthBusy(false));
          }}
          footer={
            <>
              <Button
                variant="outline"
                disabled={reauthBusy}
                onClick={() => {
                  setReauthCode('');
                  setReauthError(null);
                  overlays.onReauthCancel();
                }}
              >
                {t('app.cancel')}
              </Button>
              <Button type="submit" disabled={reauthBusy || !reauthCode.trim()} aria-busy={reauthBusy || undefined}>
                {reauthBusy ? t('auth.verifying') : t('auth.verify')}
              </Button>
            </>
          }
        >
          <div className="space-y-3">
            {reauthError && <Alert variant="danger">{reauthError}</Alert>}
            <FormField label={t('auth.mfaCode')} required>
              <Input
                autoFocus
                inputMode="numeric"
                autoComplete="one-time-code"
                value={reauthCode}
                disabled={reauthBusy}
                onChange={(e) => setReauthCode(e.target.value)}
              />
            </FormField>
          </div>
        </Dialog>
      )}

      {/* Privacy Notice Modal (403 privacy_notice_required) */}
      {overlays && (
        <Dialog
          open={Boolean(overlays.privacyNotice)}
          onClose={() => undefined}
          title={t('auth.privacyTitle')}
          footer={
            <Button
              disabled={privacyBusy}
              aria-busy={privacyBusy || undefined}
              onClick={() => {
                if (privacyBusy) return;
                setPrivacyError(null);
                setPrivacyBusy(true);
                void overlays
                  .onPrivacyAcknowledge()
                  .catch((err) => setPrivacyError(errorText(err, t)))
                  .finally(() => setPrivacyBusy(false));
              }}
            >
              {t('auth.privacyAcknowledge')}
            </Button>
          }
        >
          <div className="space-y-3">
            {privacyError && <Alert variant="danger">{privacyError}</Alert>}
            <div className="whitespace-pre-wrap text-[length:var(--wk-text-sm)]">
              {overlays.privacyNotice?.content}
            </div>
          </div>
        </Dialog>
      )}
    </>
  );
}
