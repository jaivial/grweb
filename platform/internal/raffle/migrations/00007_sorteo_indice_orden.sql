-- +goose Up
-- Match the stable sort used by the wheel preview and the random OFFSET.
CREATE INDEX sorteo_participantes_comp_orden ON sorteo_participantes (competition_id, created_at DESC, id DESC);

-- +goose Down
DROP INDEX sorteo_participantes_comp_orden;
