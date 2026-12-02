package web

import (
	"net/http"
	"strings"
	"time"

	"arupa/internal/admin"
	"arupa/internal/conf"
	"arupa/internal/errs"
	"arupa/internal/netx"
	"arupa/internal/service"
)

// serviceView is the catalog row returned to the management UI. It combines
// scanned package metadata with the current runtime status.
type serviceView struct {
	Name            string                `json:"name"`
	Version         string                `json:"version"`
	Type            string                `json:"type"`
	ContractVersion int                   `json:"contract_version"`
	Command         string                `json:"command"`
	PackagePath     string                `json:"package_path"`
	Config          serviceConfigView     `json:"config"`
	Metadata        map[string]any        `json:"metadata,omitempty"`
	Status          service.ServiceStatus `json:"status"`
	RetryCount      int                   `json:"retry_count"`
	NextRetryAt     *time.Time            `json:"next_retry_at,omitempty"`
	LastExit        *service.ExitResult   `json:"last_exit,omitempty"`
	LastError       string                `json:"last_error,omitempty"`
}

// serviceConfigView deliberately keeps Params separate from the normal list
// response. Params may be large or contain credentials.
type serviceConfigView struct {
	Restart   string            `json:"restart"`
	RunAsUser string            `json:"run_as_user,omitempty"`
	Checksum  string            `json:"checksum,omitempty"`
	Allow     []string          `json:"allow,omitempty"`
	Volumes   []string          `json:"volumes"`
	Params    map[string]string `json:"params,omitempty"`
}

type serviceListInclude struct {
	metadata bool
	params   bool
}

// StartService registers service management endpoints used by frontend pages.
// All service endpoints are protected.
func StartService(mux *http.ServeMux, a *admin.Admin) {
	mux.HandleFunc("GET /api/service/discovered", management(conf.APICapabilityService, func(w http.ResponseWriter, r *http.Request) {
		handleServiceDiscovered(w, r, a)
	}))
	mux.HandleFunc("GET /api/service/running", management(conf.APICapabilityService, func(w http.ResponseWriter, _ *http.Request) {
		_ = netx.WriteSuccess(w, "Running services fetched", map[string]any{
			"services": a.Running(),
		})
	}))
	mux.HandleFunc("GET /api/service/detail/{name}", management(conf.APICapabilityService, func(w http.ResponseWriter, r *http.Request) {
		handleServiceDetail(w, r, a)
	}))
	mux.HandleFunc("POST /api/service/start/{name}", management(conf.APICapabilityService, func(w http.ResponseWriter, r *http.Request) {
		name := servicePathName(r)
		if err := a.StartService(name); err != nil {
			fail(w, err)
			return
		}
		_ = netx.WriteSuccess(w, "Service started", map[string]any{"name": name})
	}))
	mux.HandleFunc("POST /api/service/stop/{name}", management(conf.APICapabilityService, func(w http.ResponseWriter, r *http.Request) {
		name := servicePathName(r)
		if err := a.StopService(name); err != nil {
			fail(w, err)
			return
		}
		_ = netx.WriteSuccess(w, "Service stopped", map[string]any{"name": name})
	}))
	mux.HandleFunc("POST /api/service/restart/{name}", management(conf.APICapabilityService, func(w http.ResponseWriter, r *http.Request) {
		name := servicePathName(r)
		if err := a.RestartService(name); err != nil {
			fail(w, err)
			return
		}
		_ = netx.WriteSuccess(w, "Service restarted", map[string]any{"name": name})
	}))
	startServiceConfig(mux, a)
}

func servicePathName(r *http.Request) string {
	return strings.TrimSpace(r.PathValue("name"))
}

// handleServiceDiscovered scans the service directory and returns the
// lightweight discovered-service projection.
func handleServiceDiscovered(w http.ResponseWriter, r *http.Request, a *admin.Admin) {
	include, err := parseServiceListInclude(r)
	if err != nil {
		fail(w, err)
		return
	}
	entries, err := a.Discovered()
	if err != nil {
		fail(w, err)
		return
	}
	services := make([]serviceView, 0, len(entries))
	for _, entry := range entries {
		services = append(services, newServiceView(entry, include))
	}
	_ = netx.WriteSuccess(w, "Discovered services fetched", map[string]any{
		"services": services,
	})
}

// handleServiceDetail validates include before the directory is scanned.
func handleServiceDetail(w http.ResponseWriter, r *http.Request, a *admin.Admin) {
	include, err := parseServiceListInclude(r)
	if err != nil {
		fail(w, err)
		return
	}
	entry, err := a.ServiceDetail(servicePathName(r))
	if err != nil {
		fail(w, err)
		return
	}
	_ = netx.WriteSuccess(w, "Service fetched", newServiceView(entry, include))
}

// parseServiceListInclude parses additive response fields from repeated and
// comma-separated include query parameters. The default response contains
// neither metadata nor params.
func parseServiceListInclude(r *http.Request) (serviceListInclude, error) {
	var include serviceListInclude
	for _, value := range r.URL.Query()["include"] {
		for _, field := range strings.Split(value, ",") {
			switch strings.ToLower(strings.TrimSpace(field)) {
			case "":
				continue
			case "metadata":
				include.metadata = true
			case "params":
				include.params = true
			default:
				return serviceListInclude{}, errs.Newf(errs.KindInvalid, CodeInvalidQuery,
					"unsupported include field %q", field).WithField("include")
			}
		}
	}
	return include, nil
}

func newServiceView(entry service.ServiceEntry, include serviceListInclude) serviceView {
	config := serviceConfigView{
		Restart:   entry.Config.Restart,
		RunAsUser: entry.Config.RunAsUser,
		Checksum:  entry.Config.Checksum,
		Allow:     entry.Config.Allow,
		Volumes:   entry.Config.Volumes,
	}
	if include.params {
		config.Params = entry.Config.Params
	}

	view := serviceView{
		Name:            entry.Name,
		Version:         entry.Version,
		Type:            string(entry.Type),
		ContractVersion: entry.ContractVersion,
		Command:         entry.Command,
		PackagePath:     entry.PackagePath,
		Config:          config,
		Status:          entry.Status,
		RetryCount:      entry.RetryCount, NextRetryAt: entry.NextRetryAt, LastExit: entry.LastExit, LastError: entry.LastError,
	}
	if include.metadata {
		view.Metadata = entry.Metadata
	}
	return view
}
