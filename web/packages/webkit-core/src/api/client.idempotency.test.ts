import { afterEach, describe, expect, it, vi } from 'vitest';
import { generateIdempotencyKey } from './client';

const UUID_V4 = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/;

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe('generateIdempotencyKey', () => {
  it('uses crypto.randomUUID when it is available', () => {
    const randomUUID = vi.fn(() => '11111111-2222-4333-8444-555555555555');
    const getRandomValues = vi.fn();
    vi.stubGlobal('crypto', { randomUUID, getRandomValues });
    const random = vi.spyOn(Math, 'random');

    expect(generateIdempotencyKey()).toBe('11111111-2222-4333-8444-555555555555');
    expect(randomUUID).toHaveBeenCalledTimes(1);
    expect(getRandomValues).not.toHaveBeenCalled();
    expect(random).not.toHaveBeenCalled();
  });

  it('builds an RFC 4122 v4 UUID from getRandomValues when randomUUID is absent', () => {
    vi.stubGlobal('crypto', { getRandomValues: (a: Uint8Array) => a.fill(0x00) });
    const random = vi.spyOn(Math, 'random');

    const key = generateIdempotencyKey();
    expect(key).toMatch(UUID_V4);
    expect(key).toBe('00000000-0000-4000-8000-000000000000');
    expect(random).not.toHaveBeenCalled();
  });

  it('sets the version and variant bits when every byte is 0xff', () => {
    vi.stubGlobal('crypto', { getRandomValues: (a: Uint8Array) => a.fill(0xff) });
    const random = vi.spyOn(Math, 'random');

    const key = generateIdempotencyKey();
    expect(key).toMatch(UUID_V4);
    expect(key).toBe('ffffffff-ffff-4fff-bfff-ffffffffffff');
    expect(random).not.toHaveBeenCalled();
  });

  it('returns a v4-formatted key from the real getRandomValues', () => {
    const real = globalThis.crypto;
    vi.stubGlobal('crypto', { getRandomValues: <T extends ArrayBufferView>(a: T) => real.getRandomValues(a) });

    for (let i = 0; i < 20; i++) {
      expect(generateIdempotencyKey()).toMatch(UUID_V4);
    }
  });

  it('throws a clear error instead of falling back to Math.random when no secure source exists', () => {
    vi.stubGlobal('crypto', {});
    const random = vi.spyOn(Math, 'random');

    expect(() => generateIdempotencyKey()).toThrow(/no secure random source/);
    expect(random).not.toHaveBeenCalled();
  });

  it('throws when the crypto global is missing entirely', () => {
    vi.stubGlobal('crypto', undefined);
    const random = vi.spyOn(Math, 'random');

    expect(() => generateIdempotencyKey()).toThrow(/no secure random source/);
    expect(random).not.toHaveBeenCalled();
  });
});
