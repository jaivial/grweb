-- +goose Up
-- Groups inside a session (Instagram schedule «Sesión 2 · AEP 2 — Grupo 3 · Hombres −105, −120, +120»): each group lists
-- the weight classes per sex it takes. Athletes are placed automatically: an athlete goes to the group whose session has
-- their AEP level and whose classes include their sex + weight class (no drag and drop). Numbers («Sesión 5», «Grupo 9»)
-- are not stored: they follow the order of the sessions (day, time) and of the groups inside each session.
CREATE TABLE grupos (
    id             uuid PRIMARY KEY,
    competition_id uuid        NOT NULL,
    sesion_id      uuid        NOT NULL REFERENCES sesiones (id) ON DELETE CASCADE,
    orden          integer     NOT NULL DEFAULT 1,
    categorias_f   text[]      NOT NULL DEFAULT '{}',
    categorias_m   text[]      NOT NULL DEFAULT '{}',
    nota           text        NOT NULL DEFAULT '',
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX grupos_sesion ON grupos (competition_id, sesion_id, orden);

-- Group of the athlete inside its session (NULL: placed by hand / by «Generar», outside any group).
ALTER TABLE sesion_atletas ADD COLUMN grupo_id uuid REFERENCES grupos (id) ON DELETE SET NULL;

-- +goose Down
ALTER TABLE sesion_atletas DROP COLUMN grupo_id;
DROP TABLE grupos;
