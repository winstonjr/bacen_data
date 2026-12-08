// Package view renders /bko/refined.
package view

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

func itoa(n int) string { return strconv.Itoa(n) }

func thousands(n int) string {
	s := strconv.Itoa(n)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	pre := len(s) % 3
	if pre > 0 {
		b.WriteString(s[:pre])
	}
	for i := pre; i < len(s); i += 3 {
		if b.Len() > 0 {
			b.WriteByte('.')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

func conf(f float64) string { return fmt.Sprintf("%.1f", f) }

func raiz(r string) string {
	if len(r) != 8 {
		return r
	}
	return r[:2] + "." + r[2:5] + "." + r[5:]
}

func join(s []string) string { return strings.Join(s, "; ") }

func when(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.Local().Format("02/01/2006 15:04")
}

type kv struct {
	Key string
	N   int
}

func temaRows(m map[string]int) []kv {
	out := make([]kv, 0, len(m))
	for k, v := range m {
		if k == "" {
			k = "(sem tema)"
		}
		out = append(out, kv{k, v})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].N > out[j].N })
	return out
}
