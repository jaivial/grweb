-- +goose Up
-- Recordatorio del horario al atleta 24 h y 12 h antes de su inicio: uno por atleta, hora de inicio y aviso (un
-- cambio de horario vuelve a avisar).
CREATE TABLE avisos_recordatorio (
    atleta_id   uuid        NOT NULL REFERENCES atletas (id) ON DELETE CASCADE,
    hora_inicio timestamptz NOT NULL,
    horas       integer     NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (atleta_id, hora_inicio, horas)
);

-- +goose Down
DROP TABLE avisos_recordatorio;
