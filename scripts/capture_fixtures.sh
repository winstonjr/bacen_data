#!/usr/bin/env bash
# Capture real BCB responses as test fixtures for features/bacen_rss.
# Re-run whenever BCB changes a format. Requests are spaced 1s apart.
set -euo pipefail

BASE="https://www.bcb.gov.br"
OLINDA="https://olinda.bcb.gov.br/olinda/servico"
OUT="${1:-features/bacen_rss/adapter/output/testdata}"
UA="bacen-rss-sync/0.1 (fixture capture)"

mkdir -p "$OUT/atom" "$OUT/history" "$OUT/discovery"

fetch() { # fetch <url> <dest> [accept]
  local url="$1" dest="$2" accept="${3:-*/*}"
  local code
  code=$(curl -sSL --max-time 60 -A "$UA" -H "accept: $accept" -o "$dest" -w '%{http_code}' "$url")
  printf '%-4s %s\n' "$code" "$dest"
  sleep 1
}

# slug|path  (path exactly as published, incl. ?ano=)
FEEDS='cambio|/api/feed/sitebcb/sitefeeds/cambio
indicadoresselecionados|/api/feed/sitebcb/sitefeeds/indicadoresselecionados
sml|/api/feed/sitebcb/sitefeeds/sml
atosecomunicados|/api/feed/app/demaisnormativos/atosecomunicados?ano=2021
normativos|/api/feed/app/normativos/normativos?ano=2021
comunicadoscopom|/api/feed/sitebcb/sitefeeds/comunicadoscopom
notasimprensa|/api/feed/sitebcb/sitefeeds/notasImprensa?ano=2021
notastecnicas|/api/feed/sitebcb/sitefeeds/notastecnicas
noticias|/api/feed/sitebcb/sitefeeds/noticias?ano=2024
atascomef|/api/feed/sitebcb/sitefeeds/atascomef
atascopom|/api/feed/sitebcb/sitefeeds/atascopom
atascopat|/api/feed/sitebcb/sitefeeds/atascopat
blogdobc|/api/feed/sitebcb/sitefeeds/blogdobc
boletimderop|/api/feed/sitebcb/sitefeeds/boletimderop
boletimregional|/api/feed/sitebcb/sitefeeds/boletimregional
diarioeletronico|/api/feed/sitebcb/sitefeeds/diarioeletronico
ref|/api/feed/sitebcb/sitefeeds/ref
historicosetorexterno|/api/feed/sitebcb/sitefeeds/historicosetorexterno
historicomonetariascredito|/api/feed/sitebcb/sitefeeds/historicomonetariascredito
historicofiscais|/api/feed/sitebcb/sitefeeds/historicofiscais
historicomercadoaberto|/api/feed/sitebcb/sitefeeds/historicomercadoaberto
raint|/api/feed/sitebcb/sitefeeds/raint
relatorioeconomiabancaria|/api/feed/sitebcb/sitefeeds/relatorioeconomiabancaria
relatorioid|/api/feed/sitebcb/sitefeeds/relatorioid
ri|/api/feed/sitebcb/sitefeeds/ri
focus|/api/feed/sitebcb/sitefeeds/focus
relatorioeconofinancas|/api/feed/sitebcb/sitefeeds/relatorioeconofinancas
relatoriopoupanca|/api/feed/sitebcb/sitefeeds/relatoriopoupanca
resenhamercadoaberto|/api/feed/sitebcb/sitefeeds/resenhamercadoaberto'

echo "== discovery"
fetch "$BASE/api/paginasite/sitebcb/acessoinformacao/rss" "$OUT/discovery/rss_index.json" "application/json"

echo "== atom feeds"
while IFS='|' read -r slug path; do
  fetch "$BASE$path" "$OUT/atom/$slug.xml" "application/atom+xml"
done <<< "$FEEDS"

echo "== history samples"
fetch "$BASE/api/search/app/normativos/buscanormativos?querytext=ContentType:normativo%20AND%20contentSource:normativos&rowlimit=15&startrow=0&sortlist=Data1OWSDATE:descending" \
  "$OUT/history/normativos_search_page0.json" "application/json"
fetch "$BASE/api/search/app/normativos/buscanormativos?querytext=ContentType:normativo%20AND%20contentSource:normativos&rowlimit=15&startrow=0&sortlist=Data1OWSDATE:descending&refinementfilters=Data:range(datetime(1990-01-01),datetime(1990-12-31))" \
  "$OUT/history/normativos_search_1990.json" "application/json"
fetch "$BASE/api/servico/sitebcb/noticias?quantidade=20" "$OUT/history/servico_noticias.json" "application/json"
fetch "$BASE/api/servico/sitebcb/notasimprensa?quantidade=20" "$OUT/history/servico_notasimprensa.json" "application/json"
fetch "$BASE/api/servico/sitebcb/resenhamercadoaberto?quantidade=20" "$OUT/history/servico_resenhamercadoaberto.json" "application/json"
fetch "$OLINDA/PTAX/versao/v1/odata/CotacaoDolarPeriodo(dataInicial=@dataInicial,dataFinalCotacao=@dataFinalCotacao)?@dataInicial='11-01-2026'&@dataFinalCotacao='11-30-2026'&\$format=json" \
  "$OUT/history/ptax_usd_2026-11.json" "application/json"
fetch "$OLINDA/PTAX/versao/v1/odata/CotacaoMoedaPeriodo(moeda=@moeda,dataInicial=@dataInicial,dataFinalCotacao=@dataFinalCotacao)?@moeda='EUR'&@dataInicial='11-01-2026'&@dataFinalCotacao='11-30-2026'&\$format=json" \
  "$OUT/history/ptax_eur_2026-11.json" "application/json"
fetch "$OLINDA/PTAX/versao/v1/odata/CotacaoDolarPeriodo(dataInicial=@dataInicial,dataFinalCotacao=@dataFinalCotacao)?@dataInicial='01-01-1983'&@dataFinalCotacao='12-31-1983'&\$format=json" \
  "$OUT/history/ptax_usd_1983_empty.json" "application/json"
fetch "$OLINDA/SML/versao/v1/odata/" "$OUT/history/sml_service_index.json" "application/json"
fetch "$OLINDA/SML/versao/v1/odata/\$metadata" "$OUT/history/sml_metadata.xml" "application/xml"

echo "done -> $OUT"
