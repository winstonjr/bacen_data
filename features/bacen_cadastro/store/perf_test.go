package store_test

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_cadastro/domain"
	"bacen/features/bacen_cadastro/parse"
	"bacen/features/bacen_cadastro/port/output"
	"bacen/features/bacen_cadastro/store"
	"bacen/features/shared/sqlite"
)

var pastaSource = map[string]string{}

func init() {
	for _, s := range domain.SeedSources() {
		if s.Pasta != "" {
			pastaSource[s.Pasta] = s.Name
		}
	}
}

// periodOf reads YYYYMM from "202610SOCIEDADES.zip" or the month-first
// "102026CONGLOMERADO.zip" (test only: the service takes the period from the listing).
func periodOf(name string) string {
	if len(name) < 6 {
		return ""
	}
	for _, r := range name[:6] {
		if r < '0' || r > '9' {
			return ""
		}
	}
	if name[:4] >= "1990" {
		return name[:6]
	}
	return name[2:6] + name[:2]
}

// TestPerf_FullLoad loads every Unicad ZIP under $BACEN_CAD_SWEEP (and the
// IF.data quarter JSONs matching $BACEN_CAD_IFDATA, a glob) into a fresh
// database, then checks that a lookup over the views stays under 50 ms (plan D5).
func TestPerf_FullLoad(t *testing.T) {
	dir := os.Getenv("BACEN_CAD_SWEEP")
	if dir == "" {
		t.Skip("set BACEN_CAD_SWEEP to a directory of Unicad ZIPs (one folder per pasta)")
	}
	ctx := context.Background()
	path := os.Getenv("BACEN_PERF_DB_OUT")
	if path == "" {
		path = filepath.Join(t.TempDir(), "perf.db")
	}
	db, err := sqlite.Open(ctx, path)
	require.NoError(t, err)
	defer db.Close()
	st := store.New(db)
	require.NoError(t, st.Migrate(ctx))
	_, err = st.SeedMissingSources(ctx, domain.SeedSources())
	require.NoError(t, err)
	run, err := st.StartRun(ctx, domain.RunKindBatch, time.Now())
	require.NoError(t, err)

	start := time.Now()
	files, rows := 0, 0
	require.NoError(t, filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(p) != ".zip" {
			return err
		}
		source := pastaSource[filepath.Base(filepath.Dir(p))]
		period := periodOf(d.Name())
		if source == "" || period == "" {
			return nil
		}
		z, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		f := output.FileSave{Source: source, Period: period, Item: domain.ListItem{URL: p, Name: d.Name(), Size: int64(len(z)), Period: period},
			Zip: z, SHA256: domain.BytesHash(z), ParserVersion: parse.Version, RunID: run, Now: time.Now()}
		var meta parse.Meta
		if source == domain.SourceUnicadConglomerado {
			f.Conglomerados, meta, err = parse.Conglomerados(z, period)
		} else {
			f.Sedes, meta, err = parse.Sedes(z)
		}
		f.Inner = meta.Entry
		if err != nil {
			f.ParseError = err.Error()
		}
		res, err := st.SaveFile(ctx, f)
		if err != nil {
			return err
		}
		files++
		rows += res.RowsInserted
		return nil
	}))
	t.Logf("loaded %d files, %d rows in %s", files, rows, time.Since(start).Round(time.Millisecond))

	if glob := os.Getenv("BACEN_CAD_IFDATA"); glob != "" {
		paths, _ := filepath.Glob(glob)
		for _, p := range paths {
			b, err := os.ReadFile(p)
			require.NoError(t, err)
			r, err := domain.DecodeIFData(b)
			require.NoError(t, err)
			if len(r) == 0 {
				continue
			}
			_, err = st.SaveQuarter(ctx, r[0].Data, r, run, time.Now())
			require.NoError(t, err)
			t.Logf("IF.data %s: %d rows", r[0].Data, len(r))
		}
	}

	for _, raiz := range []string{tmb, "00000000", "60746948", "00068987", "99999999"} {
		t0 := time.Now()
		in, names, err := st.Lookup(ctx, raiz)
		took := time.Since(t0)
		require.NoError(t, err)
		nome := ""
		if in != nil {
			nome = in.Nome
		}
		t.Logf("lookup %s: %s, %q, %d names", raiz, took.Round(time.Microsecond), nome, len(names))
		assert.Less(t, took, 50*time.Millisecond, raiz)
	}
	t0 := time.Now()
	var n int
	require.NoError(t, db.Read.QueryRowContext(ctx, `SELECT COUNT(*) FROM cad_instituicao`).Scan(&n))
	t.Logf("full cad_instituicao scan: %d rows in %s", n, time.Since(t0).Round(time.Millisecond))
}
