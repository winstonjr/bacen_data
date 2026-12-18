package domain

import (
	"strings"
	"unicode/utf8"
)

// Tag limits (docs/specs/bacen_app_equipes.md §3.5, E-D10).
const (
	MaxTags   = 5
	MaxTagLen = 40
)

// TagKey is what makes two tags the same: Unicode lower case, so "Cliente A"
// and "cliente a" are one tag.
func TagKey(tag string) string { return strings.ToLower(strings.TrimSpace(tag)) }

// CleanTags trims the tags, drops empty ones and keeps the first spelling of
// tags that are the same (TagKey).
func CleanTags(tags []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, t := range tags {
		t = strings.Join(strings.Fields(t), " ")
		if t == "" || seen[TagKey(t)] {
			continue
		}
		seen[TagKey(t)] = true
		out = append(out, t)
	}
	return out
}

// validateTags checks cleaned tags; the error goes next to the "tags" field.
func validateTags(tags []string) string {
	if len(tags) > MaxTags {
		return "Use até 5 etiquetas."
	}
	for _, t := range tags {
		if utf8.RuneCountInString(t) > MaxTagLen {
			return "Cada etiqueta tem até 40 caracteres."
		}
		if strings.Contains(t, ",") {
			return "Etiquetas não podem ter vírgula."
		}
	}
	return ""
}
