-- +goose Up
-- «Total previo» de la hoja AEP para la porra: manda sobre el total que el atleta declaró en su perfil
-- (hay perfiles vacíos o imprecisos). Solo da forma a las semillas (cuotas base) de los mercados
-- abiertos: las apuestas siguen moviendo las cuotas por encima de esta base.
CREATE TABLE mercados_previos (
    competition_id uuid         NOT NULL,
    atleta_id      uuid         NOT NULL,
    total          numeric(6,2) NOT NULL CHECK (total > 0),
    created_at     timestamptz  NOT NULL DEFAULT now(),
    updated_at     timestamptz  NOT NULL DEFAULT now(),
    PRIMARY KEY (competition_id, atleta_id)
);

-- +goose Down
DROP TABLE mercados_previos;
