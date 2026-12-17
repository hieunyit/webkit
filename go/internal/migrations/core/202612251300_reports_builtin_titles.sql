-- +goose Up
-- The built-in "System Operations" dashboard named two widgets in English ("Accounts Overview", "Managed Resources").
-- Without a title a widget shows its dataset's localized title, so drop those two while they are still the seeded
-- text (an edited title is kept). Names and descriptions of built-in dashboards are localized by the web app.
UPDATE core.reports
SET definition = jsonb_set(definition, '{sources}', (
        SELECT jsonb_agg(CASE WHEN s->>'title' IN ('Accounts Overview', 'Managed Resources') THEN s - 'title' ELSE s END ORDER BY i)
        FROM jsonb_array_elements(definition->'sources') WITH ORDINALITY AS e(s, i)))
WHERE id = '01900000-0000-7000-8000-00000000a002' AND owner_user_id IS NULL
  AND jsonb_typeof(definition->'sources') = 'array'
  AND jsonb_path_exists(definition, '$.sources[*] ? (@.title == "Accounts Overview" || @.title == "Managed Resources")');

-- +goose Down
SELECT 1; -- the titles were display text only
