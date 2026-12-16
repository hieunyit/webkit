-- +goose Up
-- Built-in 12-column interactive executive dashboard combining KPI tiles, area/donut/bar charts, and an audit table.
INSERT INTO reports.reports (id, name, description, owner_user_id, is_shared, definition, created_at, updated_at)
VALUES (
    '01900000-0000-7000-8000-00000000a002',
    'System Operations Dashboard',
    'Interactive executive overview combining KPI metrics, sign-in trends, asset breakdown, and recent audit activity.',
    NULL,
    true,
    '{
      "chart": "bar",
      "range_days": 30,
      "sources": [
        {
          "dataset_id": "core.users_by_status",
          "title": "Accounts Overview",
          "chart": "kpi",
          "layout": {"col": 1, "row": 1, "w": 3, "h": 1},
          "query": {"metrics": ["count"], "group_by": ["status"]}
        },
        {
          "dataset_id": "inventory.resources",
          "title": "Managed Resources",
          "chart": "kpi",
          "layout": {"col": 4, "row": 1, "w": 3, "h": 1},
          "query": {"metrics": ["count"], "group_by": ["kind"]}
        },
        {
          "dataset_id": "core.plugins",
          "chart": "kpi",
          "layout": {"col": 7, "row": 1, "w": 3, "h": 1},
          "query": {"metrics": ["count"], "group_by": ["state"]}
        },
        {
          "dataset_id": "core.jobs",
          "chart": "kpi",
          "layout": {"col": 10, "row": 1, "w": 3, "h": 1},
          "query": {"metrics": ["count"], "group_by": ["state"]}
        },
        {
          "dataset_id": "core.logins_daily",
          "chart": "area",
          "layout": {"col": 1, "row": 2, "w": 8, "h": 2},
          "query": {"metrics": ["count"], "group_by": ["day"]}
        },
        {
          "dataset_id": "core.users_by_status",
          "chart": "donut",
          "layout": {"col": 9, "row": 2, "w": 4, "h": 2},
          "query": {"metrics": ["count"], "group_by": ["status"]}
        },
        {
          "dataset_id": "inventory.resources",
          "chart": "bar",
          "layout": {"col": 1, "row": 4, "w": 5, "h": 2},
          "query": {"metrics": ["count"], "group_by": ["kind"]}
        },
        {
          "dataset_id": "core.audit_daily",
          "chart": "table",
          "layout": {"col": 6, "row": 4, "w": 7, "h": 2},
          "query": {"metrics": ["count"], "group_by": ["module", "result"], "order_by": [{"field": "count", "is_desc": true}], "limit": 50}
        }
      ]
    }'::jsonb,
    now() + interval '1 second',
    now() + interval '1 second'
)
ON CONFLICT (id) DO NOTHING;

-- +goose Down
DELETE FROM reports.reports WHERE id = '01900000-0000-7000-8000-00000000a002';
