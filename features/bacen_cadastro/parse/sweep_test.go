package parse

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"bacen/features/bacen_cadastro/domain"
)

// TestSweep parses every Unicad ZIP under $BACEN_CAD_SWEEP (one folder per
// pasta, as downloaded) and reports failures and data-quality counts. It runs
// locally over the full download and is skipped in CI (plan C4):
//
//	BACEN_CAD_SWEEP=/path/to/all go test ./features/bacen_cadastro/parse -run TestSweep -v
func TestSweep(t *testing.T) {
	dir := os.Getenv("BACEN_CAD_SWEEP")
	if dir == "" {
		t.Skip("set BACEN_CAD_SWEEP to a directory of Unicad ZIPs")
	}
	type stat struct{ files, rows, cnpjInvalid, noCNPJ, dateInvalid, noPosicao, extra, multiSheet, failed int }
	stats := map[string]*stat{}
	var failures []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.EqualFold(filepath.Ext(path), ".zip") {
			return err
		}
		pasta := filepath.Base(filepath.Dir(path))
		st := stats[pasta]
		if st == nil {
			st = &stat{}
			stats[pasta] = st
		}
		st.files++
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var meta Meta
		sheets := map[string]bool{}
		if pasta == "Conglomerados" {
			var rows []domain.Conglomerado
			rows, meta, err = Conglomerados(b, "202301")
			st.rows += len(rows)
			for _, r := range rows {
				sheets[r.Sheet] = true
				for _, f := range r.Flags {
					if f == domain.FlagDateInvalid {
						st.dateInvalid++
					}
				}
			}
		} else {
			var rows []domain.Sede
			rows, meta, err = Sedes(b)
			st.rows += len(rows)
			for _, r := range rows {
				sheets[r.Sheet] = true
			}
		}
		if err != nil {
			st.failed++
			failures = append(failures, fmt.Sprintf("%s/%s: %v", pasta, filepath.Base(path), err))
			return nil
		}
		st.cnpjInvalid += meta.CNPJInvalid
		st.noCNPJ += meta.NoCNPJ
		if meta.Posicao == "" {
			st.noPosicao++
		}
		if meta.ExtraEntries > 0 {
			st.extra++
		}
		if len(sheets) > 1 {
			st.multiSheet++
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	pastas := make([]string, 0, len(stats))
	for p := range stats {
		pastas = append(pastas, p)
	}
	sort.Strings(pastas)
	t.Logf("%-60s %5s %8s %6s %6s %6s %6s %5s %5s %6s", "pasta", "files", "rows", "cnpjX", "noCNPJ", "dateX", "noPos", "extra", "multi", "failed")
	for _, p := range pastas {
		s := stats[p]
		t.Logf("%-60s %5d %8d %6d %6d %6d %6d %5d %5d %6d", p, s.files, s.rows, s.cnpjInvalid, s.noCNPJ, s.dateInvalid, s.noPosicao, s.extra, s.multiSheet, s.failed)
	}
	for _, f := range failures {
		t.Log("FAIL", f)
	}
	if len(failures) > 0 {
		t.Errorf("%d files failed to parse", len(failures))
	}
}
