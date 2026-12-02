-- Generators: one model environment with parameters and a row of values
-- per environment made from it. The definition is JSON.
CREATE TABLE environment_generators (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL,
    data       TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE UNIQUE INDEX environment_generators_name ON environment_generators (name COLLATE NOCASE);
