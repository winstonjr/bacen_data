package main

import (
	"net/http"

	appcontroller "bacen/features/bacen_app/adapter/input/controller"
	appinput "bacen/features/bacen_app/port/input"
	cadcontroller "bacen/features/bacen_cadastro/adapter/input/controller"
	refcontroller "bacen/features/bacen_refined/adapter/input/controller"
	refinput "bacen/features/bacen_refined/port/input"
	cadinput "bacen/features/bacen_cadastro/port/input"
	doucontroller "bacen/features/bacen_dou/adapter/input/controller"
	douinput "bacen/features/bacen_dou/port/input"
	ftcontroller "bacen/features/bacen_fulltext/adapter/input/controller"
	ftinput "bacen/features/bacen_fulltext/port/input"
	"bacen/features/bacen_rss/adapter/input/controller"
	"bacen/features/bacen_rss/port/input"
	"bacen/features/common"
)

// registerRoutes mounts shared static assets and calls each feature's RegisterRoutes.
func registerRoutes(mux *http.ServeMux, status input.Status, ftStatus ftinput.Status, cadStatus cadinput.Status, douStatus douinput.Status,
	appPages appinput.Pages, appAdmin appinput.FeedAdmin, refStatus refinput.Status) {
	mux.Handle("GET /static/", common.StaticHandler())
	controller.RegisterRoutes(mux, status)
	ftcontroller.RegisterRoutes(mux, ftStatus)
	cadcontroller.RegisterRoutes(mux, cadStatus)
	doucontroller.RegisterRoutes(mux, douStatus)
	appcontroller.RegisterRoutes(mux, appPages, appAdmin)
	refcontroller.RegisterRoutes(mux, refStatus)
}
