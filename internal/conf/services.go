package conf

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
)

// SHA256Checksum returns the normalized expected package digest. An empty
// Checksum disables verification. Configuration validation uses it, and the
// service composition root passes the parsed digest to the runner.
func (p Service) SHA256Checksum() (digest string, enabled bool, err error) {
	raw := strings.TrimSpace(p.Checksum)
	if raw == "" {
		return "", false, nil
	}

	algorithm, digest, found := strings.Cut(raw, ":")
	if !found || !strings.EqualFold(algorithm, "sha256") {
		return "", false, fmt.Errorf("must use sha256:<64 hexadecimal digits>")
	}
	decoded, err := hex.DecodeString(digest)
	if err != nil || len(decoded) != sha256.Size {
		return "", false, fmt.Errorf("must use sha256:<64 hexadecimal digits>")
	}
	return strings.ToLower(digest), true, nil
}

// AutoStart reports whether this service config enables automatic startup.
func (p Service) AutoStart() bool {
	policy, err := ParseRestartPolicy(p.Restart)
	return err == nil && policy.Mode != RestartNo
}

func cloneService(p Service) Service {
	out := Service{
		Restart:   p.Restart,
		RunAsUser: p.RunAsUser,
		Checksum:  p.Checksum,
		Allow:     cloneSlice(p.Allow),
		Volumes:   cloneSlice(p.Volumes),
	}
	if p.Params != nil {
		out.Params = make(map[string]string, len(p.Params))
		for k, v := range p.Params {
			out.Params[k] = v
		}
	}
	return out
}

type RestartMode string

const (
	RestartNo        RestartMode = "no"
	RestartAlways    RestartMode = "always"
	RestartOnFailure RestartMode = "on-failure"
)

// RestartPolicy is the parsed service policy. MaxRetries=-1 means unlimited;
// zero explicitly disables retries. The initial start is not a retry.
type RestartPolicy struct {
	Mode       RestartMode
	MaxRetries int
}

func ParseRestartPolicy(value string) (RestartPolicy, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	switch value {
	case "", "no", "false", "off", "disable", "disabled", "0":
		return RestartPolicy{Mode: RestartNo}, nil
	case "always", "yes", "true", "on", "enable", "enabled", "1":
		return RestartPolicy{Mode: RestartAlways, MaxRetries: -1}, nil
	case "on-failure":
		return RestartPolicy{Mode: RestartOnFailure, MaxRetries: -1}, nil
	}
	mode, limit, found := strings.Cut(value, ":")
	if found && mode == string(RestartOnFailure) && limit != "" {
		valid := true
		for _, digit := range limit {
			if digit < '0' || digit > '9' {
				valid = false
			}
		}
		count, err := strconv.Atoi(limit)
		if valid && err == nil {
			return RestartPolicy{Mode: RestartOnFailure, MaxRetries: count}, nil
		}
	}
	return RestartPolicy{}, fmt.Errorf("must be no, always, or on-failure[:non-negative retries]")
}
