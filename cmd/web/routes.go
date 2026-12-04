package main

import (
	"net/http"

	"bacen/features/bacen_rss/adapter/input/controller"
	"bacen/features/bacen_rss/port/input"
	"bacen/features/common"
)

// registerRoutes mounts shared static assets and calls each feature's RegisterRoutes.
func registerRoutes(mux *http.ServeMux, status input.Status) {
	mux.Handle("GET /static/", common.StaticHandler())
	controller.RegisterRoutes(mux, status)
}
