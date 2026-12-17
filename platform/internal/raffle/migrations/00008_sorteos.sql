-- +goose Up
-- Sorteos (workspaces) del sorteo presencial: cada sorteo tiene sus propios participantes y sus propios ganadores, así
-- que una competición puede sortear varias veces (tiras de rifa de 500 números: el sorteo 2 empieza donde acabó el 1).
-- Solo expand: las columnas quedan nullables y el código anterior (que no manda sorteoId) sigue funcionando durante
-- el solape blue/green; el NOT NULL es para un release posterior.
CREATE TABLE sorteos (
    id             uuid PRIMARY KEY,
    competition_id uuid        NOT NULL,
    nombre         text        NOT NULL CHECK (char_length(nombre) BETWEEN 1 AND 60),
    orden          integer     NOT NULL CHECK (orden >= 1),
    created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX sorteos_comp_orden ON sorteos (competition_id, orden);

ALTER TABLE sorteo_participantes ADD COLUMN sorteo_id uuid REFERENCES sorteos (id) ON DELETE CASCADE;
ALTER TABLE sorteo_resultados ADD COLUMN sorteo_id uuid REFERENCES sorteos (id) ON DELETE CASCADE;

-- Un «Sorteo 1» por competición que ya tiene participantes o resultados: lo que hay hoy pasa a ser su primer sorteo.
INSERT INTO sorteos (id, competition_id, nombre, orden)
SELECT gen_random_uuid(), competition_id, 'Sorteo 1', 1
FROM (
    SELECT competition_id FROM sorteo_participantes
    UNION
    SELECT competition_id FROM sorteo_resultados
) c;

UPDATE sorteo_participantes p SET sorteo_id = s.id FROM sorteos s WHERE s.competition_id = p.competition_id AND s.orden = 1;
UPDATE sorteo_resultados r SET sorteo_id = s.id FROM sorteos s WHERE s.competition_id = r.competition_id AND s.orden = 1;

CREATE INDEX sorteo_participantes_sorteo_orden ON sorteo_participantes (sorteo_id, created_at DESC, id DESC);
CREATE INDEX sorteo_resultados_sorteo_created ON sorteo_resultados (sorteo_id, created_at DESC, id DESC);

-- +goose Down
DROP INDEX sorteo_resultados_sorteo_created;
DROP INDEX sorteo_participantes_sorteo_orden;
ALTER TABLE sorteo_resultados DROP COLUMN sorteo_id;
ALTER TABLE sorteo_participantes DROP COLUMN sorteo_id;
DROP TABLE sorteos;
