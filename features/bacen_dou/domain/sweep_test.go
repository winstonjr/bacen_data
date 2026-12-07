package domain

import (
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// TestSweep parses every *.txt page text in BACEN_DOU_TEXTS (not in the repo)
// and logs totals, cut pages and parse errors.
func TestSweep(t *testing.T) {
	dir := os.Getenv("BACEN_DOU_TEXTS")
	if dir == "" {
		t.Skip("BACEN_DOU_TEXTS not set")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.txt"))
	sort.Strings(files)
	var s RunSummary
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		blk := ParsePage(string(b))
		s.AddDecisions(blk.Decisions)
		if blk.Cut || !blk.Relevant {
			t.Logf("%s: relevant=%v cut=%v decisions=%d", filepath.Base(f), blk.Relevant, blk.Cut, len(blk.Decisions))
		}
		for _, d := range blk.Decisions {
			if d.HasFlag(FlagParseError) && !(blk.Cut && d.Ordem == len(blk.Decisions)) {
				t.Logf("%s: parse_error %s %s", filepath.Base(f), d.Processo, d.Texto[:min(160, len(d.Texto))])
			}
		}
	}
	t.Logf("pages=%d decisions=%d parse_errors=%d by_tipo=%v", len(files), s.Decisions, s.ParseErrors, s.ByTipo)
}
