package service

import (
	"maps"
	"strings"

	"arupa/internal/conf"
	"arupa/internal/service/spec"
)

const defaultServiceName = "default"

// currentServiceConfig returns the effective configuration of a service:
// Services.default overlaid with Services.<name>.
func currentServiceConfig(name string) conf.Service {
	current, _ := currentServiceOperationConfig(name)
	return current
}

func currentServiceOperationConfig(name string) (conf.Service, string) {
	_, tempDir, services, found := conf.GetServiceSettings(defaultServiceName, name)
	current := conf.Service{}
	if found[0] {
		current = services[0]
	}
	if name != defaultServiceName && found[1] {
		current = mergeServiceConfig(current, services[1])
	}
	current.Restart = strings.TrimSpace(current.Restart)
	current.RunAsUser = strings.TrimSpace(current.RunAsUser)
	current.Checksum = strings.TrimSpace(current.Checksum)
	if current.Params == nil {
		current.Params = map[string]string{}
	}
	return current, tempDir
}

// launchConfig converts the effective configuration into what the runner needs
// to start a service, together with the extraction directory. The checksum is
// parsed here, by the configuration layer that also validates it, so the
// runner only compares digests. An error means the configured checksum is
// invalid (configuration validation normally rejects that earlier).
func launchConfig(name string) (spec.LaunchConfig, string, error) {
	current, tempDir := currentServiceOperationConfig(name)
	digest, _, err := current.SHA256Checksum()
	if err != nil {
		return spec.LaunchConfig{}, tempDir, err
	}
	return spec.LaunchConfig{
		RunAsUser:      current.RunAsUser,
		ChecksumSHA256: digest,
		Params:         maps.Clone(current.Params),
	}, tempDir, nil
}

// restartPolicy converts the effective Restart setting. An error means the
// configured policy is invalid.
func restartPolicy(name string) (spec.RestartPolicy, error) {
	parsed, err := conf.ParseRestartPolicy(currentServiceConfig(name).Restart)
	if err != nil {
		return spec.RestartPolicy{}, err
	}
	policy := spec.RestartPolicy{MaxRetries: parsed.MaxRetries}
	switch parsed.Mode {
	case conf.RestartAlways:
		policy.Mode = spec.RestartAlways
	case conf.RestartOnFailure:
		policy.Mode = spec.RestartOnFailure
	default:
		policy.Mode = spec.RestartNo
	}
	return policy, nil
}

func currentServiceAccess(name string) spec.AccessPolicy {
	allows := conf.GetServiceAllows(defaultServiceName, name)
	groups := allows[0]
	if name != defaultServiceName && allows[1] != nil {
		groups = allows[1]
	}
	return spec.AccessPolicy{Groups: groups}
}

func configuredServiceNames() []string {
	names := conf.GetServiceNames()
	out := names[:0]
	for _, name := range names {
		if name != defaultServiceName {
			out = append(out, name)
		}
	}
	return out
}

func mergeServiceConfig(base, override conf.Service) conf.Service {
	if strings.TrimSpace(override.Restart) != "" {
		base.Restart = override.Restart
	}
	if strings.TrimSpace(override.RunAsUser) != "" {
		base.RunAsUser = override.RunAsUser
	}
	if strings.TrimSpace(override.Checksum) != "" {
		base.Checksum = override.Checksum
	}
	if override.Allow != nil {
		base.Allow = append([]string{}, override.Allow...)
	}
	if override.Volumes != nil {
		base.Volumes = append([]string{}, override.Volumes...)
	}
	if len(override.Params) > 0 {
		if base.Params == nil {
			base.Params = make(map[string]string)
		}
		for key, value := range override.Params {
			base.Params[key] = value
		}
	}
	return base
}
