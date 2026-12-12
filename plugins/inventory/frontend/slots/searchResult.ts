import { createElement, lazy, Suspense } from 'react';
import type { SearchResultRenderProps } from '@hieunyit/webkit-core';

const Item = lazy(() => import('./ResourceSearchItem'));

// Ctrl+K renderer of inventory hits. The row is a lazy chunk behind its own Suspense boundary (fallback: nothing for
// the first paint), so neither the search modal nor the initial bundle waits for it.
export function ResourceSearchResult(props: SearchResultRenderProps) {
  return createElement(Suspense, { fallback: null }, createElement(Item, props));
}
