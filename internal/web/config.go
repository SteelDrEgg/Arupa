package web

import (
	"net/http"

	"arupa/internal/admin"
)

// StartConfig registers configuration management endpoints other than Service.
func StartConfig(mux *http.ServeMux, a *admin.Admin) {
	startUserConfig(mux, a)
	startGroupConfig(mux, a)
	startPageConfig(mux, a)
	startAccessConfig(mux, a)
	startLogConfig(mux, a)
	startNetworkConfig(mux, a)
}
