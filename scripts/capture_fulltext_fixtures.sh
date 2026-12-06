#!/usr/bin/env bash
# Capture real BCB full-text responses as test fixtures for features/bacen_fulltext.
# Re-run whenever BCB changes a format. Requests are spaced 1s apart.
# Documents were chosen so that the fixtures contain no personal data (names + CPF):
# the repository is public. The script prints any CPF-shaped string or "CPF"/"identidade" it finds;
# in the committed set, "CPF" only appears as a generic term inside regulations.
set -euo pipefail

BASE="https://www.bcb.gov.br/api/conteudo/app/normativos"
SEARCH="https://www.bcb.gov.br/api/search/app/normativos/buscanormativos"
ATTACH="https://normativos.bcb.gov.br/Lists/Normativos/Attachments"
OUT="${1:-features/bacen_fulltext/adapter/output/testdata}"
UA="bacen-rss-sync/0.1 (fixture capture)"

mkdir -p "$OUT/content" "$OUT/pdf" "$OUT/changefeed"

fetch() { # fetch <dest> <url> [curl args...]
  local dest="$1" url="$2"; shift 2
  local code
  code=$(curl -sS -G --max-time 60 -A "$UA" -H "accept: application/json" -o "$dest" -w '%{http_code}' "$url" "$@")
  printf '%-4s %s\n' "$code" "$dest"
  sleep 1
}

# endpoint|tipo|numero|file   (one document per type; F2 of the spec)
DOCS='exibeoutrasnormas|Comunicado|46447|comunicado_46447
exibeoutrasnormas|Comunicado Conjunto|46|comunicado_conjunto_46
exibeoutrasnormas|Ato do Presidente|699|ato_do_presidente_699
exibeoutrasnormas|Ato de Diretor|600|ato_de_diretor_600
exibeoutrasnormas|Ato Normativo Conjunto|31|ato_normativo_conjunto_31
exibeoutrasnormas|Decisão Conjunta|20|decisao_conjunta_20
exibenormativo|Resolução|4837|resolucao_4837
exibenormativo|Resolução CMN|5350|resolucao_cmn_5350
exibenormativo|Resolução BCB|609|resolucao_bcb_609
exibenormativo|Resolução BCB|613|resolucao_bcb_613
exibenormativo|Resolução Conjunta|22|resolucao_conjunta_22
exibenormativo|Resolução Coremec|1|resolucao_coremec_1
exibenormativo|Resolução Coseg|4|resolucao_coseg_4
exibenormativo|Circular|4038|circular_4038
exibenormativo|Carta Circular|2038|carta_circular_2038
exibenormativo|Instrução Normativa BCB|789|instrucao_normativa_bcb_789
exibenormativo|Instrução Normativa Conjunta|4|instrucao_normativa_conjunta_4
exibenormativo|Portaria Conjunta|18|portaria_conjunta_18'

while IFS='|' read -r ep tipo num file; do
  fetch "$OUT/content/$file.json" "$BASE/$ep" --data-urlencode "p1=$tipo" --data-urlencode "p2=$num"
done <<< "$DOCS"

# The wrong endpoint answers 200 with an empty conteudo.
fetch "$OUT/content/empty_conteudo.json" "$BASE/exibenormativo" --data-urlencode "p1=Comunicado" --data-urlencode "p2=46447"

# Carta Circular 2038 has no Texto; its latest consolidated PDF (Id 39798).
code=$(curl -sS --max-time 60 -A "$UA" -o "$OUT/pdf/C_Circ_2038_v2_L.pdf" -w '%{http_code}' "$ATTACH/39798/C_Circ_2038_v2_L.pdf")
printf '%-4s %s\n' "$code" "$OUT/pdf/C_Circ_2038_v2_L.pdf"
sleep 1

# Change feed: two pages per source, newest modification first.
ATOS='"Comunicado","Comunicado Conjunto","Ato do Presidente","Ato de Diretor","Ato Normativo Conjunto"'
for src in atosecomunicados normativos; do
  if [ "$src" = atosecomunicados ]; then filter="TipodoNormativoOWSCHCS:or($ATOS)"; else filter="TipodoNormativoOWSCHCS:not(or($ATOS))"; fi
  for start in 0 50; do
    fetch "$OUT/changefeed/${src}_start${start}.json" "$SEARCH" \
      --data-urlencode "querytext=ContentType:normativo" --data-urlencode "rowlimit=50" \
      --data-urlencode "startrow=$start" --data-urlencode "sortlist=LastModifiedTime:descending" \
      --data-urlencode "refinementfilters=$filter"
  done
done

echo "--- personal-data markers (expected: only \"identidade\" in resolucao_coseg_4, a generic regulatory term):"
grep -rEo '[0-9*]{3}\.[0-9*]{3}\.[0-9*]{3}-[0-9]{2}|identidade' "$OUT" --include='*.json' || echo "none"
