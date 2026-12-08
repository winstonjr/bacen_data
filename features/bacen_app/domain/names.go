package domain

import (
	"sort"
	"strings"
)

// MinNameTokens is the shortest registry name (after legal suffixes are
// dropped) that may be matched in a text (§4.8).
const MinNameTokens = 3

// NameEntry is one current or old registry name of an institution.
type NameEntry struct {
	Raiz    string
	Name    string
	Current bool
}

// NameHit is a registry name found in a text.
type NameHit struct {
	Raiz string
	Name string // folded form that matched
}

// NameMatcher finds registry names in a token stream.
type NameMatcher struct {
	byKey map[string][]nameCand // first MinNameTokens tokens → candidates
}

type nameCand struct {
	tokens []string
	raiz   string
}

// NameTokens is the matching form of a registry name: folded tokens with the
// trailing legal suffixes ("S.A.", "S/A", "LTDA", "EIRELI") dropped.
func NameTokens(name string) []string {
	t := Tokens(name)
	for len(t) > 0 {
		n := len(t)
		switch {
		case t[n-1] == "LTDA" || t[n-1] == "EIRELI" || t[n-1] == "SA":
			t = t[:n-1]
		case n >= 2 && t[n-2] == "S" && t[n-1] == "A":
			t = t[:n-2]
		default:
			return t
		}
	}
	return t
}

// NewNameMatcher indexes registry names. A name shared by several raízes is
// kept only for the raiz that holds it as its current name, when exactly one
// does; otherwise it is ambiguous and dropped.
func NewNameMatcher(entries []NameEntry) *NameMatcher {
	type info struct {
		tokens  []string
		raizes  map[string]bool
		current map[string]bool
	}
	byName := map[string]*info{}
	for _, e := range entries {
		t := NameTokens(e.Name)
		if len(t) < MinNameTokens || e.Raiz == "" {
			continue
		}
		k := strings.Join(t, " ")
		in := byName[k]
		if in == nil {
			in = &info{tokens: t, raizes: map[string]bool{}, current: map[string]bool{}}
			byName[k] = in
		}
		in.raizes[e.Raiz] = true
		if e.Current {
			in.current[e.Raiz] = true
		}
	}
	m := &NameMatcher{byKey: map[string][]nameCand{}}
	keys := make([]string, 0, len(byName))
	for k := range byName {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		in := byName[k]
		raiz := ""
		switch {
		case len(in.raizes) == 1:
			for r := range in.raizes {
				raiz = r
			}
		case len(in.current) == 1:
			for r := range in.current {
				raiz = r
			}
		default:
			continue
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

// Find walks the folded tokens of a text once and returns the names found,
// longest match first at each position, without overlaps, one hit per raiz.
func (m *NameMatcher) Find(tokens []string) []NameHit {
	var out []NameHit
	seen := map[string]bool{}
	for i := 0; i+MinNameTokens <= len(tokens); {
		key := tokens[i] + " " + tokens[i+1] + " " + tokens[i+2]
		matched := 0
		for _, c := range m.byKey[key] {
			if i+len(c.tokens) > len(tokens) || !equalTokens(tokens[i:i+len(c.tokens)], c.tokens) {
				continue
			}
			if !seen[c.raiz] {
				seen[c.raiz] = true
				out = append(out, NameHit{Raiz: c.raiz, Name: strings.Join(c.tokens, " ")})
			}
			matched = len(c.tokens)
			break
		}
		if matched > 0 {
			i += matched
		} else {
			i++
		}
	}
	return out
}

func equalTokens(a, b []string) bool {
	for i := range b {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
