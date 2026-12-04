package main

import (
	"net/http"

	"bacen/features/bacen_rss/port/input"
)

// registerRoutes calls each feature's RegisterRoutes.
func registerRoutes(mux *http.ServeMux, status input.Status) {
	_ = status // wired in Phase H (status page)
}
