-- +goose Up
-- Blue/green overlap: the previous release inserts participants and results without sorteo_id. Fill it with the first
-- sorteo of the competition (creating «Sorteo 1» if missing) so its writes stay visible to the new release, which
-- filters by sorteo_id. The new release always sets sorteo_id itself, so the trigger only acts on NULL.
CREATE FUNCTION sorteo_por_defecto() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.sorteo_id IS NULL THEN
        SELECT s.id INTO NEW.sorteo_id FROM sorteos s
        WHERE s.competition_id = NEW.competition_id ORDER BY s.orden LIMIT 1;
        IF NEW.sorteo_id IS NULL THEN
            INSERT INTO sorteos (id, competition_id, nombre, orden)
            VALUES (gen_random_uuid(), NEW.competition_id, 'Sorteo 1', 1)
            ON CONFLICT (competition_id, orden) DO UPDATE SET nombre = sorteos.nombre
            RETURNING id INTO NEW.sorteo_id;
        END IF;
    END IF;
    RETURN NEW;
END $$;

CREATE TRIGGER sorteo_participantes_por_defecto BEFORE INSERT ON sorteo_participantes
    FOR EACH ROW EXECUTE FUNCTION sorteo_por_defecto();
CREATE TRIGGER sorteo_resultados_por_defecto BEFORE INSERT ON sorteo_resultados
    FOR EACH ROW EXECUTE FUNCTION sorteo_por_defecto();

-- Un número de boleto de 4 dígitos no se repite dentro del mismo sorteo: dos inyecciones a la vez del mismo rango
-- no duplican participantes (el INSERT de la inyección usa ON CONFLICT DO NOTHING). Los nombres libres siguen
-- admitiendo repetidos.
CREATE UNIQUE INDEX sorteo_participantes_boleto_unico ON sorteo_participantes (sorteo_id, nombre)
    WHERE nombre ~ '^[0-9]{4}$';

-- +goose Down
DROP INDEX sorteo_participantes_boleto_unico;
DROP TRIGGER sorteo_resultados_por_defecto ON sorteo_resultados;
DROP TRIGGER sorteo_participantes_por_defecto ON sorteo_participantes;
DROP FUNCTION sorteo_por_defecto();
