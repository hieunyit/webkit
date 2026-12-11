import { createHmac } from 'node:crypto';

/** RFC 6238 (SHA-1, 30 s, 6 chữ số) — fixture đăng nhập kèm TOTP. */
export function totp(secretHex: string, at = Date.now()): string {
  const counter = Buffer.alloc(8);
  counter.writeBigUInt64BE(BigInt(Math.floor(at / 1000 / 30)));
  const h = createHmac('sha1', Buffer.from(secretHex, 'hex')).update(counter).digest();
  const o = h[h.length - 1]! & 0xf;
  const n = ((h[o]! & 0x7f) << 24) | (h[o + 1]! << 16) | (h[o + 2]! << 8) | h[o + 3]!;
  return String(n % 1_000_000).padStart(6, '0');
}

/** TOTP từ secret base32 (dạng server trả ở enrollMfa); `offsetSteps` để lấy mã của bước kế tiếp/trước. */
export function totpBase32(secretB32: string, at = Date.now(), offsetSteps = 0): string {
  const alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567';
  let bits = '';
  for (const ch of secretB32.replace(/=+$/, '').toUpperCase()) bits += alphabet.indexOf(ch).toString(2).padStart(5, '0');
  let hex = '';
  for (let i = 0; i + 8 <= bits.length; i += 8) hex += parseInt(bits.slice(i, i + 8), 2).toString(16).padStart(2, '0');
  return totp(hex, at + offsetSteps * 30_000);
}
