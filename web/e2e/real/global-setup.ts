// Kích hoạt quản trị viên đầu tiên đúng luồng thật: lời mời (create-admin) -> đặt mật khẩu -> đăng ký TOTP -> xác nhận mã.
// Secret TOTP do server sinh (enrollMfa) và được lưu vào real/.state.json để test sinh mã hợp lệ.
import { writeFileSync } from 'node:fs';
import { totpBase32 } from '../lib/totp';

export const STATE_FILE = new URL('./.state.json', import.meta.url).pathname;
export interface RealState { email: string; password: string; totpSecret: string }

export default async function globalSetup(): Promise<void> {
  const origin = process.env.E2E_ORIGIN ?? `https://localhost:${process.env.E2E_PORT ?? 4174}`; // giá trị header Origin (khớp app.base_url)
  const api = process.env.E2E_API ?? 'http://127.0.0.1:28380'; // gọi thẳng binary Go, tránh TLS tự ký của máy chủ E2E
  const email = process.env.E2E_ADMIN_EMAIL ?? 'e2e-admin@example.test';
  const password = process.env.E2E_ADMIN_PASSWORD ?? 'E2e-Passw0rd-12345';
  const invite = process.env.E2E_INVITE_URL ?? '';
  const token = invite.split('/').pop();
  if (!token) throw new Error('E2E_INVITE_URL (output của `server create-admin`) chưa được đặt; chạy qua e2e/real/run.sh');

  let cookie = '';
  let csrf = '';
  const call = async (path: string, body: unknown) => {
    const res = await fetch(`${api}/api/v1${path}`, {
      method: 'POST',
      headers: { 'content-type': 'application/json', origin, ...(cookie ? { cookie } : {}), ...(csrf ? { 'csrf-token': csrf } : {}) },
      body: JSON.stringify(body),
    });
    const text = await res.text();
    if (!res.ok) throw new Error(`${path} -> ${res.status} ${text}`);
    const set = res.headers.getSetCookie().map((c) => c.split(';')[0]!).join('; ');
    if (set) cookie = set;
    const json = JSON.parse(text) as Record<string, unknown>;
    if (typeof json.csrf_token === 'string') csrf = json.csrf_token;
    return json;
  };

  await call('/auth/invitation-acceptances', { token, password, name: 'E2E Admin' });
  const enr = (await call('/auth/sessions/current:enrollMfa', {})) as { secret: string };
  await call('/auth/sessions/current:confirmMfa', { code: totpBase32(enr.secret) });
  writeFileSync(STATE_FILE, JSON.stringify({ email, password, totpSecret: enr.secret } satisfies RealState));
}
