import '@testing-library/jest-dom/vitest';
import { cleanup, configure } from '@testing-library/react';
import { afterEach } from 'vitest';

// Trang lazy-load + Radix chậm khi chạy song song nhiều file: nới thời gian chờ để không flaky.
// TST-08: coverage instrumentation slows lazy imports further; a passing test never waits this long.
configure({ asyncUtilTimeout: 15000 });

if (typeof window !== 'undefined') {
  window.scrollTo = () => {};
  // jsdom has no canvas and prints "Not implemented" on every call. null is what a browser returns for an
  // unsupported context, so callers take their fallback path.
  window.HTMLCanvasElement.prototype.getContext = () => null;
  // Radix UI cần các API này, jsdom không có.
  const proto = window.HTMLElement.prototype as unknown as Record<string, unknown>;
  proto.hasPointerCapture ??= () => false;
  proto.setPointerCapture ??= () => undefined;
  proto.releasePointerCapture ??= () => undefined;
  proto.scrollIntoView ??= () => undefined;
  window.ResizeObserver ??= class {
    observe() {}
    unobserve() {}
    disconnect() {}
  };
}

afterEach(() => {
  cleanup();
});
