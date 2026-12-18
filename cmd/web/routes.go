package main

import (
	"net/http"

	appcontroller "bacen/features/bacen_app/adapter/input/controller"
	appservice "bacen/features/bacen_app/service"
	cadcontroller "bacen/features/bacen_cadastro/adapter/input/controller"
	cadinput "bacen/features/bacen_cadastro/port/input"
	doucontroller "bacen/features/bacen_dou/adapter/input/controller"
	douinput "bacen/features/bacen_dou/port/input"
	ftcontroller "bacen/features/bacen_fulltext/adapter/input/controller"
	ftinput "bacen/features/bacen_fulltext/port/input"
	refcontroller "bacen/features/bacen_refined/adapter/input/controller"
	refinput "bacen/features/bacen_refined/port/input"
	"bacen/features/bacen_rss/adapter/input/controller"
	"bacen/features/bacen_rss/port/input"
	painelcontroller "bacen/features/bko_painel/adapter/input/controller"
	painelinput "bacen/features/bko_painel/port/input"
	"bacen/features/common"
)

// registerRoutes mounts shared static assets and calls each feature's RegisterRoutes.
func registerRoutes(mux *http.ServeMux, status input.Status, ftStatus ftinput.Status, cadStatus cadinput.Status, douStatus douinput.Status,
	app *appservice.Service, refStatus refinput.Status, painel painelinput.Dashboard, secureCookie bool) {
	mux.Handle("GET /static/", common.StaticHandler())
	controller.RegisterRoutes(mux, status)
	ftcontroller.RegisterRoutes(mux, ftStatus)
	cadcontroller.RegisterRoutes(mux, cadStatus)
	doucontroller.RegisterRoutes(mux, douStatus)
	appcontroller.RegisterRoutes(mux, appcontroller.Deps{Pages: app, Admin: app, Auth: app, Alerts: app, Accounts: app, Teams: app, MyTeam: app, TeamFeeds: app,
		SecureCookie: secureCookie})
	refcontroller.RegisterRoutes(mux, refStatus)
	painelcontroller.RegisterRoutes(mux, painel)
	// "/" goes to the /app frontend until it gets its own page (bko_painel P-D2).
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/app", http.StatusFound)
	})
}
