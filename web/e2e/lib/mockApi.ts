import type { BrowserContext } from '@playwright/test';
import { totp } from './totp';

export const TOTP_SECRET_HEX = '3132333435363738393031323334353637383930';
const iso = (m: number) => new Date(Date.now() - m * 60000).toISOString();

export const USERS = [
  ['Nguyễn Minh Anh', 'minh.anh@fci.vn', 'active'],
  ['Trần Quốc Bảo', 'bao.tran@fci.vn', 'active'],
  ['Lê Thu Hà', 'ha.le@fci.vn', 'invited'],
  ['Phạm Gia Huy', 'huy.pham@fci.vn', 'locked'],
  ['Võ Ngọc Lan', 'lan.vo@fci.vn', 'active'],
].map(([name, email, status], i) => ({
  id: `usr_${i + 1}`, name, email, status, created_at: iso(100000), version: 1, locale: 'vi', timezone: 'Asia/Ho_Chi_Minh',
}));

const problem = (status: number, code: string, title: string) =>
  JSON.stringify({ type: 'about:blank', title, status, code });

export interface MockState {
  authed: 'none' | 'mfa' | 'active';
  perms: string[];
  /** Mọi GET /users đã nhận (để kiểm lọc truyền xuống API). */
  userQueries: string[];
  /** Nền lưu ở máy chủ: app áp tuỳ chọn này đè lên localStorage sau khi tải. */
  theme: 'light' | 'dark';
}

/** API giả có trạng thái phiên: POST /auth/sessions -> mfa_required -> verifyMfa(TOTP đúng) -> active. */
export async function mockApi(ctx: BrowserContext, opts: { perms?: string[]; preAuthed?: boolean } = {}): Promise<MockState> {
  const st: MockState = { authed: opts.preAuthed ? 'active' : 'none', perms: opts.perms ?? ['*'], userQueries: [], theme: 'light' };
  const me = { ...USERS[0]!, id: 'usr_me' };
  const session = (status: string) => ({ id: 'ses_1', status, csrf_token: 'csrf', is_current: true, created_at: iso(5), idle_expires_at: iso(-60), expires_at: iso(-600), mfa_types: ['totp'] });
  const json = (body: unknown, status = 200) => ({ status, contentType: status >= 400 ? 'application/problem+json' : 'application/json', body: typeof body === 'string' ? body : JSON.stringify(body) });

  await ctx.route('**/api/v1/**', async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const p = url.pathname.replace(/^\/api\/v1/, '');
    const m = req.method();
    if (p === '/meta') return route.fulfill(json({ version: '1.0.0', deploy_env: 'staging', locales: ['vi', 'en'], default_locale: 'vi', features: {} }));
    if (p === '/auth/sessions' && m === 'POST') {
      const b = req.postDataJSON() as { email?: string; password?: string };
      if (b.password !== 'correct-horse-battery') return route.fulfill(json(problem(401, 'invalid_credentials', 'Invalid email, password or code'), 401));
      st.authed = 'mfa';
      return route.fulfill(json(session('pending_mfa'), 201));
    }
    if (p === '/auth/sessions/current:verifyMfa' && m === 'POST') {
      const b = req.postDataJSON() as { code?: string };
      // Như server thật (auth/totp.go, Skew: 1): nhận mã của bước 30 s liền trước/sau, để gõ đúng lúc sang bước mới không hỏng.
      const valid = [-1, 0, 1].map((step) => totp(TOTP_SECRET_HEX, Date.now() + step * 30_000));
      if (st.authed !== 'mfa' || !valid.includes(b.code ?? '')) return route.fulfill(json(problem(401, 'invalid_credentials', 'Invalid email, password or code'), 401));
      st.authed = 'active';
      return route.fulfill(json(session('active')));
    }
    if (p === '/auth/sessions/current' && m === 'GET') {
      if (st.authed === 'none') return route.fulfill(json(problem(401, 'unauthenticated', 'Unauthorized'), 401));
      return route.fulfill(json(session(st.authed === 'mfa' ? 'pending_mfa' : 'active')));
    }
    if (st.authed !== 'active') return route.fulfill(json(problem(401, 'unauthenticated', 'Unauthorized'), 401));
    if (p === '/me') return route.fulfill(json(me));
    if (p === '/me/preferences') return route.fulfill(json({ theme: st.theme, density: 'comfortable', locale: 'vi' }));
    // One customer-scoped role, so the inventory customer switcher has something to offer.
    if (p === '/me/permissions')
      return route.fulfill(
        json({
          permissions: st.perms,
          sources: [{ permissions: ['resource:read'], scope: { module: 'inventory', type: 'customer', id: '01900000-0000-7000-8000-0000000c0001', name: 'ACME Corp' } }],
        }),
      );
    if (p === '/me/notifications:count') return route.fulfill(json({ unread_count: 0 }));
    if (p === '/search' && m === 'GET') {
      // O4: Ctrl+K. q = "loi" → 500 để kiểm trạng thái lỗi.
      const q = (url.searchParams.get('q') ?? '').toLowerCase();
      if (q === 'loi') return route.fulfill(json(problem(500, 'internal', 'Boom'), 500));
      const items = USERS.filter((u) => `${u.name} ${u.email}`.toLowerCase().includes(q)).map((u) => ({
        id: u.id, module: 'core', title: u.name, subtitle: u.email, link_path: `/admin/iam?user=${u.id}`,
      }));
      return route.fulfill(json({ items }));
    }
    if (p === '/privacy-notice') return route.fulfill(json({ version: 1, content: 'x', published_at: iso(1000) }));
    if (p === '/users' && m === 'GET') {
      st.userQueries.push(url.search);
      const q = (url.searchParams.get('q') ?? '').toLowerCase();
      const status = url.searchParams.get('status');
      let items = USERS.filter((u) => (!q || `${u.name} ${u.email}`.toLowerCase().includes(q)) && (!status || u.status === status));
      if (url.searchParams.get('order_by') === '-name') items = [...items].reverse();
      return route.fulfill(json({ items, total_size: items.length }));
    }
    if (p === '/sso-providers') return route.fulfill(json({ items: [{ id: 'google', name: 'Google Workspace', issuer: 'https://accounts.google.com', status: 'ok' }] }));
    if (p === '/sso-group-mappings') return route.fulfill(json({ items: [{ id: 'm1', provider_id: 'google', idp_group: 'eng@fci.vn', group_id: 'g1', group_name: 'Kế toán', version: 1 }] }));
    if (p === '/scim-tokens') return route.fulfill(json({ items: [{ id: 't1', name: 'Entra đồng bộ', prefix: 'scim_a81f', expires_at: iso(-200000), created_at: iso(20000) }] }));
    const um = /^\/users\/(usr_\d+)$/.exec(p);
    if (um) return route.fulfill({ ...json(USERS.find((u) => u.id === um[1]) ?? {}), headers: { etag: '"1"' } });
    return route.fulfill(json({ items: [] }));
  });
  return st;
}
