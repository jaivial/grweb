-- +goose Up
-- Vínculo sorteo ↔ items: los items ligados a un sorteo se asignan automáticamente a su ganador cuando se sortea.
CREATE TABLE sorteo_items (
    id             uuid PRIMARY KEY,
    competition_id uuid        NOT NULL,
    sorteo_id      uuid        NOT NULL REFERENCES sorteos (id) ON DELETE CASCADE,
    item_id        uuid        NOT NULL REFERENCES rifa_items (id) ON DELETE CASCADE,
    created_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (sorteo_id, item_id)
);
CREATE INDEX sorteo_items_sorteo ON sorteo_items (sorteo_id);

-- +goose Down
DROP TABLE sorteo_items;
