-- +goose Up
-- Sesiones oficiales de la AEP (listas de pesaje publicadas en powerliftingspain.es): cada levantador con su nivel,
-- sesión, grupo, orden e inicio. Las carga deploy/scripts/sesiones-oficiales-aep.sh.
CREATE TABLE sesiones_oficiales (
    id             uuid        PRIMARY KEY,
    competition_id uuid        NOT NULL,
    nivel          text        NOT NULL CHECK (nivel IN ('aep2', 'aep3')),
    sesion         integer     NOT NULL,
    grupo          integer     NOT NULL,
    orden          integer     NOT NULL,
    nombre         text        NOT NULL,
    club           text        NOT NULL DEFAULT '',
    categoria      text        NOT NULL DEFAULT '',
    inicio         timestamptz NOT NULL,
    UNIQUE (competition_id, nivel, orden)
);

-- La fila oficial de cada entrada de la mesa que no tiene atleta de GR Cup (por nombre exacto o por la IA).
-- oficial_id NULL: se buscó y no se encontró (se reintenta pasada una hora).
CREATE TABLE entradas_oficiales (
    competition_id uuid        NOT NULL,
    mesa           text        NOT NULL,
    entry_id       integer     NOT NULL,
    nombre         text        NOT NULL,
    oficial_id     uuid        REFERENCES sesiones_oficiales (id) ON DELETE CASCADE,
    metodo         text        NOT NULL DEFAULT '',
    confianza      real        NOT NULL DEFAULT 0,
    created_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (competition_id, mesa, entry_id)
);

-- «padron»: entrada sin atleta de GR Cup, vinculada a su fila del padrón AEP (no se revisa a mano).
ALTER TABLE entradas DROP CONSTRAINT IF EXISTS entradas_vinculo_check;
ALTER TABLE entradas ADD CONSTRAINT entradas_vinculo_check CHECK (vinculo IN ('auto', 'confirmado', 'sugerido', 'sin_coincidencia', 'ignorado', 'padron'));

-- +goose Down
UPDATE entradas SET vinculo = 'sin_coincidencia' WHERE vinculo = 'padron';
ALTER TABLE entradas DROP CONSTRAINT IF EXISTS entradas_vinculo_check;
ALTER TABLE entradas ADD CONSTRAINT entradas_vinculo_check CHECK (vinculo IN ('auto', 'confirmado', 'sugerido', 'sin_coincidencia', 'ignorado'));
DROP TABLE entradas_oficiales;
DROP TABLE sesiones_oficiales;
