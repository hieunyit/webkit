/**
 * Helper WebAuthn dùng chung cho đăng nhập (get) và đăng ký (create) passkey.
 * Server (go-webauthn) gửi/nhận JSON với mọi trường nhị phân ở dạng base64url (không đệm).
 */

export function b64urlToBuffer(s: string): ArrayBuffer {
  const b64 = s.replace(/-/g, '+').replace(/_/g, '/');
  const bin = atob(b64 + '='.repeat((4 - (b64.length % 4)) % 4));
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out.buffer;
}

export function bufferToB64url(buf: ArrayBuffer | ArrayBufferView): string {
  const bytes =
    buf instanceof ArrayBuffer ? new Uint8Array(buf) : new Uint8Array(buf.buffer, buf.byteOffset, buf.byteLength);
  let bin = '';
  for (const b of bytes) bin += String.fromCharCode(b);
  return btoa(bin).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}

type Json = Record<string, unknown>;
interface DescriptorJson {
  id: string;
  type?: string;
  transports?: string[];
}

function unwrap(o: unknown): Json {
  const j = (o ?? {}) as Json;
  return (j.publicKey as Json | undefined) ?? j; // server trả {publicKey: {...}}
}

function descriptors(list: unknown): PublicKeyCredentialDescriptor[] | undefined {
  if (!Array.isArray(list)) return undefined;
  return (list as DescriptorJson[]).map((d) => ({
    ...d,
    type: (d.type ?? 'public-key') as PublicKeyCredentialType,
    id: b64urlToBuffer(d.id),
    transports: d.transports as AuthenticatorTransport[] | undefined,
  }));
}

/** JSON của server -> PublicKeyCredentialRequestOptions (challenge, allowCredentials[].id thành ArrayBuffer). */
export function decodeRequestOptions(o: unknown): PublicKeyCredentialRequestOptions {
  const j = unwrap(o);
  return {
    ...(j as unknown as PublicKeyCredentialRequestOptions),
    challenge: b64urlToBuffer(String(j.challenge)),
    allowCredentials: descriptors(j.allowCredentials),
  };
}

/** JSON của server -> PublicKeyCredentialCreationOptions (challenge, user.id, excludeCredentials[].id thành ArrayBuffer). */
export function decodeCreationOptions(o: unknown): PublicKeyCredentialCreationOptions {
  const j = unwrap(o);
  const user = j.user as Json & { id: string };
  return {
    ...(j as unknown as PublicKeyCredentialCreationOptions),
    challenge: b64urlToBuffer(String(j.challenge)),
    user: { ...(user as unknown as PublicKeyCredentialUserEntity), id: b64urlToBuffer(user.id) },
    excludeCredentials: descriptors(j.excludeCredentials),
  };
}

function base(cred: PublicKeyCredential) {
  return {
    id: cred.id,
    rawId: bufferToB64url(cred.rawId),
    type: cred.type,
    authenticatorAttachment: cred.authenticatorAttachment ?? undefined,
    clientExtensionResults: cred.getClientExtensionResults?.() ?? {},
  };
}

/** PublicKeyCredential (get) -> JSON chuẩn cho `webauthn_assertion`. */
export function serializeAssertion(cred: PublicKeyCredential): Record<string, unknown> {
  const r = cred.response as AuthenticatorAssertionResponse;
  return {
    ...base(cred),
    response: {
      clientDataJSON: bufferToB64url(r.clientDataJSON),
      authenticatorData: bufferToB64url(r.authenticatorData),
      signature: bufferToB64url(r.signature),
      userHandle: r.userHandle ? bufferToB64url(r.userHandle) : undefined,
    },
  };
}

/** PublicKeyCredential (create) -> JSON chuẩn cho `attestation`. */
export function serializeAttestation(cred: PublicKeyCredential): Record<string, unknown> {
  const r = cred.response as AuthenticatorAttestationResponse;
  return {
    ...base(cred),
    response: {
      clientDataJSON: bufferToB64url(r.clientDataJSON),
      attestationObject: bufferToB64url(r.attestationObject),
      transports: r.getTransports?.() ?? [],
    },
  };
}

export async function getAssertion(optionsJson: unknown): Promise<Record<string, unknown>> {
  const cred = (await navigator.credentials.get({ publicKey: decodeRequestOptions(optionsJson) })) as PublicKeyCredential | null;
  if (!cred) throw new Error('webauthn: no credential');
  return serializeAssertion(cred);
}

export async function createAttestation(optionsJson: unknown): Promise<Record<string, unknown>> {
  const cred = (await navigator.credentials.create({ publicKey: decodeCreationOptions(optionsJson) })) as PublicKeyCredential | null;
  if (!cred) throw new Error('webauthn: no credential');
  return serializeAttestation(cred);
}
