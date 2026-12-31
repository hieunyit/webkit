import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { mkdtemp, readFile, writeFile } from 'node:fs/promises';
import { arch, cpus, loadavg, platform, release, tmpdir } from 'node:os';
import { join } from 'node:path';
import { chromium } from '@playwright/test';
import { buildFixture, demoRoot, extraChunk, syntheticPlugins } from '../apps/demo/startup-fixture/build.mjs';
import { serveFixture } from '../apps/demo/startup-fixture/serve.mjs';

const repetitions = 5;
const cases = [
  { name: '0', ids: [] },
  { name: '1', ids: ['inventory'] },
  { name: '1-extra', ids: ['inventory'], extra: true },
  { name: '5', ids: ['inventory', ...syntheticPlugins] },
];
const cpuThrottle = { rate: 4 };
const network = {
  urlPattern: '',
  latency: 20,
  downloadThroughput: 5_000_000 / 8,
  uploadThroughput: 5_000_000 / 8,
};
const tracePath = (name) => join(outputDir, `${name}.zip`);

async function measure(page, url) {
  const navigation = await page.goto(url, { waitUntil: 'domcontentloaded' });
  assert.equal(navigation.status(), 200);
  await page.waitForFunction(() => performance.getEntriesByName('mounted', 'mark').length === 1);
  return page.evaluate(() => {
    const [mount] = performance.getEntriesByName('mount', 'mark');
    const resources = performance.getEntriesByType('resource')
      .filter((entry) => entry.responseEnd <= mount.startTime &&
        new URL(entry.name).origin === location.origin &&
        new URL(entry.name).pathname.endsWith('.js'))
      .map(({ name, startTime, responseEnd, transferSize, encodedBodySize }) => ({
        file: new URL(name).pathname, startTime, responseEnd, transferSize, encodedBodySize,
      }));
    return {
      mountMs: mount.startTime,
      pluginIds: mount.detail,
      extraPayloadLength: performance.getEntriesByName('extra-loaded', 'mark')[0]?.detail,
      transferSize: resources.reduce((sum, resource) => sum + resource.transferSize, 0),
      encodedBodySize: resources.reduce((sum, resource) => sum + resource.encodedBodySize, 0),
      resources,
    };
  });
}

async function measurePair(browser, origin, scenario, run) {
  const context = await browser.newContext();
  const trace = tracePath(`${scenario.name}-${run}`);
  await context.tracing.start({ snapshots: true });
  try {
    const page = await context.newPage();
    const cdp = await context.newCDPSession(page);
    await cdp.send('Emulation.setCPUThrottlingRate', cpuThrottle);
    await cdp.send('Network.emulateNetworkConditionsByRule', {
      offline: false, matchedNetworkConditions: [network],
    });
    const url = `${origin}/?plugins=${scenario.ids.length}${scenario.extra ? '&extra' : ''}`;
    await context.tracing.group('Cold visit');
    const cold = await measure(page, url);
    await context.tracing.groupEnd();
    await page.goto('about:blank');
    await context.tracing.group('Hot visit');
    const hot = await measure(page, url);
    await context.tracing.groupEnd();

    for (const sample of [cold, hot]) {
      assert.deepEqual(sample.pluginIds, scenario.ids);
      assert.equal(sample.extraPayloadLength, scenario.extra ? 32768 : undefined);
      assert.ok(sample.encodedBodySize > 0, 'JS encoded body sizes must be reported');
    }
    assert.ok(cold.resources.every((entry) => entry.transferSize > 0), 'Cold JS must use the network');
    assert.equal(hot.transferSize, 0, 'Hot JS must come from the browser cache');

    return [
      { name: scenario.name, cache: 'cold', run, trace, ...cold },
      { name: scenario.name, cache: 'hot', run, trace, ...hot },
    ];
  } finally {
    await context.tracing.stop({ path: trace });
    await context.close();
  }
}

async function verifyLoader(browser, origin, inventoryFile, rejectedFile) {
  const context = await browser.newContext();
  const trace = tracePath('loader');
  await context.tracing.start({ snapshots: true });
  const held = Promise.withResolvers();
  try {
    const page = await context.newPage();
    const errors = [];
    page.on('console', (message) => {
      if (message.type() === 'error' && message.text().includes('plugin chunk failed to load')) {
        errors.push(message.text());
      }
    });
    let inventoryHeld = false;
    await page.route(`**/${inventoryFile}`, async (route) => {
      inventoryHeld = true;
      await held.promise;
      await route.continue();
    });
    await page.route(`**/${rejectedFile}`, (route) => route.abort());
    await page.goto(`${origin}/?plugins=5`, { waitUntil: 'domcontentloaded' });
    await page.waitForFunction(() => performance.getEntriesByName('plugin-loaded', 'mark').length === 3);
    assert.ok(inventoryHeld, 'The Inventory request must still be held');
    assert.equal(await page.evaluate(() => performance.getEntriesByName('mount', 'mark').length), 0);
    held.resolve();

    const result = await page.waitForFunction(() => {
      if (!performance.getEntriesByName('mounted', 'mark').length) return;
      return {
        resolved: performance.getEntriesByName('plugin-loaded', 'mark').map((mark) => mark.detail),
        mounted: performance.getEntriesByName('mount', 'mark')[0].detail,
      };
    });
    const { resolved, mounted } = await result.jsonValue();
    assert.equal(resolved.at(-1), 'inventory');
    assert.deepEqual(mounted, ['inventory', 'startup-two', 'startup-four', 'startup-five']);
    assert.equal(errors.length, 1);
    return { resolved, mounted, errors, trace };
  } finally {
    held.resolve();
    await context.tracing.stop({ path: trace });
    await context.close();
  }
}

function summarize(samples) {
  return cases.flatMap(({ name }) => ['cold', 'hot'].map((cache) => {
    const group = samples.filter((sample) => sample.name === name && sample.cache === cache);
    const stats = (field) => {
      const values = group.map((sample) => sample[field]).sort((a, b) => a - b);
      return { median: values[Math.floor(values.length / 2)], min: values[0], max: values.at(-1) };
    };
    return {
      name, cache, n: group.length,
      mountMs: stats('mountMs'),
      transferSize: stats('transferSize'),
      encodedBodySize: stats('encodedBodySize'),
    };
  }));
}

const outputDir = await mkdtemp(join(tmpdir(), 'webkit-startup-perf-'));
console.log('Startup performance artifacts', outputDir);
const revision = execFileSync('git', ['rev-parse', 'HEAD'], {
  cwd: demoRoot, encoding: 'utf8',
}).trim();
const worktreeDirty = Boolean(execFileSync('git', ['status', '--porcelain'], {
  cwd: demoRoot, encoding: 'utf8',
}).trim());
process.chdir(demoRoot);
const dist = join(outputDir, 'dist');
await buildFixture(dist);
const html = await readFile(join(dist, 'index.html'), 'utf8');
const manifest = JSON.parse(await readFile(join(dist, '.vite/manifest.json'), 'utf8'));
const entryFile = (name) => {
  const entry = Object.values(manifest).find((chunk) =>
    chunk.isDynamicEntry && (chunk.name === name || chunk.src?.endsWith(`:${name}`)));
  assert.ok(entry, `Expected a dynamic chunk for ${name}`);
  return entry.file;
};
const extraFile = entryFile(extraChunk);
assert.ok(!html.includes(extraFile), 'The comparison chunk must be absent from HTML');
const inventory = Object.values(manifest).find((chunk) =>
  chunk.isDynamicEntry && chunk.src?.endsWith('/inventory/frontend/index.ts'));
assert.ok(inventory, 'Expected a dynamic Inventory entry');

const server = await serveFixture(dist);
const samples = [];
let browser;
try {
  browser = await chromium.launch();
  const environment = {
    revision, worktreeDirty, node: process.version, chromium: browser.version(),
    platform: platform(), kernel: release(), arch: arch(), cpu: cpus()[0]?.model, cores: cpus().length,
    cpuThrottle, network, loadAverageBefore: loadavg(),
  };
  for (let run = 1; run <= repetitions; run++) {
    const orderedCases = run % 2 ? cases : cases.slice().reverse();
    for (const scenario of orderedCases) {
      samples.push(...await measurePair(browser, server.origin, scenario, run));
    }
  }

  const control = [];
  for (let run = 1; run <= repetitions; run++) {
    const base = samples.find((sample) => sample.name === '1' && sample.cache === 'cold' && sample.run === run);
    const extra = samples.find((sample) => sample.name === '1-extra' && sample.cache === 'cold' && sample.run === run);
    const comparisonChunk = extra.resources.find((resource) => resource.file === `/${extraFile}`);
    assert.ok(comparisonChunk, 'Expected the comparison chunk to finish before mount');
    assert.ok(!base.resources.some((resource) => resource.file === `/${extraFile}`));
    const transferSizeIncrease = extra.transferSize - base.transferSize;
    const encodedBodySizeIncrease = extra.encodedBodySize - base.encodedBodySize;
    // Other requests can finish on either side of mount. Record the extra chunk
    // separately from the observed difference in pre-mount totals.
    assert.ok(transferSizeIncrease > 0, 'The extra chunk must increase cold transfer size');
    assert.ok(encodedBodySizeIncrease > 0, 'The extra chunk must increase cold encoded body size');
    control.push({ run, comparisonChunk, transferSizeIncrease, encodedBodySizeIncrease });
  }

  const loader = await verifyLoader(browser, server.origin, inventory.file, entryFile('startup-three'));
  const summary = summarize(samples);
  environment.loadAverageAfter = loadavg();
  const report = join(outputDir, 'report.json');
  await writeFile(report, JSON.stringify({ environment, samples, summary, control, loader }, null, 2) + '\n');
  const format = ({ median, min, max }) => `${median.toFixed(1)} (${min.toFixed(1)}–${max.toFixed(1)})`;
  console.table(summary.map((row) => ({
    plugins: row.name, cache: row.cache, n: row.n,
    'Mount (ms)': format(row.mountMs),
    'Transfer (B)': format(row.transferSize),
    'Encoded body (B)': format(row.encodedBodySize),
  })));
  console.log('Raw measurements, comparison chunk, and loader results', report);
} finally {
  await browser?.close();
  await server.close();
}
