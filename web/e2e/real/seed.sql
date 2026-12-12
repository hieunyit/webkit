-- Dữ liệu mồi cho E2E thật (chạy sau `server migrate` và `server create-admin`). Người dùng ở trạng thái đã mời/đang hoạt động/khoá.
INSERT INTO core.users(id, email, name, status, locale) VALUES
  ('01900000-0000-7000-8000-0000000e2e01', 'minh.anh@e2e.test', 'Nguyễn Minh Anh', 'active', 'vi'),
  ('01900000-0000-7000-8000-0000000e2e02', 'thu.ha@e2e.test', 'Lê Thu Hà', 'active', 'vi'),
  ('01900000-0000-7000-8000-0000000e2e03', 'bao.tran@e2e.test', 'Trần Quốc Bảo', 'active', 'vi'),
  ('01900000-0000-7000-8000-0000000e2e04', 'lan.vo@e2e.test', 'Võ Ngọc Lan', 'disabled', 'vi')
ON CONFLICT (email) DO NOTHING;

-- Tài nguyên của plugin inventory (luồng tắt/bật plugin: dữ liệu phải còn nguyên sau khi bật lại).
INSERT INTO inventory.resources(id, name, kind, status, owner_user_id, labels) VALUES
  ('01900000-0000-7000-8000-0000000e2ea1', 'e2e-db-chinh', 'database', 'active', '01900000-0000-7000-8000-0000000e2e01', '{"env":"prod"}')
ON CONFLICT (id) DO NOTHING;
