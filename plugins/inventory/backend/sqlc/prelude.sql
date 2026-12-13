-- Read by sqlc only (never run): objects the migrations assume exist because the framework creates them.
CREATE SCHEMA inventory;
-- The exported-views schema (R2); migrations.Up / pluginiso.Provision create it at run time.
CREATE SCHEMA inventory_api;
