package web

import (
	"net/http"
	"strings"

	"arupa/internal/admin"
	"arupa/internal/conf"
	"arupa/internal/netx"
)

type userView struct {
	Name   string   `json:"name"`
	Groups []string `json:"groups"`
}

type userPasswordRequest struct {
	Password string `json:"password"`
}

func newUserView(user admin.User) userView {
	return userView{Name: user.Name, Groups: user.Groups}
}

func startUserConfig(mux *http.ServeMux, a *admin.Admin) {
	mux.HandleFunc("GET /api/user", management(conf.APICapabilityUser, func(w http.ResponseWriter, _ *http.Request) {
		users := a.Users()
		views := make([]userView, 0, len(users))
		for _, user := range users {
			views = append(views, newUserView(user))
		}
		_ = netx.WriteSuccess(w, "Users fetched", map[string]any{"users": views})
	}))
	mux.HandleFunc("GET /api/user/{name}", management(conf.APICapabilityUser, func(w http.ResponseWriter, r *http.Request) {
		user, err := a.User(strings.TrimSpace(r.PathValue("name")))
		if err != nil {
			fail(w, err)
			return
		}
		_ = netx.WriteSuccess(w, "User fetched", newUserView(user))
	}))
	mux.HandleFunc("PUT /api/user/{name}", management(conf.APICapabilityUser, func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimSpace(r.PathValue("name"))
		var request userPasswordRequest
		if !decodeRequest(w, r, &request) {
			return
		}
		user, err := a.PutUser(name, request.Password)
		if err != nil {
			fail(w, err)
			return
		}
		_ = netx.WriteSuccess(w, "User updated", newUserView(user))
	}))
	mux.HandleFunc("DELETE /api/user/{name}", management(conf.APICapabilityUser, func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimSpace(r.PathValue("name"))
		if err := a.DeleteUser(name); err != nil {
			fail(w, err)
			return
		}
		_ = netx.WriteSuccess(w, "User deleted", map[string]string{"name": name})
	}))
}
