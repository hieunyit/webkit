import React, { lazy, Suspense, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { LazyComponentLoader } from '../modules/types';
import { PluginScope } from './PluginScope';

/** Props của khung báo lỗi khi một plugin/module ném lỗi lúc render (route, slot, widget). */
export interface PluginCrashInfo {
  pluginId: string;
  /** request id của lỗi API (ApiError.requestId), nếu có. */
  requestId?: string;
  retry: () => void;
}

export interface PluginErrorBoundaryProps {
  pluginId: string;
  /** Component vẽ thay thế khi lỗi; mặc định PluginCrashNotice (khung nhỏ trong trang). */
  fallback?: React.ComponentType<PluginCrashInfo>;
  /** Gọi khi bấm "Thử lại", trước khi render lại con (vd. tạo lại lazy component). */
  onRetry?: () => void;
  /** Báo lỗi ra ngoài (vd. POST /client-errors). */
  onError?: (error: unknown, pluginId: string) => void;
  children: React.ReactNode;
}

/**
 * 1.9.5: ranh giới lỗi riêng cho MỖI route/slot/widget của plugin. Plugin ném lỗi chỉ hiện "Plugin X gặp lỗi"
 * (kèm request id và nút thử lại) tại chỗ của nó; phần còn lại của ứng dụng vẫn chạy, không trắng trang.
 */
export class PluginErrorBoundary extends React.Component<PluginErrorBoundaryProps, { failed?: boolean; error?: unknown }> {
  state: { failed?: boolean; error?: unknown } = {};

  static getDerivedStateFromError(error: unknown) {
    return { failed: true, error };
  }

  componentDidCatch(error: unknown) {
    this.props.onError?.(error, this.props.pluginId);
  }

  render() {
    const { pluginId, fallback: Fallback = PluginCrashNotice, onRetry, children } = this.props;
    if (!this.state.failed) return children;
    return (
      <Fallback
        pluginId={pluginId}
        requestId={(this.state.error as { requestId?: string } | undefined)?.requestId}
        retry={() => {
          onRetry?.();
          this.setState({ failed: false });
        }}
      />
    );
  }
}

/** Khung báo lỗi gọn của plugin (slot/widget). Không phụ thuộc webkit-ui để dùng được trong core. */
export function PluginCrashNotice({ pluginId, requestId, retry }: PluginCrashInfo) {
  const { t } = useTranslation('core');
  return (
    <div role="alert" data-testid="wk-plugin-crash" className="rounded-[var(--wk-r-2)] border border-[var(--wk-border)] p-3">
      <b className="text-[var(--wk-danger)]">{t('errors.pluginCrashed', { plugin: pluginId })}</b> {requestId && <code>{requestId}</code>}{' '}
      <button type="button" onClick={retry} className="text-[var(--wk-primary)] underline">
        {t('app.retry')}
      </button>
    </div>
  );
}

/**
 * Component nạp lười của plugin, bọc PluginErrorBoundary + Suspense. "Thử lại" tạo lazy MỚI (attempt), nên cả lỗi
 * tải chunk (React.lazy nhớ promise bị reject) cũng thử lại được.
 */
export function PluginSurface({
  pluginId,
  loader,
  props,
  fallback = null,
  crash,
  onError,
}: {
  pluginId: string;
  loader: LazyComponentLoader<any>;
  props?: Record<string, unknown>;
  fallback?: React.ReactNode;
  crash?: PluginErrorBoundaryProps['fallback'];
  onError?: PluginErrorBoundaryProps['onError'];
}) {
  const [attempt, setAttempt] = useState(0);
  // eslint-disable-next-line react-hooks/exhaustive-deps -- attempt: a retry needs a new lazy() so the loader runs again
  const Comp = useMemo(() => lazy(loader), [loader, attempt]);
  return (
    <PluginErrorBoundary pluginId={pluginId} fallback={crash} onError={onError} onRetry={() => setAttempt(attempt + 1)}>
      <Suspense fallback={fallback}>
        <PluginScope pluginId={pluginId}>
          <Comp {...props} />
        </PluginScope>
      </Suspense>
    </PluginErrorBoundary>
  );
}
