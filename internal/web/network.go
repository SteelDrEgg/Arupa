package web

import (
	"net/http"

	"arupa/internal/admin"
	"arupa/internal/conf"
	"arupa/internal/netx"
)

type listenRequest struct {
	Listen string `json:"listen"`
}

type tlsRequest struct {
	TLS *bool `json:"tls"`
}

func startNetworkConfig(mux *http.ServeMux, a *admin.Admin) {
	mux.HandleFunc("GET /api/network/listen", management(conf.APICapabilityNetwork, func(w http.ResponseWriter, _ *http.Request) {
		writeSetting(w, "Listen address fetched", "listen", a.Listen())
	}))
	mux.HandleFunc("PATCH /api/network/listen", management(conf.APICapabilityNetwork, func(w http.ResponseWriter, r *http.Request) {
		var request listenRequest
		if !decodeRequest(w, r, &request) {
			return
		}
		setting, err := a.SetListen(request.Listen)
		if err != nil {
			fail(w, err)
			return
		}
		writeSetting(w, "Listen address updated", "listen", setting)
	}))

	mux.HandleFunc("GET /api/network/tls", management(conf.APICapabilityNetwork, func(w http.ResponseWriter, _ *http.Request) {
		writeSetting(w, "TLS setting fetched", "tls", a.TLS())
	}))
	mux.HandleFunc("PATCH /api/network/tls", management(conf.APICapabilityNetwork, func(w http.ResponseWriter, r *http.Request) {
		var request tlsRequest
		if !decodeRequest(w, r, &request) {
			return
		}
		setting, err := a.SetTLS(request.TLS)
		if err != nil {
			fail(w, err)
			return
		}
		writeSetting(w, "TLS setting updated", "tls", setting)
	}))
}

// writeSetting writes {<key>: value, requires_restart} as a success response.
func writeSetting[T any](w http.ResponseWriter, message, key string, setting admin.Setting[T]) {
	_ = netx.WriteSuccess(w, message, map[string]any{
		key:                setting.Value,
		"requires_restart": setting.RequiresRestart,
	})
}
