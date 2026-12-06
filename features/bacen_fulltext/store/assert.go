package store

import "bacen/features/bacen_fulltext/port/output"

// Compile-time checks that Store implements every persistence port.
var (
	_ output.SourceRepo      = (*Store)(nil)
	_ output.SettingsRepo    = (*Store)(nil)
	_ output.Queue           = (*Store)(nil)
	_ output.DocRepo         = (*Store)(nil)
	_ output.ChangeStateRepo = (*Store)(nil)
	_ output.RunLog          = (*Store)(nil)
	_ output.ProgressReader  = (*Store)(nil)
)
