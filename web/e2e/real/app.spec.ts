// E2E thật (R2): đăng nhập + MFA -> Users (lọc) -> tạo nhóm + thêm thành viên -> RBAC gán vai trò -> audit -> export CSV.
// Toàn bộ đi qua trình duyệt -> binary Go -> Postgres; không có mockApi. Chạy tuần tự, dùng chung một phiên đăng nhập.
import { readFileSync } from 'node:fs';
import { expect, request, test, type Page } from '@playwright/test';
import { totpBase32 } from '../lib/totp';
import { STATE_FILE, type RealState } from './global-setup';

const state = (): RealState => JSON.parse(readFileSync(STATE_FILE, 'utf8')) as RealState;
const GROUP = `E2E nhóm ${Date.now().toString(36)}`;

test.describe.configure({ mode: 'serial' });

// Bước TOTP đã dùng gần nhất (server chống dùng lại mã của cùng bước): xác thực lại phải dùng một bước mới hơn.
let usedStep = 0;

// Một phiên đăng nhập duy nhất cho cả file: mã TOTP dùng lại trong cùng bước 30 s sẽ bị từ chối (chống replay).
let page: Page;
test.beforeAll(async ({ browser }) => {
  page = await (await browser.newContext({ locale: 'vi-VN', acceptDownloads: true, ignoreHTTPSErrors: true })).newPage();
  await login(page);
});
test.afterAll(async () => { await page.context().close(); });

async function login(page: Page) {
  const s = state();
  await page.goto('/admin/iam');
  await expect(page).toHaveURL(/\/login/);
  await page.getByLabel('Email').fill(s.email);
  await page.getByLabel('Mật khẩu', { exact: false }).first().fill('mat-khau-sai-12345');
  await page.getByRole('button', { name: /Đăng nhập/ }).click();
  await expect(page.getByRole('alert').first()).toBeVisible(); // lỗi đăng nhập thật từ server
  await page.getByLabel('Mật khẩu', { exact: false }).first().fill(s.password);
  await page.getByRole('button', { name: /Đăng nhập/ }).click();
  await expect(page).toHaveURL(/\/login\/mfa/);
  // Mã TOTP đã dùng ở bước kích hoạt (cùng cửa sổ 30 s) bị từ chối chống replay: dùng mã của bước kế tiếp (server chấp nhận lệch ±1 bước).
  await page.getByRole('textbox').first().click();
  usedStep = Math.floor(Date.now() / 30_000) + 1;
  await page.keyboard.type(totpBase32(s.totpSecret, Date.now(), 1));
  const verify = page.getByRole('button', { name: /Xác nhận/ });
  if (await verify.isVisible().catch(() => false)) await verify.click();
  await expect(page).not.toHaveURL(/\/login/);
}

test('đã đăng nhập mật khẩu + TOTP thật, vào được trang Người dùng', async () => {
  await page.goto('/admin/iam');
  await expect(page.getByText('minh.anh@e2e.test').first()).toBeVisible();
});

test('danh sách Users: lọc theo tìm kiếm gọi lại API và URL giữ trạng thái', async () => {
  await page.goto('/admin/iam');
  await expect(page.getByText('bao.tran@e2e.test').first()).toBeVisible();
  const search = page.getByRole('searchbox').or(page.getByPlaceholder(/Tên hoặc email/)).first();
  const reqs: string[] = [];
  page.on('request', (r) => { if (r.url().includes('/api/v1/users?')) reqs.push(r.url()); });
  await search.fill('thu.ha');
  await expect(page).toHaveURL(/[?&]q=/);
  await expect(page.getByText('thu.ha@e2e.test').first()).toBeVisible();
  await expect(page.getByText('bao.tran@e2e.test')).toHaveCount(0);
  expect(reqs.some((u) => u.includes('q=thu.ha'))).toBe(true);
});

test('tạo nhóm và thêm thành viên', async () => {
  await page.goto('/admin/iam?tab=groups');
  await page.getByRole('button', { name: /Tạo nhóm/ }).first().click();
  const dlg = page.getByRole('dialog');
  await dlg.getByLabel(/Tên/).first().fill(GROUP);
  await dlg.getByRole('button', { name: /Tạo|Lưu/ }).click();
  await expect(page.getByText(GROUP).first()).toBeVisible();
  await page.getByText(GROUP).first().click();
  await page.getByRole('tab', { name: /Thành viên/ }).click();
  await page.getByRole('button', { name: /Thêm thành viên/ }).first().click();
  const add = page.getByRole('dialog');
  await add.getByRole('textbox').first().fill('bao.tran');
  await add.getByText('bao.tran@e2e.test').first().click();
  await add.getByRole('button', { name: /Thêm/ }).last().click();
  await expect(page.getByText('bao.tran@e2e.test').first()).toBeVisible();
});

test('RBAC: gán vai trò cho người dùng', async () => {
  await page.goto('/admin/rbac?tab=bindings');
  await page.getByRole('button', { name: /Gán vai trò/ }).first().click();
  const dlg = page.getByRole('dialog');
  // O4: chủ thể chọn qua ô tìm kiếm (SubjectPicker), không gõ UUID.
  await dlg.getByRole('combobox', { name: 'Mã chủ thể' }).fill('thu.ha');
  await dlg.getByRole('option', { name: /thu\.ha@e2e\.test/ }).first().click();
  await dlg.getByRole('combobox', { name: 'Vai trò' }).selectOption({ label: 'Auditor' });
  await dlg.getByRole('button', { name: 'Gán vai trò' }).last().click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(page.getByRole('row', { name: /(Lê Thu Hà|thu\.ha@e2e\.test|0000000e2e02).*Auditor/ }).first()).toBeVisible();
});

test('audit: thấy các sự kiện vừa tạo (nhóm, thành viên, gán vai trò, đăng nhập)', async () => {
  await page.goto('/admin/security?tab=audit');
  for (const action of ['role_binding.created', 'group.member_added', 'group.created', 'auth.login']) {
    await expect(page.getByText(action, { exact: true }).first()).toBeVisible();
  }
});

async function exportCsv(from: string): Promise<string> {
  await page.goto(from);
  await page.getByRole('button', { name: /Xuất CSV/ }).first().click();
  const dlg = page.getByRole('dialog');
  await dlg.getByRole('button', { name: /^(Xuất|Bắt đầu|Tạo)/ }).last().click();
  const download = page.waitForEvent('download');
  await dlg.getByRole('button', { name: /Tải/ }).click();
  const file = await download;
  const path = await file.path();
  expect(file.suggestedFilename()).toMatch(/\.csv$/);
  return readFileSync(path, 'utf8');
}

test('export CSV nhật ký kiểm toán tải được file chứa sự kiện', async () => {
  const csv = await exportCsv('/admin/security?tab=audit');
  expect(csv.split('\n').length).toBeGreaterThan(2);
  expect(csv).toContain('group.created');
});

test('export CSV người dùng tải được file (users.csv) chứa dữ liệu mồi', async () => {
  await page.goto('/admin/iam');
  await expect(page.getByText('thu.ha@e2e.test').first()).toBeVisible();
  const download = page.waitForEvent('download');
  await page.getByRole('button', { name: /Xuất CSV/ }).first().click();
  const file = await download;
  expect(file.suggestedFilename()).toBe('users.csv');
  const csv = readFileSync((await file.path())!, 'utf8');
  expect(csv).toContain('thu.ha@e2e.test');
  expect(csv).toContain('e2e-admin@example.test');
});

// J + M3: thao tác hàng loạt thật: chọn 2 user -> vô hiệu hoá (1 lô, all_or_nothing, items [{id, version}]) -> một
// user bị người khác sửa sau khi danh sách đã tải -> 422 etag_mismatch, cả lô hoàn tác -> "Thử lại" tải lại
// dòng (version mới) rồi gửi lại -> DB đổi trạng thái -> bật lại.
test('thao tác hàng loạt: vô hiệu hoá (có xung đột version, thử lại) rồi bật lại 2 người dùng qua :batchDisable/:batchEnable', async () => {
  const targets = ['minh.anh@e2e.test', 'bao.tran@e2e.test'];
  type BatchResp = { succeeded: number; failed: number; batch_id: string };
  const select = async () => {
    await page.goto('/admin/iam');
    for (const email of targets) await page.getByLabel(`Chọn dòng ${email}`).click();
    const bar = page.getByRole('toolbar', { name: 'Thao tác hàng loạt' });
    await expect(bar).toBeVisible();
    return bar;
  };
  // Sửa một user ngoài lô (PATCH có If-Match, như người dùng khác): version của nó tăng.
  const touch = (email: string) =>
    page.evaluate(async (mail) => {
      const csrf = ((await (await fetch('/api/v1/auth/sessions/current')).json()) as { csrf_token: string }).csrf_token;
      const list = (await (await fetch(`/api/v1/users?q=${encodeURIComponent(mail)}`)).json()) as { items: Array<{ id: string; email: string; name: string }> };
      const u = list.items.find((x) => x.email === mail)!;
      const etag = (await fetch(`/api/v1/users/${u.id}`)).headers.get('ETag')!;
      const r = await fetch(`/api/v1/users/${u.id}`, {
        method: 'PATCH',
        headers: { 'Content-Type': 'application/merge-patch+json', 'If-Match': etag, 'Csrf-Token': csrf },
        body: JSON.stringify({ name: `${u.name} (đã sửa)` }),
      });
      return r.status;
    }, email);

  let bar = await select();
  expect(await touch(targets[1]!)).toBe(200);
  const stale = page.waitForResponse((r) => r.url().includes('/api/v1/users:batchDisable') && r.request().method() === 'POST');
  await bar.getByRole('button', { name: /^Vô hiệu hoá$/ }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Thực hiện' }).click();
  const r1 = await stale;
  const sent = r1.request().postDataJSON() as { items: Array<{ id: string; version: number }> };
  expect(sent.items).toHaveLength(2);
  expect(sent.items.every((i) => Number.isInteger(i.version) && i.version > 0)).toBe(true);
  expect(r1.status()).toBe(422);
  const p1 = (await r1.json()) as { code: string; errors: Array<{ code: string }> };
  expect(p1.code).toBe('batch_failed');
  expect(p1.errors.map((e) => e.code)).toEqual(['etag_mismatch']);
  const result = page.getByTestId('wk-bulk-result');
  await expect(result.getByText('Dữ liệu đã bị thay đổi, hãy tải lại')).toBeVisible();
  for (const email of targets) {
    const u = await page.request.get(`/api/v1/users?q=${encodeURIComponent(email)}`);
    const list = (await u.json()) as { items: Array<{ email: string; status: string }> };
    expect(list.items.find((x) => x.email === email)?.status).toBe('active'); // cả lô đã hoàn tác
  }
  // Thử lại: tải lại dòng (GET /users, version mới) rồi gửi lại.
  const reload = page.waitForResponse((r) => /\/api\/v1\/users\?/.test(r.url()) && r.request().method() === 'GET');
  const retry = page.waitForResponse((r) => r.url().includes('/api/v1/users:batchDisable') && r.request().method() === 'POST');
  await page.getByRole('button', { name: 'Thử lại 2 mục chưa thành công' }).click();
  await reload;
  const r2 = await retry;
  expect(r2.status()).toBe(200);
  const body = (await r2.json()) as BatchResp;
  expect(body).toMatchObject({ succeeded: 2, failed: 0 });
  const batchId = body.batch_id;
  for (const email of targets) {
    const u = await page.request.get(`/api/v1/users?q=${encodeURIComponent(email)}`);
    const list = (await u.json()) as { items: Array<{ email: string; status: string }> };
    expect(list.items.find((x) => x.email === email)?.status).toBe('disabled');
  }

  bar = await select();
  const en = page.waitForResponse((r) => r.url().includes('/api/v1/users:batchEnable') && r.request().method() === 'POST');
  await bar.getByRole('button', { name: /^Bật lại$/ }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Thực hiện' }).click();
  const r3 = await en;
  expect(r3.status()).toBe(200);
  expect((await r3.json()) as BatchResp).toMatchObject({ succeeded: 2, failed: 0 });
  // audit: mỗi user một sự kiện, chung batch_id
  const a = await page.request.get(`/api/v1/audit-events?batch_id=${batchId}`);
  expect(a.status()).toBe(200);
  const ev = (await a.json()) as { items: Array<{ action: string; batch_id: string }> };
  expect(ev.items.filter((e) => e.action === 'user.disabled' && e.batch_id === batchId)).toHaveLength(2);
});

// P5 (PLATFORM-EXT-PLAN §1.6): inventory là plugin thật (role DB riêng, pool riêng). Trong trang Hệ thống › Plugin:
// tắt inventory khi plugin e2edep (chỉ có trong bản build e2e, requires: [inventory]) còn bật -> bị chặn, hiện
// "Đang được dùng bởi"; tắt e2edep rồi tắt inventory -> menu "Tài nguyên" mất, /api/v1/resources trả 404
// plugin_disabled; bật lại -> dữ liệu còn nguyên.
test('plugin: chặn tắt theo phụ thuộc, tắt inventory (menu mất, 404 plugin_disabled), bật lại dữ liệu còn nguyên', async () => {
  test.setTimeout(150_000); // the first write may wait for a fresh TOTP step (re-auth)
  // Thao tác nhạy cảm (phiên elevated): lần đầu server trả 403 và app tự mở hộp "Xác nhận lại danh tính" (mã MFA).
  const reauth = async () => {
    const dlg = page.getByRole('dialog', { name: 'Xác nhận lại danh tính' });
    if (!(await dlg.waitFor({ state: 'visible', timeout: 3_000 }).then(() => true, () => false))) return;
    while (Math.floor(Date.now() / 30_000) + 1 <= usedStep) await page.waitForTimeout(1_000);
    usedStep = Math.floor(Date.now() / 30_000) + 1;
    await dlg.getByRole('textbox').fill(totpBase32(state().totpSecret, Date.now(), 1));
    await dlg.getByRole('button', { name: 'Xác nhận' }).click();
  };
  // Elevate the session once up front (POST :reauthenticate with a fresh TOTP step), so the toggles below show the
  // server's answer directly; reauth() still handles a 403 if the elevated window ran out.
  const elevate = async () => {
    while (Math.floor(Date.now() / 30_000) + 1 <= usedStep) await page.waitForTimeout(1_000);
    usedStep = Math.floor(Date.now() / 30_000) + 1;
    const code = totpBase32(state().totpSecret, Date.now(), 1);
    const status = await page.evaluate(async (c) => {
      const csrf = ((await (await fetch('/api/v1/auth/sessions/current')).json()) as { csrf_token: string }).csrf_token;
      const r = await fetch('/api/v1/auth/sessions/current:reauthenticate', {
        method: 'POST', headers: { 'Content-Type': 'application/json', 'Csrf-Token': csrf }, body: JSON.stringify({ code: c }),
      });
      return r.status;
    }, code);
    expect(status).toBe(200);
  };
  const toggle = async (name: string, verb: 'Tắt' | 'Bật', expectOk = true) => {
    await page.goto('/admin/system?tab=plugins');
    const sw = page.getByRole('switch', { name: `${verb} ${name}` });
    await expect(sw).toBeVisible();
    await sw.click();
    const dlg = page.getByRole('dialog').first();
    const done = page.waitForResponse((r) => /\/api\/v1\/plugins\/[a-z0-9_]+:(enable|disable)$/.test(r.url()) && r.request().method() === 'POST' && r.status() !== 403);
    await dlg.getByTestId('wk-confirm-submit').click();
    await reauth();
    const res = await done;
    if (expectOk) {
      expect(res.status()).toBe(200);
      await expect(dlg).toHaveCount(0);
    }
    return { res, dlg };
  };
  const nav = () => page.getByRole('navigation').getByText('Tài nguyên', { exact: true });

  await page.goto('/resources');
  await expect(page.getByText('e2e-db-chinh').first()).toBeVisible();
  await expect(nav().first()).toBeVisible();
  await elevate();

  // inventory đang được e2edep dùng: server từ chối 409 plugin_required_by, UI nói rõ ai đang dùng
  const blocked = await toggle('Kho tài nguyên', 'Tắt', false);
  expect(blocked.res.status()).toBe(409);
  expect(((await blocked.res.json()) as { code: string }).code).toBe('plugin_required_by');
  await expect(blocked.dlg).toContainText('e2edep');
  await page.keyboard.press('Escape');

  await toggle('Báo cáo tài nguyên (e2e)', 'Tắt');
  await toggle('Kho tài nguyên', 'Tắt');

  // menu mất ngay (không cần F5), API của plugin trả 404 plugin_disabled
  await page.goto('/');
  await expect(page.getByRole('navigation').first()).toBeVisible();
  await expect(nav()).toHaveCount(0);
  const off = await page.request.get('/api/v1/resources');
  expect(off.status()).toBe(404);
  expect(((await off.json()) as { code: string; plugin: string }).code).toBe('plugin_disabled');
  await page.goto('/resources');
  await expect(page.getByTestId('wk-plugin-disabled')).toBeVisible();

  // bật lại: inventory trước (e2edep cần nó), rồi e2edep; dữ liệu còn nguyên
  await toggle('Kho tài nguyên', 'Bật');
  await toggle('Báo cáo tài nguyên (e2e)', 'Bật');
  await page.goto('/resources');
  await expect(page.getByText('e2e-db-chinh').first()).toBeVisible();
  await expect(nav().first()).toBeVisible();
  const on = await page.request.get('/api/v1/resources/01900000-0000-7000-8000-0000000e2ea1');
  expect(on.status()).toBe(200);
  expect(((await on.json()) as { name: string; labels: Record<string, string> })).toMatchObject({ name: 'e2e-db-chinh', labels: { env: 'prod' } });
});

// R3: Deps.Storage thật (bảng core.storage_*): tải lên qua api.upload (multipart, kiểm magic bytes) rồi tải xuống qua
// URL ký sẵn GET /api/v1/files/{token} của lõi, kể cả từ một client không có phiên.
test('tệp đính kèm: tải lên ảnh rồi tải xuống qua URL ký sẵn; file .exe bị từ chối', async () => {
  await page.goto('/resources');
  await expect(page.getByText('e2e-db-chinh').first()).toBeVisible();
  await page.getByRole('button', { name: 'Tệp của e2e-db-chinh' }).click();
  const dlg = page.getByTestId('inventory-attachments');
  const name = `so-do-${Date.now().toString(36)}.png`;
  const png = Buffer.concat([Buffer.from('89504e470d0a1a0a', 'hex'), Buffer.alloc(4096, 7)]);
  const up = page.waitForResponse((r) => /\/attachments$/.test(r.url()) && r.request().method() === 'POST');
  await dlg.getByLabel('Thêm tệp (kéo thả hoặc chọn)').setInputFiles({ name, mimeType: 'image/png', buffer: png });
  const res = await up;
  expect(res.status()).toBe(201);
  expect(((await res.json()) as { content_type: string }).content_type).toBe('image/png');
  const link = dlg.getByRole('link', { name });
  await expect(link).toBeVisible();
  const href = (await link.getAttribute('href'))!;
  expect(href).toMatch(/^\/api\/v1\/files\//);

  const dl = await page.request.get(href);
  expect(dl.status()).toBe(200);
  expect(Buffer.from(await dl.body()).equals(png)).toBe(true);
  expect(dl.headers()['x-content-type-options']).toBe('nosniff');
  const anon = await request.newContext({ baseURL: new URL(page.url()).origin, ignoreHTTPSErrors: true });
  const dl2 = await anon.get(href);
  expect(dl2.status()).toBe(200);
  await anon.dispose();

  await dlg.getByLabel('Thêm tệp (kéo thả hoặc chọn)').setInputFiles({ name: 'cai-dat.png', mimeType: 'image/png', buffer: Buffer.from('MZ\x90\x00 not an image') });
  await expect(dlg.getByRole('alert')).toHaveText('Loại file này không được phép.');
  await page.keyboard.press('Escape');
});

// Đổi ngôn ngữ ở menu người dùng áp ngay và giữ khi chuyển trang trong app, không cần tải lại. Trước đây hồ sơ trong
// app vẫn mang locale cũ (refreshSession không nạp lại /me) nên PreferencesSync đổi ngược lại tới khi tải lại trang.
test('trình tạo dashboard: xem trước tự chạy theo chỉnh sửa, lưu rồi mở lại để sửa', async () => {
  const name = `E2E dashboard ${Date.now().toString(36)}`;
  await page.goto('/reports');
  await page.getByRole('button', { name: 'Dashboard mới' }).click();
  const builder = page.getByTestId('report-builder');
  await builder.getByLabel('Tên', { exact: true }).fill(name);
  await builder.getByLabel('Dataset', { exact: true }).selectOption({ label: 'Sự kiện audit theo ngày' });
  // No preview click: the panel runs POST /reports:preview on its own after the edit.
  const preview = builder.getByTestId('report-preview');
  await expect(preview).toBeVisible();
  await expect(preview.getByRole('heading', { name: 'Sự kiện audit theo ngày' })).toBeVisible();
  // A new widget title shows up in the preview without any click.
  await builder.getByLabel('Tiêu đề thẻ (tùy chọn)').fill('Audit mỗi ngày');
  await expect(preview.getByRole('heading', { name: 'Audit mỗi ngày' })).toBeVisible();
  await builder.getByRole('button', { name: 'Lưu', exact: true }).click();
  await expect(builder).toBeHidden();
  await expect(page.getByRole('navigation', { name: /dashboard/i }).getByRole('button', { name })).toHaveAttribute('aria-current', /page|true/);
  await expect(page.getByRole('heading', { name: 'Audit mỗi ngày' })).toBeVisible();
  await page.getByRole('button', { name: 'Thao tác khác' }).click();
  await page.getByRole('menuitem', { name: 'Sửa' }).click();
  await expect(builder.getByLabel('Tên', { exact: true })).toHaveValue(name);
  await expect(builder.getByTestId('report-preview').getByRole('heading', { name: 'Audit mỗi ngày' })).toBeVisible();
  await builder.getByRole('button', { name: 'Huỷ', exact: true }).click();
  await expect(builder).toBeHidden();
});

test('đổi ngôn ngữ từ menu người dùng áp ngay và giữ khi chuyển trang', async () => {
  const nav = page.getByRole('navigation').first();
  await page.goto('/');
  await expect(nav.getByText('Người dùng và nhóm', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: /Menu người dùng/ }).click();
  await page.getByRole('menuitem', { name: /Ngôn ngữ/ }).click();
  await expect(nav.getByText('Users & Groups', { exact: true })).toBeVisible();
  await page.keyboard.press('Escape');
  await page.waitForTimeout(1000);
  await nav.getByText('Security', { exact: true }).click();
  await expect(page).toHaveURL(/\/admin\/security/);
  await expect(nav.getByText('Users & Groups', { exact: true })).toBeVisible();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Security');
  // Back to Vietnamese for whatever runs after.
  await page.getByRole('button', { name: /User menu/ }).click();
  await page.getByRole('menuitem', { name: /Language/ }).click();
  await expect(nav.getByText('Người dùng và nhóm', { exact: true })).toBeVisible();
});
