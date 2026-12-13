package common

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// colourClassRx matches Tailwind colour utilities (bg-, text-, border-, with an
// optional hover: prefix) inside templ string literals.
var (
	literalRx     = regexp.MustCompile(`"[^"\n]*"`)
	colourClassRx = regexp.MustCompile(`^(hover:)?(bg|text|border)-[a-z]+(-[a-z0-9]+)*$`)
	// Tailwind utilities that share the prefixes but aren't colours.
	notColour = regexp.MustCompile(`^(hover:)?(text-(xs|sm|base|lg|xl|[0-9]xl|left|right|center|justify)|border-[tblrxy]?-?[0-9]?|border-(solid|dashed|dotted|none|collapse|separate|t|b|l|r)|bg-(fixed|local|scroll|cover|contain|center|top|bottom|no-repeat|repeat))$`)
)

// TestTemplColourClassesExist: every colour class a view uses must be defined in
// the bundled CSS. A missing one renders nothing, e.g. white text on a white
// button ("Salvar e publicar" was invisible with bg-blue, which the bundle lacks).
func TestTemplColourClassesExist(t *testing.T) {
	var css strings.Builder
	for _, f := range []string{"static/css/styles.css", "static/css/app.css"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		css.Write(b)
	}
	defined := func(class string) bool {
		sel := "." + strings.ReplaceAll(class, ":", `\:`)
		for _, next := range []string{" ", "{", ",", ":", "\n"} {
			if strings.Contains(css.String(), sel+next) {
				return true
			}
		}
		return false
	}
	missing := map[string][]string{}
	err := filepath.WalkDir("..", func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".templ") {
			return err
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for _, lit := range literalRx.FindAllString(string(src), -1) {
			for _, c := range strings.Fields(strings.Trim(lit, `"`)) {
				if colourClassRx.MatchString(c) && !notColour.MatchString(c) && !defined(c) {
					missing[c] = append(missing[c], p)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for c, files := range missing {
		t.Errorf("class %q is not in styles.css or app.css (used in %v)", c, files)
	}
}
