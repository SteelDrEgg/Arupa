package service

import (
	"os"
	"strings"

	"arupa/internal/conf"
	"arupa/internal/errs"
	"arupa/internal/service/spec"
)

// Manager implements spec.ParamsStore for the Host API.
var _ spec.ParamsStore = (*Manager)(nil)

// PatchServiceParams persists a caller-scoped Params patch and refreshes runtime
// config snapshots used by future starts.
func (m *Manager) PatchServiceParams(name string, patch spec.ParamsPatch) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errs.New(errs.KindInvalid, spec.CodeNameRequired, "service name is required")
	}
	if name == defaultServiceName {
		return errs.New(errs.KindForbidden, spec.CodeInvalidOwner, "default service params cannot be patched by a service")
	}
	operations := make([]conf.Operation, 0, len(patch.Set)+len(patch.Delete))
	for _, key := range patch.Delete {
		operations = append(operations, conf.Remove(conf.JoinPath(
			string(conf.ConfigFieldServices), name, string(conf.ServiceFieldParams), key,
		)))
	}
	for key, value := range patch.Set {
		operations = append(operations, conf.Set(conf.JoinPath(
			string(conf.ConfigFieldServices), name, string(conf.ServiceFieldParams), key,
		), value))
	}
	return conf.Update(operations...)
}

// GetServiceParams returns the current effective, environment-resolved Params
// for a registered service. The caller identity is established at the protocol
// boundary and is never provided by the service request itself.
func (m *Manager) GetServiceParams(name string) (map[string]string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errs.New(errs.KindInvalid, spec.CodeNameRequired, "service name is required")
	}
	cfg, _, err := launchConfig(name)
	if err != nil {
		return nil, errs.Wrap(errs.KindInvalid, spec.CodeParamsInvalid, err, "service configuration is invalid")
	}
	params, err := cfg.ResolveParams(os.LookupEnv)
	if err != nil {
		return nil, errs.From(err, errs.KindInvalid, spec.CodeParamsInvalid)
	}
	return params, nil
}
