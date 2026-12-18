package domain

import (
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
)

// Custom feed statuses.
const (
	StatusRascunho  = "rascunho"
	StatusPublicado = "publicado"
	StatusOculto    = "oculto"
)

// Sizes are the prudential segments (Resolução CMN 4.553) a feed may filter on.
var Sizes = []string{"S1", "S2", "S3", "S4", "S5"}

// CustomFeed is one version of a custom feed defined in the back office.
type CustomFeed struct {
	Slug        string
	Name        string
	Description string
	Position    int
	Status      string
	Version     int
	Rules       Rules
	// TeamID is the owning team (0 = the back office's, global;
	// docs/specs/bacen_app_equipes.md §3.4). CreatedBy is the account that
	// saved this version (0 from /bko).
	TeamID    int64
	CreatedBy int64
}

// Rules are the four rule groups of a custom feed (§4.5): OR inside a group,
// AND between groups, an empty group does not filter.
type Rules struct {
	Institutions []InstRule // group 1
	Attrs        Attrs      // group 2
	Include      Include    // group 3
	Keywords     []string   // group 4
}

// InstRule is one followed institution, optionally with its prudential
// conglomerado.
type InstRule struct {
	Raiz         string
	Conglomerado bool
}

// Attrs are the registry attributes of group 2.
type Attrs struct {
	CreditoTrabalhador bool
	BaaSProvider       bool
	Segments           []string
	Sizes              []string
}

// Empty reports whether no attribute is set.
func (a Attrs) Empty() bool {
	return !a.CreditoTrabalhador && !a.BaaSProvider && len(a.Segments) == 0 && len(a.Sizes) == 0
}

// Include is group 3: which kinds of items enter the feed.
type Include struct {
	Mentions bool     // publications citing the institution
	Registry bool     // registry (cadastro) events
	DOU      bool     // BCB decisions in the DOU
	DOUTipos []string // empty = all decision tipos
	Eventos  []string // classified events (ref_eventos codes, "ma" = every ma.*); empty = off
}

// FiltersInstitutions reports whether groups 1 or 2 restrict the institutions.
func (r Rules) FiltersInstitutions() bool { return len(r.Institutions) > 0 || !r.Attrs.Empty() }

// InstFacts is what the rule engine knows about one institution.
type InstFacts struct {
	Raiz               string
	CreditoTrabalhador bool
	BaaSProvider       bool
	Segment            string
	Size               string
	// Via is the followed raiz whose conglomerado brought this institution in
	// (empty when it is followed directly or not at all).
	Via string
}

// Admits reports whether an institution passes groups 1 and 2.
func (r Rules) Admits(f InstFacts) bool {
	if len(r.Institutions) > 0 {
		ok := f.Via != ""
		for _, ir := range r.Institutions {
			if ir.Raiz == f.Raiz {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	a := r.Attrs
	if a.Empty() {
		return true
	}
	return (a.CreditoTrabalhador && f.CreditoTrabalhador) || (a.BaaSProvider && f.BaaSProvider) ||
		slices.Contains(a.Segments, f.Segment) || slices.Contains(a.Sizes, f.Size)
}

// AdmitsDOUTipo reports whether a decision with these tipos enters the feed.
func (in Include) AdmitsDOUTipo(tipos []string) bool {
	if !in.DOU {
		return false
	}
	if len(in.DOUTipos) == 0 {
		return true
	}
	for _, t := range tipos {
		if slices.Contains(in.DOUTipos, t) {
			return true
		}
	}
	return false
}

var slugRx = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// FieldErrors maps a form field to its error message.
type FieldErrors map[string]string

// Validate checks a custom feed before it is saved (A14). slugTaken reports
// whether another feed already uses the slug.
func Validate(f CustomFeed, slugTaken func(string) bool) FieldErrors {
	errs := FieldErrors{}
	if strings.TrimSpace(f.Name) == "" {
		errs["name"] = "Informe o nome do feed."
	} else if len([]rune(f.Name)) > 40 {
		errs["name"] = "Use até 40 caracteres."
	}
	switch {
	case f.Slug == "":
		errs["slug"] = "Informe o endereço (slug)."
	case !slugRx.MatchString(f.Slug):
		errs["slug"] = "Use apenas letras minúsculas, números e hífens."
	case f.Slug == "todos":
		errs["slug"] = `"todos" é reservado.`
	case slugTaken != nil && slugTaken(f.Slug):
		errs["slug"] = "Já existe um feed com este endereço."
	}
	in := f.Rules.Include
	if !in.Mentions && !in.Registry && !in.DOU && len(in.Eventos) == 0 {
		errs["include"] = "Escolha ao menos uma opção em \"O que entra\"."
	}
	for _, t := range in.DOUTipos {
		if _, ok := DOUTipoLabels[t]; !ok {
			errs["dou_tipos"] = fmt.Sprintf("Tipo de decisão desconhecido: %s.", t)
		}
	}
	for _, e := range in.Eventos {
		if !ValidEvento(e) {
			errs["eventos"] = fmt.Sprintf("Evento desconhecido: %s.", e)
		}
	}
	for _, ir := range f.Rules.Institutions {
		if len(ir.Raiz) != 8 || Digits(ir.Raiz) != ir.Raiz {
			errs["institutions"] = fmt.Sprintf("CNPJ raiz inválido: %s.", ir.Raiz)
		}
	}
	for _, s := range f.Rules.Attrs.Sizes {
		if !slices.Contains(Sizes, s) {
			errs["sizes"] = fmt.Sprintf("Porte desconhecido: %s.", s)
		}
	}
	switch f.Status {
	case StatusRascunho, StatusPublicado, StatusOculto:
	default:
		errs["status"] = "Situação inválida."
	}
	return errs
}

// Reason texts of the "por que aparece" column (§4.5).
func ReasonCNPJ(raiz string) string { return "o CNPJ " + FormatRaiz(raiz) + " está no texto" }
func ReasonNome() string            { return "o nome está no texto" }
func ReasonVia(name string) string  { return "via conglomerado de " + name }
func ReasonRegistry() string        { return "evento do cadastro" }
func ReasonDOU() string             { return "decisão do BCB no DOU" }
func ReasonKeyword(k string) string { return "palavra-chave \"" + k + "\"" }

// SameRules reports whether two rule sets select the same items: the same
// fields with the same values, ignoring order inside lists and nil versus
// empty lists (§12, L-D8).
func SameRules(a, b Rules) bool {
	return reflect.DeepEqual(a.normalized(), b.normalized())
}

func (r Rules) normalized() Rules {
	set := func(xs []string) []string {
		if len(xs) == 0 {
			return nil
		}
		out := slices.Clone(xs)
		slices.Sort(out)
		return slices.Compact(out)
	}
	n := r
	n.Keywords = set(r.Keywords)
	n.Attrs.Segments, n.Attrs.Sizes = set(r.Attrs.Segments), set(r.Attrs.Sizes)
	n.Include.DOUTipos, n.Include.Eventos = set(r.Include.DOUTipos), set(r.Include.Eventos)
	n.Institutions = nil
	if len(r.Institutions) > 0 {
		n.Institutions = slices.Clone(r.Institutions)
		slices.SortFunc(n.Institutions, func(x, y InstRule) int {
			if c := strings.Compare(x.Raiz, y.Raiz); c != 0 {
				return c
			}
			switch {
			case x.Conglomerado == y.Conglomerado:
				return 0
			case x.Conglomerado:
				return 1
			}
			return -1
		})
		n.Institutions = slices.Compact(n.Institutions)
	}
	return n
}
