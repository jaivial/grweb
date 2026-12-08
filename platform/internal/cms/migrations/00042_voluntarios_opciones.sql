-- +goose Up
-- /voluntarios editable desde el backoffice: qué roles se ofrecen en el formulario (toggle por puesto,
-- con el nuevo «montaje») y las tarjetas de «Qué te llevas». activo por defecto true: lo que ya había
-- sigue ofreciéndose; beneficios arranca vacío y el primer GET del backoffice siembra los de fábrica.
ALTER TABLE voluntario_puestos ADD COLUMN activo boolean NOT NULL DEFAULT true;

CREATE TABLE voluntario_beneficios (
    id             uuid PRIMARY KEY,
    competition_id uuid        NOT NULL,
    texto          text        NOT NULL,
    orden          integer     NOT NULL DEFAULT 0,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX voluntario_beneficios_comp ON voluntario_beneficios (competition_id, orden);

-- +goose Down
DROP TABLE voluntario_beneficios;
ALTER TABLE voluntario_puestos DROP COLUMN activo;
