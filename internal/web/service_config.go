package web

import (
	"net/http"

	"arupa/internal/admin"
	"arupa/internal/conf"
	"arupa/internal/netx"
)

type serviceDirRequest struct {
	ServiceDir string `json:"service_dir"`
}

type serviceTempDirRequest struct {
	TempDir string `json:"temp_dir"`
}

type serviceConfigPatch struct {
	Restart   optionalField[string]   `json:"restart"`
	RunAsUser optionalField[string]   `json:"run_as_user"`
	Checksum  optionalField[string]   `json:"checksum"`
	Allow     optionalField[[]string] `json:"allow"`
	Volumes   optionalField[[]string] `json:"volumes"`
}

type serviceConfigResponse struct {
	Name       string   `json:"name"`
	Configured bool     `json:"configured"`
	Restart    string   `json:"restart,omitempty"`
	RunAsUser  string   `json:"run_as_user,omitempty"`
	Checksum   string   `json:"checksum,omitempty"`
	Allow      []string `json:"allow"`
	Volumes    []string `json:"volumes"`
}

type serviceParamsPatch struct {
	Set    map[string]string `json:"set,omitempty"`
	Remove []string          `json:"remove,omitempty"`
}

func startServiceConfig(mux *http.ServeMux, a *admin.Admin) {
	mux.HandleFunc("GET /api/service/dir", management(conf.APICapabilityService, func(w http.ResponseWriter, _ *http.Request) {
		_ = netx.WriteSuccess(w, "Service directory fetched", map[string]string{
			"service_dir": a.ServiceDir(),
		})
	}))
	mux.HandleFunc("PATCH /api/service/dir", management(conf.APICapabilityService, func(w http.ResponseWriter, r *http.Request) {
		var request serviceDirRequest
		if !decodeRequest(w, r, &request) {
			return
		}
		result, err := a.SetServiceDir(request.ServiceDir)
		if err != nil {
			fail(w, err)
			return
		}
		_ = netx.WriteSuccess(w, "Service directory updated", map[string]any{
			"service_dir":              result.Dir,
			"discovered_service_count": result.DiscoveredCount,
		})
	}))
	mux.HandleFunc("GET /api/service/temp-dir", management(conf.APICapabilityService, func(w http.ResponseWriter, _ *http.Request) {
		writeSetting(w, "Service temporary directory fetched", "temp_dir", a.TempDir())
	}))
	mux.HandleFunc("PATCH /api/service/temp-dir", management(conf.APICapabilityService, func(w http.ResponseWriter, r *http.Request) {
		var request serviceTempDirRequest
		if !decodeRequest(w, r, &request) {
			return
		}
		setting, err := a.SetTempDir(request.TempDir)
		if err != nil {
			fail(w, err)
			return
		}
		writeSetting(w, "Service temporary directory updated", "temp_dir", setting)
	}))
	mux.HandleFunc("GET /api/service/config/{name}", management(conf.APICapabilityService, func(w http.ResponseWriter, r *http.Request) {
		config, err := a.ServiceConfig(servicePathName(r))
		if err != nil {
			fail(w, err)
			return
		}
		_ = netx.WriteSuccess(w, "Service config fetched", newServiceConfigResponse(config))
	}))
	mux.HandleFunc("PATCH /api/service/config/{name}", management(conf.APICapabilityService, func(w http.ResponseWriter, r *http.Request) {
		name := servicePathName(r)
		var request serviceConfigPatch
		if !decodeRequest(w, r, &request) {
			return
		}
		config, err := a.PatchServiceConfig(name, admin.ServiceConfigPatch{
			Restart:   request.Restart.optional(),
			RunAsUser: request.RunAsUser.optional(),
			Checksum:  request.Checksum.optional(),
			Allow:     request.Allow.optional(),
			Volumes:   request.Volumes.optional(),
		})
		if err != nil {
			fail(w, err)
			return
		}
		_ = netx.WriteSuccess(w, "Service config updated", newServiceConfigResponse(config))
	}))
	mux.HandleFunc("DELETE /api/service/config/{name}", management(conf.APICapabilityService, func(w http.ResponseWriter, r *http.Request) {
		name := servicePathName(r)
		if err := a.DeleteServiceConfig(name); err != nil {
			fail(w, err)
			return
		}
		_ = netx.WriteSuccess(w, "Service config deleted", map[string]string{"name": name})
	}))
	mux.HandleFunc("GET /api/service/params/{name}", management(conf.APICapabilityService, func(w http.ResponseWriter, r *http.Request) {
		name := servicePathName(r)
		params, err := a.ServiceParams(name)
		if err != nil {
			fail(w, err)
			return
		}
		_ = netx.WriteSuccess(w, "Service params fetched", map[string]any{"name": name, "params": params})
	}))
	mux.HandleFunc("PATCH /api/service/params/{name}", management(conf.APICapabilityService, func(w http.ResponseWriter, r *http.Request) {
		name := servicePathName(r)
		var request serviceParamsPatch
		if !decodeRequest(w, r, &request) {
			return
		}
		params, err := a.PatchServiceParams(name, request.Set, request.Remove)
		if err != nil {
			fail(w, err)
			return
		}
		_ = netx.WriteSuccess(w, "Service params updated", map[string]any{"name": name, "params": params})
	}))
}

func newServiceConfigResponse(config admin.ServiceConfig) serviceConfigResponse {
	var allow []string
	if config.Config.Allow != nil {
		allow = append([]string{}, config.Config.Allow...)
	}
	return serviceConfigResponse{
		Name: config.Name, Configured: config.Configured, Restart: config.Config.Restart,
		RunAsUser: config.Config.RunAsUser, Checksum: config.Config.Checksum,
		Allow: allow, Volumes: config.Config.Volumes,
	}
}
