# Shell startup benchmark

Run from the repository root with web dependencies installed and the Playwright Chromium browser and its system dependencies available.

```bash
npm --prefix web run build:libs
node web/e2e/startup-perf.mjs
```

The runner builds a production fixture with the demo's Vite configuration into a temporary directory. It prints that directory, the result table and the location of `report.json`. Each trace ZIP covers a cold and a hot visit in the same browser context. Open a ZIP with `npx --prefix web playwright show-trace /path/to/trace.zip`. Open `loader.zip` for the separate loader check.

- The fixture uses the real shell, Showcase and Inventory. The five-plugin case adds four minimal synthetic modules to Inventory.
- Each of five rounds starts a fresh browser context for each cold visit. A second navigation in the same context reuses cached JS for the hot visit. The Chromium run uses 4× CPU slowdown and emulated network latency of 20 ms at 5 Mbit/s in both directions.
- Mount time runs from navigation start to the call to `app.mount()`. Byte totals sum same-origin JS that completed by that point. `transferSize` includes the response headers and is zero for a cached response. `encodedBodySize` measures the compressed response body.
- The one-plugin control waits for an additional dynamic JS chunk before mount. Both cases serve the same HTML, and the runner verifies that the extra chunk increases cold bytes in each round.
- The loader check holds Inventory's request until later plugins finish and aborts a different plugin's request. It checks that mount waits for Inventory and receives the successful plugins in registration order.

The table reports sample count, median and range. Treat mount latencies as local measurements under the recorded configuration. Run `npm --prefix web run check:budget` on a current demo build to check the HTML-referenced JS budget separately.
