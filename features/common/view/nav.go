package view

// Section keys accepted by Nav.
const (
	SectionFeeds    = "feeds"
	SectionFullText = "fulltext"
	SectionCadastro = "cadastro"
)

// navSections is the app-wide sidebar, in display order. Features add their
// entry here so every page shows the same navigation.
var navSections = []struct {
	key string
	NavItem
}{
	{SectionFeeds, NavItem{Href: "/bko/feeds", Icon: "fa-rss", Label: "Feeds"}},
	{SectionFullText, NavItem{Href: "/bko/fulltext", Icon: "fa-file-alt", Label: "Texto integral"}},
	{SectionCadastro, NavItem{Href: "/bko/cadastro", Icon: "fa-university", Label: "Cadastro"}},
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
