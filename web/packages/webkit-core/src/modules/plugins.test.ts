import { describe, expect, it, vi } from 'vitest';
import { defineModule } from './defineModule';
import { loadPlugins } from './plugins';

describe('loadPlugins (P5: plugins are lazy chunks)', () => {
  it('TestP_5_LoadPluginsKeepsOrderAndSkipsBrokenChunks', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    const a = defineModule({ id: 'a' });
    const b = defineModule({ id: 'b' });
    const loaded = await loadPlugins([
      async () => ({ default: a }),
      async () => {
        throw new Error('chunk 404');
      },
      async () => ({ default: b }),
    ]);
    expect(loaded.map((m) => m.id)).toEqual(['a', 'b']);
    expect(console.error).toHaveBeenCalledOnce();
  });
});
