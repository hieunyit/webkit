-- name: users_page.first_page
-- class: directory keyset pagination
-- role: corebench
-- concurrency: yes
-- same-as: ref.users_page.first_page
-- note: core_api.users_page (PR-07): the first page of the directory in (folded name, id) order.
SELECT id, name, status, created_at FROM core_api.users_page(NULL, NULL, 50);
