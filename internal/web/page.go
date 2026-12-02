package web

import (
	"net/http"
	"strings"

	"arupa/internal/admin"
	"arupa/internal/conf"
	"arupa/internal/netx"
)

type pageView struct {
	Status string `json:"status"`
	Path   string `json:"path"`
}

type pageRequest struct {
	Path string `json:"path"`
}

func startPageConfig(mux *http.ServeMux, a *admin.Admin) {
	mux.HandleFunc("GET /api/page", management(conf.APICapabilityPages, func(w http.ResponseWriter, _ *http.Request) {
		pages := a.Pages()
		views := make([]pageView, 0, len(pages))
		for _, page := range pages {
			views = append(views, pageView{Status: page.Status, Path: page.Path})
		}
		_ = netx.WriteSuccess(w, "Pages fetched", map[string]any{"pages": views})
	}))
	mux.HandleFunc("PUT /api/page/{status}", management(conf.APICapabilityPages, func(w http.ResponseWriter, r *http.Request) {
		status := strings.TrimSpace(r.PathValue("status"))
		var request pageRequest
		if !decodeRequest(w, r, &request) {
			return
		}
		page, err := a.PutPage(status, request.Path)
		if err != nil {
			fail(w, err)
			return
		}
		_ = netx.WriteSuccess(w, "Page updated", pageView{Status: page.Status, Path: page.Path})
	}))
	mux.HandleFunc("DELETE /api/page/{status}", management(conf.APICapabilityPages, func(w http.ResponseWriter, r *http.Request) {
		status := strings.TrimSpace(r.PathValue("status"))
		if err := a.DeletePage(status); err != nil {
			fail(w, err)
			return
		}
		_ = netx.WriteSuccess(w, "Page deleted", map[string]string{"status": status})
	}))
}
