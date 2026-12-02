package web

import (
	"net/http"
	"strings"

	"arupa/internal/admin"
	"arupa/internal/conf"
	"arupa/internal/netx"
)

type groupView struct {
	Name  string   `json:"name"`
	Users []string `json:"users"`
}

type groupPutRequest struct {
	Users *[]string `json:"users"`
}

func startGroupConfig(mux *http.ServeMux, a *admin.Admin) {
	mux.HandleFunc("GET /api/group", management(conf.APICapabilityGroup, func(w http.ResponseWriter, _ *http.Request) {
		groups := a.Groups()
		views := make([]groupView, 0, len(groups))
		for _, group := range groups {
			views = append(views, groupView{Name: group.Name, Users: group.Users})
		}
		_ = netx.WriteSuccess(w, "Groups fetched", map[string]any{"groups": views})
	}))
	mux.HandleFunc("GET /api/group/{name}", management(conf.APICapabilityGroup, func(w http.ResponseWriter, r *http.Request) {
		group, err := a.Group(strings.TrimSpace(r.PathValue("name")))
		if err != nil {
			fail(w, err)
			return
		}
		_ = netx.WriteSuccess(w, "Group fetched", groupView{Name: group.Name, Users: group.Users})
	}))
	mux.HandleFunc("PUT /api/group/{name}", management(conf.APICapabilityGroup, func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimSpace(r.PathValue("name"))
		var request groupPutRequest
		if !decodeRequest(w, r, &request) {
			return
		}
		group, err := a.PutGroup(name, request.Users)
		if err != nil {
			fail(w, err)
			return
		}
		_ = netx.WriteSuccess(w, "Group updated", groupView{Name: group.Name, Users: group.Users})
	}))
	mux.HandleFunc("DELETE /api/group/{name}", management(conf.APICapabilityGroup, func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimSpace(r.PathValue("name"))
		if err := a.DeleteGroup(name); err != nil {
			fail(w, err)
			return
		}
		_ = netx.WriteSuccess(w, "Group deleted", map[string]string{"name": name})
	}))
}
