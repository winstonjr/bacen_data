package view

// Section keys accepted by Nav.
const (
	SectionPainel   = "painel"
	SectionFeeds    = "feeds"
	SectionFullText = "fulltext"
	SectionCadastro = "cadastro"
	SectionDOU      = "dou"
	SectionAppFeeds = "app-feeds"
	SectionRefined  = "refined"
	SectionAccounts = "contas"
	SectionTeams    = "equipes"
)

// navSections is the app-wide sidebar, in display order. Features add their
// entry here so every page shows the same navigation.
var navSections = []struct {
	key string
	NavItem
}{
	{SectionPainel, NavItem{Href: "/bko", Icon: "fa-tachometer-alt", Label: "Painel"}},
	{SectionFeeds, NavItem{Href: "/bko/feeds", Icon: "fa-rss", Label: "Feeds"}},
	{SectionFullText, NavItem{Href: "/bko/fulltext", Icon: "fa-file-alt", Label: "Texto integral"}},
	{SectionCadastro, NavItem{Href: "/bko/cadastro", Icon: "fa-university", Label: "Cadastro"}},
	{SectionDOU, NavItem{Href: "/bko/dou", Icon: "fa-newspaper", Label: "DOU Seção 3"}},
	{SectionAppFeeds, NavItem{Href: "/bko/feeds-personalizados", Icon: "fa-filter", Label: "Feeds personalizados"}},
	{SectionRefined, NavItem{Href: "/bko/refined", Icon: "fa-tags", Label: "Eventos (refinado)"}},
	{SectionAccounts, NavItem{Href: "/bko/contas", Icon: "fa-users", Label: "Contas"}},
	{SectionTeams, NavItem{Href: "/bko/equipes", Icon: "fa-user-friends", Label: "Equipes"}},
}

// Nav returns the sidebar entries with the given section marked active.
func Nav(active string) []NavItem {
	items := make([]NavItem, 0, len(navSections))
	for _, s := range navSections {
		it := s.NavItem
		it.Active = s.key == active
		items = append(items, it)
	}
	return items
}
