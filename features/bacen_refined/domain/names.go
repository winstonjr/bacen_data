package domain

import (
	"sort"
	"strings"
)

// MinNameTokens is the shortest registry name (after legal suffixes) matched.
const MinNameTokens = 3

// NameEntry is a current or old registry name.
type NameEntry struct {
	Raiz    string
	Name    string
	Current bool
}

// NameMatcher finds registry names in folded token streams.
type NameMatcher struct {
	byKey map[string][]nameCand
}

type nameCand struct {
	tokens []string
	raiz   string
}

// NameTokens is the folded token form of a name without trailing legal
// suffixes ("S.A.", "S/A", "LTDA", "EIRELI").
func NameTokens(name string) []string {
	t := strings.Fields(Fold(name).Text)
	for len(t) > 0 {
		n := len(t)
		switch {
		case t[n-1] == "ltda" || t[n-1] == "eireli" || t[n-1] == "sa":
			t = t[:n-1]
		case n >= 2 && t[n-2] == "s" && t[n-1] == "a":
			t = t[:n-2]
		default:
			return t
		}
	}
	return t
}

// NewNameMatcher indexes names; a name shared by several raízes is kept only
// for the one holding it as current name when exactly one does.
func NewNameMatcher(entries []NameEntry) *NameMatcher {
	type info struct {
		tokens          []string
		raizes, current map[string]bool
	}
	by := map[string]*info{}
	for _, e := range entries {
		t := NameTokens(e.Name)
		if len(t) < MinNameTokens || e.Raiz == "" {
			continue
		}
		k := strings.Join(t, " ")
		in := by[k]
		if in == nil {
			in = &info{tokens: t, raizes: map[string]bool{}, current: map[string]bool{}}
			by[k] = in
		}
		in.raizes[e.Raiz] = true
		if e.Current {
			in.current[e.Raiz] = true
		}
	}
	m := &NameMatcher{byKey: map[string][]nameCand{}}
	keys := make([]string, 0, len(by))
	for k := range by {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		in := by[k]
		var raiz string
		pick := in.raizes
		if len(pick) != 1 {
			pick = in.current
		}
		if len(pick) != 1 {
			continue
		}
		for r := range pick {
			raiz = r
		}
		key := strings.Join(in.tokens[:MinNameTokens], " ")
		m.byKey[key] = append(m.byKey[key], nameCand{tokens: in.tokens, raiz: raiz})
	}
	for k := range m.byKey {
		c := m.byKey[k]
		sort.SliceStable(c, func(i, j int) bool { return len(c[i].tokens) > len(c[j].tokens) })
	}
	return m
}

// Len is the number of matchable names.
func (m *NameMatcher) Len() int {
	n := 0
	for _, c := range m.byKey {
		n += len(c)
	}
	return n
}

// Find returns the raízes whose names appear in the folded text, longest
// match first, one hit per raiz, in order of appearance.
func (m *NameMatcher) Find(folded string) []string {
	if m == nil {
		return nil
	}
	tokens := strings.Fields(folded)
	var out []string
	seen := map[string]bool{}
	for i := 0; i+MinNameTokens <= len(tokens); {
		cands := m.byKey[tokens[i]+" "+tokens[i+1]+" "+tokens[i+2]]
		step := 1
		for _, c := range cands {
			if i+len(c.tokens) > len(tokens) || !equal(tokens[i:i+len(c.tokens)], c.tokens) {
				continue
			}
			if !seen[c.raiz] {
				seen[c.raiz] = true
				out = append(out, c.raiz)
			}
			step = len(c.tokens)
			break
		}
		i += step
	}
	return out
}

func equal(a, b []string) bool {
	for i := range b {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
