-- Read by sqlc only (never run): objects the migrations assume exist because the framework creates them.
CREATE SCHEMA inventory;
CREATE SCHEMA core;
CREATE TABLE core.users (id uuid PRIMARY KEY);
