package conf

import (
	"strings"

	"arupa/internal/errs"
)

func validateVolumes(cfg Config) []*errs.Error {
	var details []*errs.Error
	for _, name := range sortedKeys(cfg.Volumes) {
		field := fieldPath(string(ConfigFieldVolumes), name)
		if strings.TrimSpace(name) == "" {
			details = append(details, valueError(field, "volume name cannot be empty"))
		}
		if strings.TrimSpace(cfg.Volumes[name]) == "" {
			details = append(details, valueError(field, "volume path cannot be empty"))
		}
	}
	for _, service := range sortedKeys(cfg.Services) {
		field := serviceField(service, ServiceFieldVolumes)
		for _, name := range cfg.Services[service].Volumes {
			if strings.TrimSpace(name) == "" {
				details = append(details, valueError(field, "volume name cannot be empty"))
			} else if _, ok := cfg.Volumes[name]; !ok {
				details = append(details, valueError(field, "references undefined volume %q", name))
			}
		}
	}
	return details
}

// GetFileAccess takes one consistent snapshot of the live grants and identity.
// The implicit Content volume is deliberately absent from the returned map.
func GetFileAccess(service string) (volumes map[string]string, runAsUser string) {
	configState.mu.RLock()
	defer configState.mu.RUnlock()
	base := configState.current.Services["default"]
	entry := configState.current.Services[service]
	names := base.Volumes
	runAsUser = base.RunAsUser
	if service != "default" {
		if entry.Volumes != nil {
			names = entry.Volumes
		}
		if strings.TrimSpace(entry.RunAsUser) != "" {
			runAsUser = entry.RunAsUser
		}
	}
	volumes = make(map[string]string, len(names))
	for _, name := range names {
		volumes[name] = configState.current.Volumes[name]
	}
	return volumes, strings.TrimSpace(runAsUser)
}
