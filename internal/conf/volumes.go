package conf

import (
	"fmt"
	"strings"
)

func validateVolumes(cfg Config) error {
	for name, path := range cfg.Volumes {
		if strings.TrimSpace(name) == "" || strings.TrimSpace(path) == "" {
			return fmt.Errorf("Volumes requires non-empty names and paths")
		}
	}
	for service, cfgService := range cfg.Services {
		for _, name := range cfgService.Volumes {
			if strings.TrimSpace(name) == "" {
				return fmt.Errorf("Services.%s.Volumes cannot contain an empty name", service)
			}
			if _, ok := cfg.Volumes[name]; !ok {
				return fmt.Errorf("Services.%s.Volumes references undefined volume %q", service, name)
			}
		}
	}
	return nil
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

func (e *configEditor) applyVolumes(operation Operation, segments []string) error {
	// The map is small, and cloning here keeps transactions copy-on-write.
	volumes := cloneStrings(e.next.Volumes)
	if len(segments) == 0 {
		switch operation.Type {
		case OperationRemove:
			volumes = nil
		case OperationSet:
			value, ok := operation.Value.(map[string]string)
			if !ok {
				return fmt.Errorf("expected map[string]string, got %T", operation.Value)
			}
			volumes = cloneStrings(value)
		default:
			return fmt.Errorf("unknown operation type %d", operation.Type)
		}
	} else {
		if len(segments) != 1 || strings.TrimSpace(segments[0]) == "" {
			return fmt.Errorf("Volumes requires one non-empty name")
		}
		if volumes == nil {
			volumes = make(map[string]string)
		}
		switch operation.Type {
		case OperationRemove:
			delete(volumes, segments[0])
		case OperationSet:
			value, ok := operation.Value.(string)
			if !ok {
				return fmt.Errorf("expected string, got %T", operation.Value)
			}
			volumes[segments[0]] = value
		default:
			return fmt.Errorf("unknown operation type %d", operation.Type)
		}
	}
	e.next.Volumes = volumes
	return nil
}
