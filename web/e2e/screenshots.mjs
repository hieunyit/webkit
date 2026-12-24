// Chụp giao diện app (demo build, vite preview) với API mock -> docs/screenshots/app-g2/{light,dark}-*.png (OUT=... để đổi)
// Chạy: xem docs/internal/progress/B4.md. Env: BASE (mặc định http://localhost:4173), ROOT=/repo, PW_ENV=/pw/
import { createRequire } from 'module';
const require = createRequire(process.env.PW_ENV || '/pw/');
const { chromium } = require('playwright-core');
const root = process.env.ROOT || '/repo';
const BASE = process.env.BASE || 'http://localhost:4173';
import fs from 'fs';
// Nhúng Inter/JetBrains Mono (như mockup) để ảnh chụp giống font thật
const fdir = (process.env.PW_ENV || '/pw/') + 'node_modules/';
const b64 = (f) => fs.readFileSync(fdir + f).toString('base64');
const FONT_CSS = ['latin', 'latin-ext', 'vietnamese'].map((r) => `@font-face{font-family:'Inter';font-weight:100 900;src:url(data:font/woff2;base64,${b64(`@fontsource-variable/inter/files/inter-${r}-wght-normal.woff2`)}) format('woff2');unicode-range:${{ latin: 'U+0000-00FF,U+0131,U+0152-0153,U+2000-206F,U+20AC,U+2122', 'latin-ext': 'U+0100-02BA,U+1E00-1EFF', vietnamese: 'U+0102-0103,U+0110-0111,U+0128-0129,U+0168-0169,U+01A0-01A1,U+01AF-01B0,U+0300-0301,U+0303-0304,U+0308-0309,U+0323,U+0329,U+1EA0-1EF9,U+20AB' }[r]}}`).join('\n') + `@font-face{font-family:'JetBrains Mono';font-weight:400;src:url(data:font/woff2;base64,${b64('@fontsource/jetbrains-mono/files/jetbrains-mono-latin-400-normal.woff2')}) format('woff2')}`;
const out = process.env.OUT || `${root}/docs/screenshots/app-g2`;

const now = Date.now();
const iso = (m) => new Date(now - m * 60000).toISOString();
const users = [
  ['Nguyễn Minh Anh', 'minh.anh@fci.vn', 'active', 5],
  ['Trần Quốc Bảo', 'bao.tran@fci.vn', 'active', 90],
  ['Lê Thu Hà', 'ha.le@fci.vn', 'invited', null],
  ['Phạm Gia Huy', 'huy.pham@fci.vn', 'locked', 3000],
  ['Võ Ngọc Lan', 'lan.vo@fci.vn', 'active', 20],
  ['Đặng Hoàng Nam', 'nam.dang@fci.vn', 'disabled', 90000],
].map(([name, email, status, m], i) => ({
  id: `usr_01HZX${i}K3M9`, name, email, status, last_login_at: m ? iso(m) : undefined,
  is_mfa_enrolled: i % 3 !== 2, created_at: iso(100000), version: 3, locale: 'vi', timezone: 'Asia/Ho_Chi_Minh',
}));
const me = { ...users[0], id: 'usr_me' };

const session = { id: 'ses_1', status: 'active', csrf_token: 'csrf', user_id: 'usr_me', is_current: true, created_at: iso(30), ip_address: '10.0.4.21', user_agent: 'Chrome 131 trên Windows' };
const meta = { version: '1.0.0', deploy_env: 'staging', locales: ['vi', 'en'], default_locale: 'vi', features: {}, banners: { is_relaxed_security: true, relaxed_security_message: { vi: 'Đang bật chế độ bảo mật nới lỏng cho đợt di chuyển dữ liệu.', en: 'Đang bật chế độ bảo mật nới lỏng cho đợt di chuyển dữ liệu.' } } };

function mockData(url, method, state) {
  const p = url.pathname.replace(/^\/api\/v1/, '');
  if (p === '/auth/sessions/current') return state.session;
  if (p === '/me') return me;
  if (p === '/meta') return meta;
  if (p === '/me/preferences') return { theme: state.theme, density: 'comfortable', locale: 'vi' };
  if (p === '/me/permissions') return { permissions: state.perms };
  if (p === '/me/notifications:count') return { unread_count: 3 };
  if (p === '/me/notifications') return { items: [] };
  if (p === '/privacy-notice') return { version: 1, content: 'x', published_at: iso(1000) };
  if (p === '/users') return { items: users, total_size: 128 };
  if (/^\/users\/[^/:]+$/.test(p)) return users.find((u) => u.id === p.split('/')[2]) ?? users[0];
  if (p.endsWith('/history')) return { items: [{ id: 'a1', occurred_at: iso(60), action: 'user.update', module: 'iam', result: 'success', actor_name: 'Nguyễn Minh Anh', request_id: 'req_9f2' }] };
  if (p === '/groups') return { items: [{ id: 'grp_1', name: 'Kế toán', description: 'Nhóm kế toán', source: 'local', member_count: 12, created_at: iso(5000) }, { id: 'grp_2', name: 'Vận hành', description: 'Đội vận hành', source: 'local', member_count: 7, created_at: iso(5000) }], total_size: 4 };
  if (p === '/service-accounts') return { items: [] };
  if (p === '/roles') return { items: [{ id: 'r1', name: 'Quản trị viên', description: 'Toàn quyền', permissions: ['*'], is_system: true }] };
  if (p === '/role-bindings') return { items: [] };
  if (p === '/audit-events') return { items: [
    { id: 'e1', occurred_at: iso(3), actor_name: 'Nguyễn Minh Anh', action: 'user.disable', module: 'iam', target_type: 'user', target_id: 'usr_01', result: 'success', request_id: 'req_a1', ip_address: '10.0.4.21' },
    { id: 'e2', occurred_at: iso(40), actor_name: 'Trần Quốc Bảo', action: 'role.bind', module: 'iam', result: 'denied', request_id: 'req_a2', ip_address: '10.0.4.9' },
    { id: 'e3', occurred_at: iso(200), actor_name: 'Hệ thống', action: 'session.login', module: 'auth', result: 'failure', request_id: 'req_a3', ip_address: '10.0.4.9' },
  ] };
  if (p === '/sso-providers') return { items: [
    { id: 'google', name: 'Google Workspace', issuer: 'https://accounts.google.com', status: 'ok', last_login_at: iso(30) },
    { id: 'azure', name: 'Microsoft Entra ID', issuer: 'https://login.microsoftonline.com/fci/v2.0', status: 'jwks_failed', last_login_at: iso(5000) },
  ] };
  if (p === '/sso-group-mappings') return { items: [
    { id: 'm1', provider_id: 'google', idp_group: 'eng@fci.vn', group_id: 'grp_1', group_name: 'Kế toán', version: 2, created_at: iso(9000) },
    { id: 'm2', provider_id: 'azure', idp_group: 'FCI-Admins', group_id: 'grp_2', group_name: 'Quản trị', version: 1, created_at: iso(8000) },
  ] };
  if (p === '/scim-tokens') return { items: [
    { id: 't1', name: 'Entra ID đồng bộ', prefix: 'scim_a81f', expires_at: new Date(now + 200 * 86400000).toISOString(), last_used_at: iso(15), created_at: iso(20000) },
  ] };
  if (p === '/settings') return { core: { password_min_length: 12 } };
  if (p === '/jobs') return { items: [] };
  if (p === '/me/mfa-factors') return { items: [{ id: 'f1', type: 'totp', label: 'Google Authenticator', created_at: iso(9000), last_used_at: iso(30) }, { id: 'f2', type: 'webauthn', label: 'YubiKey 5C', created_at: iso(8000) }] };
  if (p === '/me/sessions') return { items: [session, { id: 'ses_2', status: 'active', csrf_token: '', ip_address: '113.161.7.3', user_agent: 'Safari trên iPhone', created_at: iso(3000), is_current: false }] };
  if (p === '/me/identities') return { items: [{ id: 'i1', provider_id: 'p1', provider_name: 'Google Workspace', subject: 's', email: 'minh.anh@fci.vn', created_at: iso(9000) }] };
  if (p === '/me/saved-filters') return { items: [{ id: 'sf1', name: 'Tài khoản bị khoá', target: 'admin.users', query: 'status=locked', is_shared: false, owner_user_id: 'usr_me' }] };
  if (p === '/me/api-tokens') return { items: [] };
  if (p.startsWith('/search')) return { items: [{ id: 's1', type: 'user', module: 'iam', title: 'Lê Thu Hà', subtitle: 'ha.le@fci.vn', url: '/admin/iam' }] };
  return { items: [] };
}

async function setup(ctx, state) {
  await ctx.route('**/api/v1/**', async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    if (state.unauth && url.pathname.endsWith('/auth/sessions/current') && req.method() === 'GET') {
      return route.fulfill({ status: 401, contentType: 'application/problem+json', body: JSON.stringify({ type: 'about:blank', title: 'Unauthorized', status: 401, code: 'UNAUTHENTICATED' }) });
    }
    if (req.method() !== 'GET') {
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(state.postResult ?? {}) });
    }
    return route.fulfill({ status: 200, contentType: 'application/json', headers: { etag: '"3"' }, body: JSON.stringify(mockData(url, 'GET', state)) });
  });
}

const b = await chromium.launch();
const shots = [];
for (const theme of ['light', 'dark']) {
  const mk = async (over = {}) => {
    const state = { theme, session, perms: ['*'], ...over };
    const ctx = await b.newContext({ viewport: { width: 1440, height: 900 }, colorScheme: theme, locale: 'vi-VN' });
    await ctx.addInitScript((css) => { document.addEventListener('DOMContentLoaded', () => { const st = document.createElement('style'); st.textContent = css; document.head.appendChild(st); }); }, FONT_CSS);
    await ctx.addInitScript((t) => { try { localStorage.setItem('wk-theme', t); localStorage.setItem('theme', t); } catch {} }, theme);
    await setup(ctx, state);
    const page = await ctx.newPage();
    page.on('pageerror', (e) => console.log('pageerror', e.message));
    return { ctx, page, state };
  };
  const snap = async (page, name) => {
    await page.waitForTimeout(700);
    await page.screenshot({ path: `${out}/${theme}-${name}.png` });
    shots.push(`${theme}-${name}`);
  };
  const tryDo = async (label, fn) => { try { await fn(); } catch (e) { console.log('FAIL', theme, label, String(e.message).split('\n')[0]); } };

  // Chưa đăng nhập: login + mfa + enroll
  await tryDo('login', async () => {
    const { ctx, page } = await mk({ unauth: true });
    await page.goto(BASE + '/login');
    await snap(page, 'login');
    await ctx.close();
  });
  for (const [name, state] of [['login-mfa', 'mfa_required'], ['login-enroll', 'mfa_enrollment_required']]) {
    await tryDo(name, async () => {
      const { ctx, page } = await mk({ session: { ...session, state } });
      await page.goto(BASE + '/' + name.replace('-', '/'));
      if (name === 'login-mfa') { await page.getByRole('textbox').first().click(); await page.keyboard.type('481'); }
      await snap(page, name);
      await ctx.close();
    });
  }

  const { ctx, page } = await mk();
  const go = async (path, name, extra) => tryDo(name, async () => {
    await page.goto(BASE + path);
    if (extra) await extra();
    await snap(page, name);
  });
  await go('/', 'home');
  await go('/admin/iam', 'users');
  await go('/admin/iam?status=active&group=grp_2', 'users-filtered');
  await go('/admin/iam', 'user-locked', async () => { await page.getByText('Phạm Gia Huy').first().click(); await page.waitForTimeout(500); });
  await go('/admin/iam', 'user-detail', async () => { await page.getByText('Lê Thu Hà').first().click(); await page.waitForTimeout(500); });
  await go('/admin/iam', 'user-invite', async () => { await page.getByRole('button', { name: /Mời người dùng/ }).first().click(); await page.waitForTimeout(500); });
  await go('/admin/iam', 'user-invite-422', async () => {
    await page.getByRole('button', { name: /Mời người dùng/ }).first().click();
    await page.waitForTimeout(400);
    const dlg = page.getByRole('dialog');
    await dlg.locator('input').first().fill('khong-hop-le');
    await dlg.getByRole('button').last().click().catch(() => {});
  });
  for (const s of ['profile', 'security', 'appearance', 'notifications', 'tokens']) await go('/settings/' + s, 'settings-' + s);
  await go('/admin/rbac', 'rbac');
  await go('/admin/security', 'audit');
  await go('/admin/security?tab=sso', 'sso');
  await go('/admin/security?tab=scim', 'scim');
  await go('/admin/security?tab=sso', 'sso-add-mapping', async () => { await page.getByRole('button', { name: /Thêm ánh xạ/ }).first().click(); await page.waitForTimeout(500); });
  await go('/admin/security?tab=scim', 'scim-create', async () => { await page.getByRole('button', { name: /Tạo token SCIM/ }).first().click(); await page.waitForTimeout(500); });
  await go('/admin/iam', 'user-actions', async () => {
    await page.getByText('Phạm Gia Huy').first().click();
    await page.getByRole('button', { name: /Thêm thao tác/ }).click();
    await page.waitForTimeout(400);
  });
  await go('/admin/iam', 'user-edit', async () => {
    await page.getByText('Nguyễn Minh Anh').first().click();
    await page.getByRole('button', { name: /^Sửa$/ }).click();
    await page.waitForTimeout(400);
  });
  await go('/session-expired?return_to=%2Fadmin%2Fiam', 'session-expired');
  await go('/admin/system', 'system');
  await go('/nope-404', '404');
  await go('/showcase?view=wizard', 'showcase-wizard', async () => { for (let i = 0; i < 2; i++) await page.getByRole('button', { name: 'Tiếp theo' }).click(); });
  await go('/showcase?view=states', 'showcase-states');
  await go('/showcase?view=conflict', 'showcase-conflict');
  await go('/admin/iam', 'ctrl-k', async () => { await page.keyboard.press('Control+k'); await page.waitForTimeout(400); await page.keyboard.type('Lê'); });
  await ctx.close();

  await tryDo('403', async () => {
    const c = await mk({ perms: [] });
    await c.page.goto(BASE + '/admin/iam');
    await snap(c.page, '403');
    await c.ctx.close();
  });
}
await b.close();
console.log(shots.length, 'shots');
