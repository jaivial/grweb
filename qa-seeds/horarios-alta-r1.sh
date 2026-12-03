#!/usr/bin/env bash
# QA «horarios · un alta aprobada se coloca en su grupo» — fixtures idempotentes de la ronda 1 en las bases DEV
# locales (contenedores grcup-infra-postgres-1). No toca producción.
#
#   ./qa-seeds/horarios-alta-r1.sh
#
# Deja cuatro casos listos para aprobar desde «Atletas › Solicitudes» del backoffice:
#   A · alta aep2 · M · -93  → SÍ tiene grupo (la sesión del -93 masculino) → se coloca y avisa (email + WhatsApp).
#   B · alta aep2 · M · -59  → no hay grupo de esa categoría → queda «sin sesión» y no se avisa de ningún horario.
#   C · handling pendiente de un atleta sin sesión (aep2 · M · -93) → aprobar NO debe colocarlo.
#   D · cambio de perfil pendiente de un atleta sin sesión (aep2 · M · -93) → aprobar NO debe colocarlo.
set -Eeuo pipefail

CID=01a1dc27-6fe0-7a92-8399-b9a3a0f77f0e # grcup (GRS Cup 2)
M="docker exec -i grcup-infra-postgres-1 psql -v ON_ERROR_STOP=1 -U postgres"
IDS_C_D="'0190a000-0000-4000-8000-0000000000c1', '0190a000-0000-4000-8000-0000000000d1'"

# Atletas que dejó la ronda anterior (el alta crea el suyo con un id nuevo): sus filas del planificador se borran sin
# una clave foránea que las alcance.
VIEJOS=$($M -d grcup_athletes -Atc "SELECT string_agg(quote_literal(id::text), ',') FROM atletas
  WHERE competition_id = '$CID' AND (email::text LIKE 'qa.horario.%' OR id IN ($IDS_C_D))")
if [ -n "$VIEJOS" ]; then
  $M -d grcup_schedule -q -c "DELETE FROM sesion_atletas WHERE atleta_id IN ($VIEJOS)"
fi

$M -d grcup_athletes -q <<SQL
BEGIN;
-- Los dos niveles están al completo: sin plazas el alta no se puede aprobar.
UPDATE alta_cupos SET plazas = 62 WHERE competition_id = '$CID' AND prueba = 'aep2';

-- Repetible: fuera los atletas y las solicitudes que creó (o aprobó) la ronda anterior.
DELETE FROM atletas WHERE competition_id = '$CID'
  AND (email::text LIKE 'qa.horario.%' OR email::text LIKE 'qa.handling.%' OR email::text LIKE 'qa.cambio%' OR id IN ($IDS_C_D));
DELETE FROM solicitudes_atleta WHERE competition_id = '$CID'
  AND (email::text LIKE 'qa.horario.%' OR email::text LIKE 'qa.handling.%' OR email::text LIKE 'qa.cambio%'
       OR id IN ('0190a000-0000-4000-8000-0000000000c2', '0190a000-0000-4000-8000-0000000000d2'));

-- Caso A · alta con grupo (aep2 · M · -93).
INSERT INTO solicitudes_atleta (id, competition_id, tipo, nombre, apellidos, email, telefono, sexo, estado, prueba, categoria, es_menor)
VALUES ('0190a000-0000-4000-8000-0000000000a1', '$CID', 'alta', 'QA', 'Horario Con Grupo', 'qa.horario.grupo@example.com',
        '+34 600 000 111', 'M', 'pendiente', 'aep2', '-93', false);

-- Caso B · alta sin grupo (aep2 · M · -59: ninguna sesión del borrador tiene esa categoría).
INSERT INTO solicitudes_atleta (id, competition_id, tipo, nombre, apellidos, email, telefono, sexo, estado, prueba, categoria, es_menor)
VALUES ('0190a000-0000-4000-8000-0000000000b1', '$CID', 'alta', 'QA', 'Horario Sin Grupo', 'qa.horario.singrupo@example.com',
        '+34 600 000 222', 'M', 'pendiente', 'aep2', '-59', false);

-- Casos C y D · dos atletas confirmados SIN sesión cuya categoría sí tiene grupo: si una aprobación de handling o de
-- cambio de perfil los colocara, se vería en el planificador.
INSERT INTO atletas (id, competition_id, nombre, apellidos, email, telefono, sexo, categoria, division, club, ciudad, estado, origen, prueba)
VALUES ('0190a000-0000-4000-8000-0000000000c1', '$CID', 'QA', 'Handling Sin Sesion', 'qa.handling@example.com', '+34 600 000 333', 'M', '-93', 'open', 'QA Horarios', 'Valencia', 'confirmado', 'manual', 'aep2'),
       ('0190a000-0000-4000-8000-0000000000d1', '$CID', 'QA', 'Cambio Sin Sesion', 'qa.cambio@example.com', '+34 600 000 444', 'M', '-93', 'open', 'QA Horarios', 'Valencia', 'confirmado', 'manual', 'aep2');
INSERT INTO perfiles (atleta_id, competition_id, slug)
VALUES ('0190a000-0000-4000-8000-0000000000c1', '$CID', 'qa-handling-sin-sesion'),
       ('0190a000-0000-4000-8000-0000000000d1', '$CID', 'qa-cambio-sin-sesion')
ON CONFLICT (atleta_id) DO NOTHING;

-- Caso C · solicitud de handling viva del atleta.
INSERT INTO solicitudes_atleta (id, competition_id, tipo, match_atleta_id, match_tipo, nombre, apellidos, email, telefono, sexo, estado)
VALUES ('0190a000-0000-4000-8000-0000000000c2', '$CID', 'handling', '0190a000-0000-4000-8000-0000000000c1', 'manual', 'QA', 'Handling Sin Sesion',
        'qa.handling@example.com', '+34 600 000 333', 'M', 'pendiente');

-- Caso D · cambio de perfil en revisión (solo el club).
INSERT INTO solicitudes_atleta (id, competition_id, tipo, cambios, match_atleta_id, match_tipo, nombre, apellidos, email, telefono, sexo, estado)
VALUES ('0190a000-0000-4000-8000-0000000000d2', '$CID', 'cambio_perfil',
        '{"claves":["club"],"antes":{"club":"QA Horarios"},"despues":{"club":"QA Club Aprobado"}}',
        '0190a000-0000-4000-8000-0000000000d1', 'manual', 'QA', 'Cambio Sin Sesion', 'qa.cambio@example.com', '+34 600 000 444', 'M', 'pendiente');
COMMIT;
SQL

$M -d grcup_athletes -Atc "SELECT tipo, estado, nombre, apellidos, prueba, categoria FROM solicitudes_atleta
  WHERE competition_id = '$CID' AND estado = 'pendiente' ORDER BY tipo, nombre"
