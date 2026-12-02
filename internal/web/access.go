package web

import (
	"net/http"

	"arupa/internal/admin"
	"arupa/internal/conf"
	"arupa/internal/netx"
)

type accessRuleRequest struct {
	Method string    `json:"method,omitempty"`
	Path   string    `json:"path"`
	Groups *[]string `json:"groups,omitempty"`
}

type accessRuleView struct {
	Method string   `json:"method,omitempty"`
	Path   string   `json:"path"`
	Groups []string `json:"groups"`
}

func startAccessConfig(mux *http.ServeMux, a *admin.Admin) {
	mux.HandleFunc("GET /api/access", management(conf.APICapabilityAccess, func(w http.ResponseWriter, _ *http.Request) {
		rules := a.AccessRules()
		views := make([]accessRuleView, 0, len(rules))
		for _, rule := range rules {
			views = append(views, accessRuleView{Method: rule.Method, Path: rule.Path, Groups: rule.Groups})
		}
		_ = netx.WriteSuccess(w, "Access rules fetched", map[string]any{"rules": views})
	}))
	mux.HandleFunc("PUT /api/access", management(conf.APICapabilityAccess, func(w http.ResponseWriter, r *http.Request) {
		var request accessRuleRequest
		if !decodeRequest(w, r, &request) {
			return
		}
		rule, err := a.PutAccessRule(request.Method, request.Path, request.Groups)
		if err != nil {
			fail(w, err)
			return
		}
		_ = netx.WriteSuccess(w, "Access rule updated", accessRuleView{
			Method: rule.Method, Path: rule.Path, Groups: rule.Groups,
		})
	}))
	mux.HandleFunc("DELETE /api/access", management(conf.APICapabilityAccess, func(w http.ResponseWriter, r *http.Request) {
		var request accessRuleRequest
		if !decodeRequest(w, r, &request) {
			return
		}
		rule, err := a.DeleteAccessRule(request.Method, request.Path)
		if err != nil {
			fail(w, err)
			return
		}
		_ = netx.WriteSuccess(w, "Access rule deleted", map[string]string{
			"method": rule.Method,
			"path":   rule.Path,
		})
	}))
}
