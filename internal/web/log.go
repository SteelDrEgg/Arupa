package web

import (
	"net/http"

	"arupa/internal/admin"
	"arupa/internal/conf"
)

type logLevelRequest struct {
	Level string `json:"level"`
}

type logFormatRequest struct {
	Format string `json:"format"`
}

func startLogConfig(mux *http.ServeMux, a *admin.Admin) {
	mux.HandleFunc("GET /api/log/level", management(conf.APICapabilityLog, func(w http.ResponseWriter, _ *http.Request) {
		writeSetting(w, "Log level fetched", "level", a.LogLevel())
	}))
	mux.HandleFunc("PATCH /api/log/level", management(conf.APICapabilityLog, func(w http.ResponseWriter, r *http.Request) {
		var request logLevelRequest
		if !decodeRequest(w, r, &request) {
			return
		}
		setting, err := a.SetLogLevel(request.Level)
		if err != nil {
			fail(w, err)
			return
		}
		writeSetting(w, "Log level updated", "level", setting)
	}))

	mux.HandleFunc("GET /api/log/format", management(conf.APICapabilityLog, func(w http.ResponseWriter, _ *http.Request) {
		writeSetting(w, "Log format fetched", "format", a.LogFormat())
	}))
	mux.HandleFunc("PATCH /api/log/format", management(conf.APICapabilityLog, func(w http.ResponseWriter, r *http.Request) {
		var request logFormatRequest
		if !decodeRequest(w, r, &request) {
			return
		}
		setting, err := a.SetLogFormat(request.Format)
		if err != nil {
			fail(w, err)
			return
		}
		writeSetting(w, "Log format updated", "format", setting)
	}))
}
