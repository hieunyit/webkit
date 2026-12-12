// E2E thật (R2): đăng nhập + MFA -> Users (lọc) -> tạo nhóm + thêm thành viên -> RBAC gán vai trò -> audit -> export CSV.
// Toàn bộ đi qua trình duyệt -> binary Go -> Postgres; không có mockApi. Chạy tuần tự, dùng chung một phiên đăng nhập.
import { readFileSync } from 'node:fs';
import { expect, test, type Page } from '@playwright/test';
import { totpBase32 } from '../lib/totp';
import { STATE_FILE, type RealState } from './global-setup';

const state = (): RealState => JSON.parse(readFileSync(STATE_FILE, 'utf8')) as RealState;
const GROUP = `E2E nhóm ${Date.now().toString(36)}`;

test.describe.configure({ mode: 'serial' });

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
  await dlg.getByRole('textbox').first().fill('01900000-0000-7000-8000-0000000e2e02');
  await dlg.getByRole('combobox').last().selectOption({ label: 'Auditor' });
  await dlg.getByRole('button', { name: /Tạo/ }).last().click();
  await expect(page.getByRole('row', { name: /01900000-0000-7000-8000-0000000e2e02.*Auditor/ })).toBeVisible();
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

// J: thao tác hàng loạt thật: chọn 2 user -> vô hiệu hoá (1 lô, all_or_nothing) -> DB đổi trạng thái -> bật lại.
test('thao tác hàng loạt: vô hiệu hoá rồi bật lại 2 người dùng qua :batchDisable/:batchEnable', async () => {
  const targets = ['minh.anh@e2e.test', 'bao.tran@e2e.test'];
  const run = async (action: RegExp, endpoint: string) => {
    await page.goto('/admin/iam');
    for (const email of targets) await page.getByLabel(`Chọn dòng ${email}`).click();
    const bar = page.getByRole('toolbar', { name: 'Thao tác hàng loạt' });
    await expect(bar).toBeVisible();
    const resp = page.waitForResponse((r) => r.url().includes(endpoint) && r.request().method() === 'POST');
    await bar.getByRole('button', { name: action }).click();
    await page.getByRole('dialog').getByRole('button', { name: 'Thực hiện' }).click();
    const r = await resp;
    expect(r.status()).toBe(200);
    const body = (await r.json()) as { succeeded: number; failed: number; batch_id: string };
    expect(body).toMatchObject({ succeeded: 2, failed: 0 });
    expect(body.batch_id).toBeTruthy();
    return body.batch_id;
  };
  const batchId = await run(/^Vô hiệu hoá$/, '/api/v1/users:batchDisable');
  for (const email of targets) {
    const u = await page.request.get(`/api/v1/users?q=${encodeURIComponent(email)}`);
    const list = (await u.json()) as { items: Array<{ email: string; status: string }> };
    expect(list.items.find((x) => x.email === email)?.status).toBe('disabled');
  }
  await run(/^Bật lại$/, '/api/v1/users:batchEnable');
  // audit: mỗi user một sự kiện, chung batch_id
  const a = await page.request.get(`/api/v1/audit-events?batch_id=${batchId}`);
  expect(a.status()).toBe(200);
  const ev = (await a.json()) as { items: Array<{ action: string; batch_id: string }> };
  expect(ev.items.filter((e) => e.action === 'user.disabled' && e.batch_id === batchId)).toHaveLength(2);
});
