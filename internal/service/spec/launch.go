package spec

import (
	"fmt"
	"strings"
)

// RestartMode selects when a service is started on boot and restarted after it
// exits.
type RestartMode string

const (
	RestartNo        RestartMode = "no"
	RestartAlways    RestartMode = "always"
	RestartOnFailure RestartMode = "on-failure"
)

// RestartPolicy is the parsed restart behavior of a service. MaxRetries=-1
// means unlimited; zero explicitly disables retries. The initial start is not
// a retry.
type RestartPolicy struct {
	Mode       RestartMode
	MaxRetries int
}

// AutoStart reports whether the policy starts the service on host boot.
func (p RestartPolicy) AutoStart() bool { return p.Mode != RestartNo }

// AllowsRetry reports whether a service that just exited (failed reports an
// abnormal exit or startup failure) may be started again after retries
// consecutive retries.
func (p RestartPolicy) AllowsRetry(failed bool, retries int) bool {
	return (p.Mode == RestartAlways || p.Mode == RestartOnFailure && failed) &&
		(p.MaxRetries < 0 || retries < p.MaxRetries)
}

// LaunchConfig is the effective per-service configuration needed to start one
// runtime session. The composition root converts host configuration into it.
type LaunchConfig struct {
	// RunAsUser is the OS user a gRPC child runs as. Empty means the host user.
	RunAsUser string
	// ChecksumSHA256 is the expected package digest as 64 lowercase hex
	// digits, already parsed and validated by the configuration layer. Empty
	// disables verification.
	ChecksumSHA256 string
	// Params are the configured service parameters. Values of the form
	// "env://NAME" or "env://NAME?" reference environment variables and are
	// expanded by ResolveParams.
	Params map[string]string
}

const (
	envParamPrefix   = "env://"
	envParamOptional = "?"
)

// ResolveParams returns the values a service receives at registration.
//
// A normal value is passed through unchanged. Values in the form
// "env://NAME" are read from the environment and are required. Values in the
// form "env://NAME?" are optional; an unset variable is passed as an empty
// string. lookup is injected so the logic stays deterministic.
func (c LaunchConfig) ResolveParams(lookup func(string) (string, bool)) (map[string]string, error) {
	if lookup == nil {
		return nil, fmt.Errorf("environment lookup is required")
	}
	resolved := make(map[string]string, len(c.Params))
	for key, raw := range c.Params {
		name, optional, isReference, err := parseEnvParamReference(raw)
		if err != nil {
			return nil, fmt.Errorf("param %q: %w", key, err)
		}
		if !isReference {
			resolved[key] = raw
			continue
		}
		value, exists := lookup(name)
		if !exists {
			if optional {
				resolved[key] = ""
				continue
			}
			return nil, fmt.Errorf("required environment variable %q is not set", name)
		}
		resolved[key] = value
	}
	return resolved, nil
}

func parseEnvParamReference(raw string) (name string, optional, isReference bool, err error) {
	if !strings.HasPrefix(raw, envParamPrefix) {
		return "", false, false, nil
	}
	name = strings.TrimPrefix(raw, envParamPrefix)
	if strings.HasSuffix(name, envParamOptional) {
		optional = true
		name = strings.TrimSuffix(name, envParamOptional)
	}
	if name == "" {
		return "", false, true, fmt.Errorf("environment variable name is empty")
	}
	if strings.TrimSpace(name) != name {
		return "", false, true, fmt.Errorf("environment variable name %q contains surrounding whitespace", name)
	}
	return name, optional, true, nil
}
