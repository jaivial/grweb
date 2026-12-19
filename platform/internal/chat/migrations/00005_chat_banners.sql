-- +goose Up
-- Apariciones de banners del patrocinio ya mostradas en la sala: el historial las reconstruye intercaladas por
-- su momento sin que sean mensajes de chat (no participan de moderación, reportes ni recuentos). El id es el
-- de la entrada del stream de la sala (dedupe con el directo y orden cronológico con los mensajes).
CREATE TABLE IF NOT EXISTS banners (
    id               text       NOT NULL,
    competition_id   uuid       NOT NULL,
    dia              date       NOT NULL,
    banner_id        text       NOT NULL DEFAULT '',
    patrocinador     text       NOT NULL DEFAULT '',
    imagen_url       text       NOT NULL DEFAULT '',
    imagen_movil_url text       NOT NULL DEFAULT '',
    clic_url         text       NOT NULL DEFAULT '',
    tier             text       NOT NULL DEFAULT '',
    created_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (competition_id, dia, id)
);

-- +goose Down
DROP TABLE IF EXISTS banners;
