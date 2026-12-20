-- +goose Up
CREATE TABLE sorteo_resultado_premios (
    resultado_id uuid NOT NULL REFERENCES sorteo_resultados(id) ON DELETE CASCADE,
    item_id uuid NOT NULL REFERENCES rifa_items(id) ON DELETE CASCADE,
    nota text,
    PRIMARY KEY (resultado_id, item_id)
);
CREATE INDEX sorteo_resultado_premios_item ON sorteo_resultado_premios (item_id);

-- Only migrate legacy assignments that identify one result unambiguously.
INSERT INTO sorteo_resultado_premios (resultado_id, item_id, nota)
SELECT r.id, i.id, i.ganador_nota
FROM rifa_items i JOIN sorteo_resultados r
  ON r.competition_id = i.competition_id AND r.participante_nombre = i.ganador_boleto
WHERE r.sorteo_id IS NOT NULL AND NOT EXISTS (
    SELECT 1 FROM sorteo_resultados otro
    WHERE otro.competition_id = r.competition_id AND otro.participante_nombre = r.participante_nombre AND otro.id <> r.id
);

-- +goose Down
DROP TABLE sorteo_resultado_premios;
