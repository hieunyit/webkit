import '@testing-library/jest-dom/vitest';
import { cleanup, configure } from '@testing-library/react';
import { afterEach } from 'vitest';

// Trang lazy-load + Radix chậm khi chạy song song nhiều file: nới thời gian chờ để không flaky.
configure({ asyncUtilTimeout: 5000 });

if (typeof window !== 'undefined') {
  window.scrollTo = () => {};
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
