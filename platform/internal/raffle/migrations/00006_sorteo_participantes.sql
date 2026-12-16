-- +goose Up
-- Sorteo presencial: participants added by hand at the venue (one per person who buys a cash ticket) and the
-- history of draws (winner name frozen at the moment of the draw, total participants, who ran it and when).
CREATE TABLE sorteo_participantes (
    id             uuid PRIMARY KEY,
    competition_id uuid        NOT NULL,
    nombre         text        NOT NULL CHECK (char_length(nombre) BETWEEN 1 AND 100),
    created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sorteo_participantes_comp_created ON sorteo_participantes (competition_id, created_at DESC, id DESC);

CREATE TABLE sorteo_resultados (
    id                 uuid PRIMARY KEY,
    competition_id     uuid        NOT NULL,
    participante_id    uuid        NOT NULL,
    participante_nombre text       NOT NULL,
    total              integer     NOT NULL CHECK (total >= 1),
    actor              text        NOT NULL,
    created_at         timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sorteo_resultados_comp_created ON sorteo_resultados (competition_id, created_at DESC);

-- +goose Down
DROP TABLE sorteo_resultados;
DROP TABLE sorteo_participantes;
