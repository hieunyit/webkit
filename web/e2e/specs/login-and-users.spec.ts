import { expect, test } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
import { mockApi, TOTP_SECRET_HEX, USERS } from '../lib/mockApi';
import { totp } from '../lib/totp';

test('đăng nhập 2 bước (mật khẩu + TOTP) rồi vào trang chủ', async ({ page, context }) => {
  await mockApi(context);
  await page.goto('/admin/iam');
  await expect(page).toHaveURL(/\/login/);

  await page.getByLabel('Email').fill('minh.anh@fci.vn');
  await page.getByLabel('Mật khẩu', { exact: false }).first().fill('sai-mat-khau');
  await page.getByRole('button', { name: /Đăng nhập/ }).click();
  await expect(page.getByText('Email, mật khẩu hoặc mã xác thực không đúng.').first()).toBeVisible();

  await page.getByLabel('Mật khẩu', { exact: false }).first().fill('correct-horse-battery');
  await page.getByRole('button', { name: /Đăng nhập/ }).click();
  await expect(page).toHaveURL(/\/login\/mfa/);

  // Bước 2: sai mã rồi đúng mã TOTP
  await page.getByRole('textbox').first().click();
  await page.keyboard.type('000000');
  await page.getByRole('button', { name: /Xác nhận/ }).click();
  await expect(page.getByRole('alert').first()).toBeVisible();

  await page.getByRole('textbox').first().click();
  await page.keyboard.press('Control+A');
  await page.keyboard.type(totp(TOTP_SECRET_HEX));
  const verify = page.getByRole('button', { name: /Xác nhận/ });
  if (await verify.isVisible().catch(() => false)) await verify.click();
  await expect(page).not.toHaveURL(/\/login/);
});

test('danh sách người dùng: lọc/sắp xếp/chi tiết nằm trên URL, back/forward và link chia sẻ khôi phục đúng', async ({ page, context }) => {
  const st = await mockApi(context, { preAuthed: true });
  await page.goto('/admin/iam');
  await expect(page.getByText('minh.anh@fci.vn').first()).toBeVisible();
  await expect(page.getByText(USERS[2]!.email).first()).toBeVisible();

  // Gõ tìm kiếm -> URL có q, API nhận q, danh sách thu hẹp
  const search = page.getByRole('searchbox').or(page.getByPlaceholder(/Tên hoặc email/)).first();
  await search.fill('thu hà');
  await expect(page).toHaveURL(/[?&]q=/);
  await expect(page.getByText('ha.le@fci.vn').first()).toBeVisible();
  await expect(page.getByText('bao.tran@fci.vn')).toHaveCount(0);
  expect(st.userQueries.some((q) => q.includes('q='))).toBe(true);

  // Mở chi tiết -> URL có user=...
  await page.getByText('ha.le@fci.vn').first().click();
  await expect(page).toHaveURL(/[?&]user=usr_3/);
  await expect(page.getByRole('heading', { name: 'Lê Thu Hà' }).first()).toBeVisible();

  // Back: về danh sách đã lọc
  await page.goBack();
  await expect(page).not.toHaveURL(/user=/);
  await expect(page.getByText('ha.le@fci.vn').first()).toBeVisible();
  await expect(page.getByText('bao.tran@fci.vn')).toHaveCount(0);
  // Forward: lại chi tiết
  await page.goForward();
  await expect(page).toHaveURL(/user=usr_3/);

  // Chia sẻ link: tab mới mở thẳng URL lọc -> khôi phục đúng
  const shared = page.url();
  const page2 = await context.newPage();
  await page2.goto(shared);
  await expect(page2.getByRole('heading', { name: 'Lê Thu Hà' }).first()).toBeVisible();
  await page2.goto('/admin/iam?q=v%C3%B5');
  await expect(page2.getByText('lan.vo@fci.vn').first()).toBeVisible();
  await expect(page2.getByText('bao.tran@fci.vn')).toHaveCount(0);
  // Giá trị rác trên URL không làm vỡ trang
  await page2.goto('/admin/iam?tab=__bad__&order[]=x');
  await expect(page2.getByText('minh.anh@fci.vn').first()).toBeVisible();
});

test('403 chuẩn khi thiếu quyền, và axe không vi phạm (kể cả tương phản) trên trang chuẩn', async ({ page, context }) => {
  await mockApi(context, { preAuthed: true, perms: [] });
  await page.goto('/admin/iam');
  await expect(page.getByTestId('wk-page-403')).toBeVisible();
  const r403 = await new AxeBuilder({ page }).analyze();
  expect(r403.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target).join(',')}`)).toEqual([]);
});

test('axe: đăng nhập và danh sách người dùng', async ({ page, context }) => {
  const st = await mockApi(context, { preAuthed: false });
  await page.goto('/login');
  await expect(page.getByRole('button', { name: /Đăng nhập/ })).toBeVisible();
  const rLogin = await new AxeBuilder({ page }).analyze();
  expect(rLogin.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target).join(',')}`)).toEqual([]);

  st.authed = 'active';
  await page.goto('/admin/iam');
  await expect(page.getByText('minh.anh@fci.vn').first()).toBeVisible();
  const rList = await new AxeBuilder({ page }).analyze();
  expect(rList.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target).join(',')}`)).toEqual([]);
});

test('axe (kể cả tương phản): chi tiết người dùng, menu thao tác, SSO, SCIM, phiên hết hạn; cả sáng và tối', async ({ page, context }) => {
  test.setTimeout(120_000);
  const st = await mockApi(context, { preAuthed: true });
  const check = async (label: string, opts: { popup?: boolean } = {}) => {
    // Popup render trong portal ngoài landmark: quy tắc `region` không áp dụng cho nội dung nổi.
    const builder = new AxeBuilder({ page });
    await expect(page.locator('html')).toHaveAttribute('data-theme', st.theme); // đo đúng nền đang kiểm
    // Đo màu khi popup đã mở hẳn: giữa hiệu ứng mở, axe thấy màu pha với nền và báo sai tương phản.
    await page.evaluate(() =>
      Promise.all(
        document
          .getAnimations()
          .filter((a) => a.effect?.getComputedTiming().iterations !== Infinity)
          .map((a) => a.finished.catch(() => undefined)),
      ),
    );
    const r = await (opts.popup ? builder.disableRules(['region']) : builder).analyze();
    expect(r.violations.map((v) => `${label} ${v.id}: ${v.nodes.map((n) => n.target).join(',')}`)).toEqual([]);
  };
  for (const theme of ['light', 'dark'] as const) {
    st.theme = theme; // máy chủ và localStorage giống nhau, như người dùng thật
    await page.addInitScript((t) => localStorage.setItem('wk.theme', t), theme);
    await page.goto('/admin/iam?user=usr_4');
    await expect(page.getByRole('button', { name: /Thêm thao tác/ })).toBeVisible();
    await check(`${theme} user-detail`);
    await page.getByRole('button', { name: /Thêm thao tác/ }).click();
    await expect(page.getByRole('menuitem', { name: /Mở khoá/ })).toBeVisible();
    await check(`${theme} user-menu`, { popup: true });
    await page.keyboard.press('Escape');
    await page.goto('/admin/security?tab=sso');
    await expect(page.getByRole('button', { name: /Thêm ánh xạ/ })).toBeVisible();
    await check(`${theme} sso`);
    await page.getByRole('button', { name: /Thêm ánh xạ/ }).click();
    await expect(page.getByRole('dialog')).toBeVisible();
    await check(`${theme} sso-dialog`);
    await page.keyboard.press('Escape');
    await page.goto('/admin/security?tab=scim');
    await expect(page.getByRole('button', { name: /Tạo token SCIM/ })).toBeVisible();
    await check(`${theme} scim`);
    await page.goto('/session-expired');
    await expect(page.getByTestId('wk-page-session-expired')).toBeVisible();
    await check(`${theme} session-expired`);
  }
});
