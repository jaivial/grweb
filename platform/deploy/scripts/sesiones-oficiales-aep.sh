#!/usr/bin/env bash
# sesiones-oficiales-aep.sh <qa|prod> <slug-competicion> <url-página-aep> — carga las sesiones oficiales de la AEP
# (la lista de pesaje en PDF enlazada en la página de la competición en powerliftingspain.es) en
# grcup_openlifter.sesiones_oficiales. Idempotente: sustituye las filas de la competición. Necesita pdftotext.
#   deploy/scripts/sesiones-oficiales-aep.sh prod grcup https://powerliftingspain.es/aep-2-gr-strength-cup-ii-almussafes-valencia-2026/
set -euo pipefail
ENTORNO=${1:?entorno}; SLUG=${2:?slug}; PAGINA=${3:?url}
KRAKEN="${KRAKEN:-kraken}"
case "$ENTORNO" in prod) NS=grcup ;; qa) NS=grcup-qa ;; *) echo "entorno: qa|prod" >&2; exit 2 ;; esac
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
pdf=$(curl -fsSL "$PAGINA" | grep -oiE 'href="[^"]+[Pp]esaje[^"]*\.pdf"' | head -1 | sed -E 's/^href="|"$//g')
[ -n "$pdf" ] || { echo "✗ no hay PDF de pesaje en $PAGINA" >&2; exit 1; }
echo "→ $pdf"
curl -fsSL "$pdf" -o "$tmp/pesaje.pdf"
pdftotext -layout "$tmp/pesaje.pdf" "$tmp/pesaje.txt"
psqlk() { ssh "$KRAKEN" "sudo k3s kubectl -n $NS exec -i postgres-0 -- psql -U postgres -v ON_ERROR_STOP=1 -At $*"; }
CID=$(psqlk -d grcup_competition -c "\"SELECT id FROM competiciones WHERE slug = '$SLUG'\"" </dev/null)
[ -n "$CID" ] || { echo "✗ competición $SLUG no encontrada" >&2; exit 1; }
python3 - "$tmp/pesaje.txt" "$CID" > "$tmp/carga.sql" <<'PY'
import re, sys, uuid
txt, cid = open(sys.argv[1], encoding='utf-8').read(), sys.argv[2]
MESES = {'enero':1,'febrero':2,'marzo':3,'abril':4,'mayo':5,'junio':6,'julio':7,'agosto':8,'septiembre':9,'octubre':10,'noviembre':11,'diciembre':12}
q = lambda s: "'" + s.replace("'", "''") + "'"
nivel = fecha = inicio = None; sesion = grupo = 0; filas = []
for l in txt.splitlines():
    if m := re.search(r'^\s*AEP\s*([23])\s*-', l): nivel = 'aep' + m.group(1)
    if m := re.search(r'(\d{1,2}) de (\w+) de (\d{4})', l): fecha = f"{m.group(3)}-{MESES[m.group(2).lower()]:02d}-{int(m.group(1)):02d}"
    if m := re.search(r'SESI[ÓO]N\s*(\d+)', l): sesion = int(m.group(1))
    if m := re.search(r'Inicio\s*(\d{1,2}):(\d{2})', l): inicio = f"{fecha} {int(m.group(1)):02d}:{m.group(2)}"
    if m := re.search(r'GRUPO\s*(\d+)', l): grupo = int(m.group(1))
    if m := re.match(r'^\s*(\d{3,4})\s+(.+?)\s{2,}(.+?)\s{2,}(\S+)\s*$', l):
        filas.append((nivel, sesion, grupo, int(m.group(1)), m.group(2).strip(), m.group(3).strip(), m.group(4), inicio))
assert filas and all(f[0] and f[7] for f in filas), 'PDF sin sesiones legibles'
print('BEGIN;')
print(f"DELETE FROM sesiones_oficiales WHERE competition_id = '{cid}';")
for n, s, g, o, nom, club, cat, ini in filas:
    print(f"INSERT INTO sesiones_oficiales (id, competition_id, nivel, sesion, grupo, orden, nombre, club, categoria, inicio) VALUES "
          f"('{uuid.uuid4()}', '{cid}', '{n}', {s}, {g}, {o}, {q(nom)}, {q(club)}, {q(cat)}, ({q(ini)}::timestamp AT TIME ZONE 'Europe/Madrid'));")
print("SELECT nivel || ' · sesión ' || sesion || ': ' || count(*) FROM sesiones_oficiales WHERE competition_id = '" + cid + "' GROUP BY nivel, sesion ORDER BY sesion;")
print('COMMIT;')
PY
psqlk -d grcup_openlifter < "$tmp/carga.sql"
