package store

import "bacen/features/bacen_rss/port/output"

// Compile-time checks that Store implements every persistence port.
var (
	_ output.RegistryRepo = (*Store)(nil)
	_ output.SettingsRepo = (*Store)(nil)
	_ output.FeedTables   = (*Store)(nil)
	_ output.ItemRepo     = (*Store)(nil)
	_ output.StateRepo    = (*Store)(nil)
	_ output.RunLog       = (*Store)(nil)
	_ output.StatusReader = (*Store)(nil)
)
