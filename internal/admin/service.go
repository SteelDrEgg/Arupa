package admin

import (
	"errors"
	"io/fs"
	"os"
	"strings"

	"arupa/internal/conf"
	"arupa/internal/errs"
	"arupa/internal/service"
	"arupa/internal/service/spec"
)

// Optional is a PATCH field that distinguishes absent, null and a value.
type Optional[T any] struct {
	Present bool
	Null    bool
	Value   T
}

// ServiceConfigPatch is a partial update of one Services entry. Absent fields
// are left alone; null (or an empty string) removes a field.
type ServiceConfigPatch struct {
	Restart   Optional[string]
	RunAsUser Optional[string]
	Checksum  Optional[string]
	Allow     Optional[[]string]
	Volumes   Optional[[]string]
}

// ServiceConfig is the explicit configuration override of one service.
// Configured is false when the service has no entry in Services.
type ServiceConfig struct {
	Name       string
	Configured bool
	Config     conf.Service
}

// ServiceDirResult is the outcome of changing ServiceDir.
type ServiceDirResult struct {
	Dir             string
	DiscoveredCount int
}

// Discovered scans the service directory and returns the discovered services.
func (a *Admin) Discovered() ([]service.ServiceEntry, error) {
	if err := a.scan(); err != nil {
		return nil, err
	}
	return a.services.Entries(), nil
}

// Running returns the registered runtime instances without scanning.
func (a *Admin) Running() []*spec.ServiceRecord {
	return a.services.Running()
}

// ServiceDetail scans the service directory and returns one discovered
// service.
func (a *Admin) ServiceDetail(name string) (service.ServiceEntry, error) {
	if err := requireName(name); err != nil {
		return service.ServiceEntry{}, err
	}
	if err := a.scan(); err != nil {
		return service.ServiceEntry{}, err
	}
	for _, entry := range a.services.Entries() {
		if entry.Name == name {
			return entry, nil
		}
	}
	return service.ServiceEntry{}, errs.New(errs.KindNotFound, spec.CodeNotFound, "service not found")
}

// StartService starts a service.
func (a *Admin) StartService(name string) error {
	if err := requireName(name); err != nil {
		return err
	}
	if err := a.services.Start(name); err != nil {
		return errs.From(err, errs.KindFailed, spec.CodeStartFailed)
	}
	return nil
}

// StopService stops a service.
func (a *Admin) StopService(name string) error {
	if err := requireName(name); err != nil {
		return err
	}
	if err := a.services.Stop(name); err != nil {
		return errs.From(err, errs.KindFailed, spec.CodeStopFailed)
	}
	return nil
}

// RestartService restarts a service.
func (a *Admin) RestartService(name string) error {
	if err := requireName(name); err != nil {
		return err
	}
	if err := a.services.Restart(name); err != nil {
		return errs.From(err, errs.KindFailed, spec.CodeStartFailed)
	}
	return nil
}

// ServiceDir returns the configured service directory.
func (a *Admin) ServiceDir() string {
	dir, _ := conf.GetServicePaths()
	return dir
}

// SetServiceDir creates the directory, persists it as ServiceDir and rescans.
// The order matters: a directory that cannot be created is never persisted,
// and a failed scan leaves the new value persisted.
func (a *Admin) SetServiceDir(dir string) (ServiceDirResult, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return ServiceDirResult{}, missing("service_dir")
	}
	if err := makeDir("service_dir", dir); err != nil {
		return ServiceDirResult{}, err
	}
	if err := conf.Update(conf.Set(conf.JoinPath(string(conf.ConfigFieldServiceDir)), dir)); err != nil {
		return ServiceDirResult{}, fromConf(err)
	}
	if err := a.scan(); err != nil {
		return ServiceDirResult{}, err
	}
	return ServiceDirResult{Dir: a.ServiceDir(), DiscoveredCount: len(a.services.Entries())}, nil
}

// TempDir returns the configured temporary directory and whether a running
// service was loaded with a different one.
func (a *Admin) TempDir() Setting[string] {
	_, dir := conf.GetServicePaths()
	return Setting[string]{Value: dir, RequiresRestart: a.services.TempDirRequiresRestart()}
}

// SetTempDir creates the directory and persists it as ServiceTempDir.
func (a *Admin) SetTempDir(dir string) (Setting[string], error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return Setting[string]{}, missing("temp_dir")
	}
	if err := makeDir("temp_dir", dir); err != nil {
		return Setting[string]{}, err
	}
	if err := conf.Update(conf.Set(conf.JoinPath(string(conf.ConfigFieldServiceTempDir)), dir)); err != nil {
		return Setting[string]{}, fromConf(err)
	}
	return a.TempDir(), nil
}

// ServiceConfig returns the explicit override of a service.
func (a *Admin) ServiceConfig(name string) (ServiceConfig, error) {
	if err := requireName(name); err != nil {
		return ServiceConfig{}, err
	}
	configs, found := conf.GetServices(name)
	if !found[0] {
		return ServiceConfig{Name: name}, nil
	}
	return ServiceConfig{Name: name, Configured: true, Config: configs[0]}, nil
}

// PatchServiceConfig applies a partial update to the Services entry in one
// configuration transaction and returns the result.
func (a *Admin) PatchServiceConfig(name string, patch ServiceConfigPatch) (ServiceConfig, error) {
	if err := requireName(name); err != nil {
		return ServiceConfig{}, err
	}
	operations := make([]conf.Operation, 0, 5)
	appendString := func(field conf.ServiceField, value Optional[string]) {
		if !value.Present {
			return
		}
		path := conf.JoinPath(string(conf.ConfigFieldServices), name, string(field))
		if value.Null || strings.TrimSpace(value.Value) == "" {
			operations = append(operations, conf.Remove(path))
		} else {
			operations = append(operations, conf.Set(path, strings.TrimSpace(value.Value)))
		}
	}
	appendList := func(field conf.ServiceField, value Optional[[]string]) {
		if !value.Present {
			return
		}
		path := conf.JoinPath(string(conf.ConfigFieldServices), name, string(field))
		if value.Null {
			operations = append(operations, conf.Remove(path))
		} else {
			operations = append(operations, conf.Set(path, cloneStrings(value.Value)))
		}
	}
	appendString(conf.ServiceFieldRestart, patch.Restart)
	appendString(conf.ServiceFieldRunAsUser, patch.RunAsUser)
	appendString(conf.ServiceFieldChecksum, patch.Checksum)
	appendList(conf.ServiceFieldAllow, patch.Allow)
	appendList(conf.ServiceFieldVolumes, patch.Volumes)
	if len(operations) == 0 {
		return ServiceConfig{}, errs.New(errs.KindInvalid, CodeEmptyPatch, "at least one service config field is required")
	}
	if err := conf.Update(operations...); err != nil {
		return ServiceConfig{}, fromConf(err)
	}
	configs, found := conf.GetServices(name)
	return ServiceConfig{Name: name, Configured: found[0], Config: configs[0]}, nil
}

// DeleteServiceConfig removes the Services entry of a service.
func (a *Admin) DeleteServiceConfig(name string) error {
	if err := requireName(name); err != nil {
		return err
	}
	if err := conf.Update(conf.Remove(conf.JoinPath(string(conf.ConfigFieldServices), name))); err != nil {
		return fromConf(err)
	}
	return nil
}

// ServiceParams returns the explicit Params of a service.
func (a *Admin) ServiceParams(name string) (map[string]string, error) {
	if err := requireName(name); err != nil {
		return nil, err
	}
	configs, _ := conf.GetServices(name)
	return configs[0].Params, nil
}

// PatchServiceParams removes and sets Params keys in one configuration
// transaction (removals first) and returns the resulting Params.
func (a *Admin) PatchServiceParams(name string, set map[string]string, remove []string) (map[string]string, error) {
	if err := requireName(name); err != nil {
		return nil, err
	}
	params := func(key string) string {
		return conf.JoinPath(string(conf.ConfigFieldServices), name, string(conf.ServiceFieldParams), key)
	}
	operations := make([]conf.Operation, 0, len(remove)+len(set))
	for _, key := range remove {
		operations = append(operations, conf.Remove(params(key)))
	}
	for key, value := range set {
		operations = append(operations, conf.Set(params(key), value))
	}
	if len(operations) == 0 {
		return nil, errs.New(errs.KindInvalid, CodeEmptyPatch, "at least one params operation is required")
	}
	if err := conf.Update(operations...); err != nil {
		return nil, fromConf(err)
	}
	configs, _ := conf.GetServices(name)
	return configs[0].Params, nil
}

func (a *Admin) scan() error {
	if err := a.services.Scan(); err != nil {
		return errs.From(err, errs.KindInternal, spec.CodeScanFailed)
	}
	return nil
}

func requireName(name string) error {
	if name == "" {
		return errs.New(errs.KindInvalid, spec.CodeNameRequired, "service name is required")
	}
	return nil
}

// makeDir creates dir. The message names the field and the OS reason but
// never the path; the full OS error is kept as the cause.
func makeDir(field, dir string) error {
	err := os.MkdirAll(dir, 0o755)
	if err == nil {
		return nil
	}
	message := field + " is not usable"
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		message += ": " + pathErr.Err.Error()
	}
	return errs.Wrap(errs.KindInvalid, CodeDirInvalid, err, message).WithField(field)
}
