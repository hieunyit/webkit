import { describe, expect, it, vi } from 'vitest';
import {
  b64urlToBuffer,
  bufferToB64url,
  decodeCreationOptions,
  decodeRequestOptions,
  getAssertion,
  serializeAssertion,
  serializeAttestation,
} from './webauthn';

const bytes = (b: ArrayBuffer) => [...new Uint8Array(b)];
const buf = (...n: number[]) => new Uint8Array(n).buffer;

describe('webauthn helper', () => {
  it('base64url round-trip, không đệm, dùng -_', () => {
    const raw = buf(251, 255, 254, 0, 1);
    const s = bufferToB64url(raw);
    expect(s).toBe('-__-AAE');
    expect(bytes(b64urlToBuffer(s))).toEqual([251, 255, 254, 0, 1]);
  });

  it('decodeRequestOptions: challenge và allowCredentials[].id thành ArrayBuffer, gỡ {publicKey}', () => {
    const o = decodeRequestOptions({
      publicKey: { challenge: 'AQID', timeout: 5, allowCredentials: [{ id: 'BAUG', type: 'public-key' }] },
    });
    expect(bytes(o.challenge as ArrayBuffer)).toEqual([1, 2, 3]);
    expect(bytes(o.allowCredentials![0]!.id as ArrayBuffer)).toEqual([4, 5, 6]);
    expect(o.timeout).toBe(5);
  });

  it('decodeCreationOptions: challenge, user.id, excludeCredentials', () => {
    const o = decodeCreationOptions({
      publicKey: {
        challenge: 'AQID',
        rp: { name: 'x' },
        user: { id: 'BAUG', name: 'a@b', displayName: 'A' },
        excludeCredentials: [{ id: 'BwgJ', type: 'public-key' }],
      },
    });
    expect(bytes(o.challenge as ArrayBuffer)).toEqual([1, 2, 3]);
    expect(bytes(o.user.id as ArrayBuffer)).toEqual([4, 5, 6]);
    expect(o.user.name).toBe('a@b');
    expect(bytes(o.excludeCredentials![0]!.id as ArrayBuffer)).toEqual([7, 8, 9]);
  });

  it('serializeAssertion dùng base64url cho rawId, clientDataJSON, authenticatorData, signature, userHandle', () => {
    const cred = {
      id: 'AQID',
      type: 'public-key',
      rawId: buf(1, 2, 3),
      authenticatorAttachment: 'platform',
      getClientExtensionResults: () => ({}),
      response: { clientDataJSON: buf(4), authenticatorData: buf(5), signature: buf(6), userHandle: buf(7) },
    } as unknown as PublicKeyCredential;
    const j = serializeAssertion(cred) as any;
    expect(j.rawId).toBe('AQID');
    expect(j.response).toEqual({ clientDataJSON: 'BA', authenticatorData: 'BQ', signature: 'Bg', userHandle: 'Bw' });
    expect(JSON.parse(JSON.stringify(j)).type).toBe('public-key');
  });

  it('serializeAttestation có attestationObject', () => {
    const cred = {
      id: 'AQID',
      type: 'public-key',
      rawId: buf(1, 2, 3),
      getClientExtensionResults: () => ({}),
      response: { clientDataJSON: buf(4), attestationObject: buf(9), getTransports: () => ['internal'] },
    } as unknown as PublicKeyCredential;
    const j = serializeAttestation(cred) as any;
    expect(j.response.attestationObject).toBe('CQ');
    expect(j.response.transports).toEqual(['internal']);
  });

  it('getAssertion gọi navigator.credentials.get với options đã decode', async () => {
    const get = vi.fn().mockResolvedValue({
      id: 'x', type: 'public-key', rawId: buf(1), getClientExtensionResults: () => ({}),
      response: { clientDataJSON: buf(1), authenticatorData: buf(1), signature: buf(1), userHandle: null },
    });
    vi.stubGlobal('navigator', { credentials: { get } });
    const out = (await getAssertion({ publicKey: { challenge: 'AQID' } })) as any;
    expect(get.mock.calls[0]![0].publicKey.challenge).toBeInstanceOf(ArrayBuffer);
    expect(out.response.userHandle).toBeUndefined();
    vi.unstubAllGlobals();
  });
});
