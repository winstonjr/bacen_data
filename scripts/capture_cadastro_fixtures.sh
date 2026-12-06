#!/usr/bin/env bash
# Capture real BCB registry responses as test fixtures for features/bacen_cadastro.
# Re-run whenever BCB changes a format. Requests are spaced 1s apart.
#
# The repository is public: e-mail local parts in the spreadsheets are masked
# (length-preserving) by scripts/sanitize_cadastro_fixtures, which also re-reads
# every file and fails if a real-looking e-mail survives. JSON fixtures carry no
# e-mails (IF.data, BaaS and verified domains only hold institutions).
set -euo pipefail

SITE="https://www.bcb.gov.br"
SITEAPI="$SITE/api/servico/sitebcb"
FILES="$SITE/content/estabilidadefinanceira/relacao_instituicoes_funcionamento"
OLINDA="https://olinda.bcb.gov.br/olinda/servico"
GUID="65fec4aa-6e59-417f-818d-03896b8f134b"
ZIPS="${1:-features/bacen_cadastro/parse/testdata}"
JSON="${2:-features/bacen_cadastro/adapter/output/testdata}"
UA="bacen-rss-sync/0.1 (fixture capture)"
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

mkdir -p "$ZIPS" "$JSON"

fetch() { # fetch <dest> <url> [curl args...]
  local dest="$1" url="$2"; shift 2
  local code
  code=$(curl -sS -G --max-time 120 -A "$UA" -o "$dest" -w '%{http_code}' "$url" "$@")
  printf '%-4s %s\n' "$code" "$dest"
  [ "$code" = 200 ] || { echo "unexpected status $code for $url" >&2; exit 1; }
  sleep 1
}

# keep <file> <jq filter>: rewrite a JSON file through jq.
keep() { jq "$2" "$1" > "$1.tmp" && mv "$1.tmp" "$1"; }

# --- Unicad listing -----------------------------------------------------------
fetch "$JSON/conteudosite.json" "$SITEAPI/conteudosite" --data-urlencode "identificador=relacao_instituicoes_funcionamento"

for pasta in Bancos_comerciais-multiplos-caixa Bancos-investimentos-desenvolvimento-sociedade-corretoras \
             Cooperativas-de-credito Consorcios-adm Conglomerados; do
  f="$JSON/list_$pasta.json"
  fetch "$f" "$SITEAPI/Documentos/byListGuid" \
    --data-urlencode "tronco=estabilidadefinanceira" --data-urlencode "guidLista=$GUID" \
    --data-urlencode "ordem=DataDocumento desc" --data-urlencode "pasta=$pasta"
  keep "$f" '.conteudo |= .[0:3]'   # newest three files are enough
done

# --- Unicad files (folder/file) -----------------------------------------------
# Modern xlsx of every folder; old xls eras; the multi-sheet cooperativas file
# (stray "SCM" sheet first, 2012; 201111 is avoided because one e-mail there
# spans non-contiguous OLE sectors and cannot be masked in place); the old conglomerados header with Excel serial
# dates (2019); financial (2022) vs prudential (2026) conglomerados.
ZIPLIST='Bancos-investimentos-desenvolvimento-sociedade-corretoras/202610SOCIEDADES.zip
Bancos-investimentos-desenvolvimento-sociedade-corretoras/200709SOCIEDADES.zip
Bancos_comerciais-multiplos-caixa/202610BANCOS.zip
Bancos_comerciais-multiplos-caixa/200709BANCOS.zip
Cooperativas-de-credito/202610COOPERATIVAS.zip
Cooperativas-de-credito/201212COOPERATIVAS.zip
Consorcios-adm/202610ADMCONSORCIO.zip
Conglomerados/102026CONGLOMERADO.zip
Conglomerados/202212CONGLOMERADOS.zip
Conglomerados/201904CONGLOMERADOS.zip'

while read -r path; do
  fetch "$ZIPS/$(basename "$path")" "$FILES/$path"
done <<< "$ZIPLIST"

go run ./scripts/sanitize_cadastro_fixtures "$ZIPS"

# --- IF.data --------------------------------------------------------------------
f="$JSON/ifdata_cadastro_202606.json"
fetch "$f" "$OLINDA/IFDATA/versao/v1/odata/IfDataCadastro(AnoMes=202606)" --data-urlencode '$format=json'
# TMB, one row of each Situacao and the first rows (some with null Sr / SegmentoTb).
keep "$f" '.value |= ( [ .[] | select(.CodInst=="65815966") ]
                     + ( group_by(.Situacao) | map(.[0]) )
                     + [ .[] | select(.SegmentoTb==null) ][0:1]
                     + .[0:12] | unique_by(.CodInst) )'
fetch "$JSON/ifdata_cadastro_empty.json" "$OLINDA/IFDATA/versao/v1/odata/IfDataCadastro(AnoMes=202609)" --data-urlencode '$format=json'

# --- Olinda snapshots -------------------------------------------------------------
f="$JSON/baas.json"
fetch "$f" "$OLINDA/Instituicoes_em_funcionamento/versao/v1/odata/TomadoresDeServicosBaas()" --data-urlencode '$format=json'
keep "$f" '.value |= ( [ .[] | select(.DataFimVinculo != "AINDA VIGENTE") ][0:3] + [ .[] | select(.DataFimVinculo == "AINDA VIGENTE") ][0:7] )'
f="$JSON/dominios.json"
fetch "$f" "$OLINDA/Instituicoes_em_funcionamento/versao/v1/odata/DominiosVerificados" --data-urlencode '$format=json'
keep "$f" '.value |= ( group_by(.TIPO_DE_DOMINIO) | map(.[0:3]) | add )'

# --- Crédito do Trabalhador (MTE, gov.br) ------------------------------------------
# The live page and both Wayback captures, trimmed to a few rows by
# scripts/trim_ctrab_fixture (which also masks e-mail local parts in the free-text
# "canal" column and fails if one survives). The 2026-11 capture is kept gzipped,
# as web.archive.org serves it on id_ URLs.
CT_URL="https://www.gov.br/trabalho-e-emprego/pt-br/assuntos/credito-do-trabalhador/instituicoes-financeiras-habilitadas/instituicoes-habilitadas"
CT_ROWS="54.647.259/0001-58,27.214.112/0001-00,10.664.513/0001-50,15.124.464/0011-59,33.264.668/0002-86,62.144.175/0001-20,88.325.113/0001-08,05.331.882/0001-91,43.180.355/0001-12,05.351.887/0001-86"
CT_NAMES="321 SOCIEDADE,AGIBANK,BANCO MASTER,WILL FINANCEIRA,ZEMA,SAPIRANGA,BANCO BMG,BANCO PINE,MINUANO"
fetch "$TMP/ct_live.html" "$CT_URL"
go run ./scripts/trim_ctrab_fixture -in "$TMP/ct_live.html" -out "$ZIPS/ctrab_live.html" -keep "$CT_ROWS"
fetch "$TMP/ct_wb_v1.html" "https://web.archive.org/web/20250425201308id_/$CT_URL"
go run ./scripts/trim_ctrab_fixture -in "$TMP/ct_wb_v1.html" -out "$ZIPS/ctrab_wb_v1.html" -keep "$CT_NAMES"
fetch "$TMP/ct_wb_v2.raw" "https://web.archive.org/web/20261125041728id_/$CT_URL"
go run ./scripts/trim_ctrab_fixture -in "$TMP/ct_wb_v2.raw" -out "$ZIPS/ctrab_wb_v2.html.gz" -gzip -keep "$CT_ROWS"

# Final guard: no e-mail-looking string in the JSON fixtures.
if grep -RIl '[A-Za-z0-9._%+-]\+@[A-Za-z0-9.-]\+\.[A-Za-z]' "$JSON"; then
  echo "e-mail found in JSON fixtures" >&2; exit 1
fi
echo "done"
