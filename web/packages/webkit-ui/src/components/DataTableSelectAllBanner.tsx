import { useTranslation } from 'react-i18next';

export function SelectAllBanner({
  allMatching,
  totalSize,
  pageCount,
  onClear,
  onSelectAllMatching,
}: {
  allMatching: boolean;
  totalSize: number | undefined;
  pageCount: number;
  onClear: () => void;
  onSelectAllMatching: () => void;
}) {
  const { t } = useTranslation('core');
  return (
    <div
      role="status"
      data-testid="wk-select-all-banner"
      className="flex flex-wrap items-center justify-center gap-2 rounded-[var(--wk-r-2)] bg-[var(--wk-primary-soft)] px-4 py-2 text-[length:var(--wk-text-sm)] text-[var(--wk-fg)]"
    >
      {allMatching ? (
        <>
          <span>{t('bulk.allMatchingSelected', { count: totalSize })}</span>
          <button type="button" className="font-semibold text-[var(--wk-primary)] hover:underline" onClick={onClear}>
            {t('bulk.clearSelection')}
          </button>
        </>
      ) : (
        <>
          <span>{t('bulk.pageSelected', { count: pageCount })}</span>
          <button
            type="button"
            className="font-semibold text-[var(--wk-primary)] hover:underline"
            onClick={onSelectAllMatching}
          >
            {t('bulk.selectAllMatching', { count: totalSize })}
          </button>
        </>
      )}
    </div>
  );
}
