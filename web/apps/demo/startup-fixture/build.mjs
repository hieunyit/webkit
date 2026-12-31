import { createHash } from 'node:crypto';
import { resolve } from 'node:path';
import { build } from 'vite';

const fixtureRoot = import.meta.dirname;
export const demoRoot = resolve(fixtureRoot, '..');

export const syntheticPlugins = ['startup-two', 'startup-three', 'startup-four', 'startup-five'];
export const extraChunk = 'startup-extra';

export async function buildFixture(outDir) {
  const pluginPrefix = '\0virtual:';
  const fixtureModules = new Set([...syntheticPlugins, extraChunk]);
  const payload = Array.from({ length: 512 }, (_, i) =>
    createHash('sha256').update(String(i)).digest('hex'),
  ).join('');

  await build({
    configFile: resolve(demoRoot, 'vite.config.ts'),
    root: fixtureRoot,
    logLevel: 'warn',
    publicDir: resolve(demoRoot, 'public'),
    css: { postcss: demoRoot },
    plugins: [
      {
        name: 'startup-fixture',
        resolveId(id) {
          return id.startsWith('virtual:') && fixtureModules.has(id.slice('virtual:'.length))
            ? '\0' + id
            : undefined;
        },
        load(id) {
          if (!id.startsWith(pluginPrefix)) return;
          const name = id.slice(pluginPrefix.length);
          if (!fixtureModules.has(name)) return;
          if (name === extraChunk) return `export default ${JSON.stringify(payload)};`;
          return `import { defineModule } from '@hieunyit/webkit-core';
                  export default defineModule({ id: ${JSON.stringify(name)} });`;
        },
      },
    ],
    build: { outDir, manifest: true, emptyOutDir: true },
  });
}
