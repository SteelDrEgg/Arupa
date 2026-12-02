package conf

import (
	"bytes"
	"errors"
	"log/slog"
	"net"
	"sort"
	"strings"
	"time"

	"arupa/internal/errs"
	"arupa/internal/netx"

	"github.com/BurntSushi/toml"
)

// decodeConfig parses and fully validates source. path is only used for error
// positions. Syntax errors are returned alone; all other problems are
// collected into one aggregate error.
func decodeConfig(path string, source []byte) (Config, error) {
	var next Config
	metadata, err := toml.NewDecoder(bytes.NewReader(source)).Decode(&next)
	if err != nil {
		var parseErr toml.ParseError
		if errors.As(err, &parseErr) {
			return Config{}, errs.New(errs.KindInvalid, CodeSyntax, "invalid TOML syntax: "+parseErr.Message).
				WithPos(errs.Pos{File: path, Line: parseErr.Position.Line, Column: parseErr.Position.Col})
		}
		// Type mismatches are not syntax errors.
		return Config{}, invalidConfig([]*errs.Error{
			errs.New(errs.KindInvalid, CodeInvalidValue, err.Error()),
		})
	}
	details := unknownFields(metadata)
	details = append(details, validateConfig(next)...)
	if err := invalidConfig(details); err != nil {
		return Config{}, err
	}
	return next, nil
}

// unknownFields reports every unknown or incorrectly cased key once; keys below
// an already reported key are skipped.
func unknownFields(metadata toml.MetaData) []*errs.Error {
	var details []*errs.Error
	reported := make(map[string]struct{})
	report := func(key toml.Key) {
		for n := 1; n <= len(key); n++ {
			if _, ok := reported[key[:n].String()]; ok {
				return
			}
		}
		reported[key.String()] = struct{}{}
		details = append(details, errs.New(errs.KindInvalid, CodeUnknownField,
			"unknown or incorrectly cased field").WithField(key.String()))
	}
	for _, key := range metadata.Keys() {
		if !validTOMLKey(key) {
			report(key)
		}
	}
	for _, key := range metadata.Undecoded() {
		report(key)
	}
	return details
}

// validateConfig returns every value problem in cfg in a stable order.
func validateConfig(cfg Config) []*errs.Error {
	var details []*errs.Error
	details = append(details, validateListen(cfg.Listen)...)
	details = append(details, validateSessionTTL(cfg.SessionTTL)...)
	details = append(details, validateRouteAllow(cfg.Route.Allow)...)
	details = append(details, validateLog(resolveLog(cfg.Log))...)
	details = append(details, validatePages(cfg.Pages)...)
	details = append(details, validateVolumes(cfg)...)
	details = append(details, validateServices(cfg.ServiceSystem.Services)...)
	return details
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// validateListen checks the form of the listen address only. Empty selects the
// default. The host is not resolved and the port is not probed: whether the
// address can be bound is only known when the kernel starts listening.
func validateListen(raw string) []*errs.Error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	_, port, err := net.SplitHostPort(raw)
	if err != nil {
		return []*errs.Error{valueError(string(ConfigFieldListen), "listen address must be host:port or :port")}
	}
	// LookupPort accepts 0-65535 and service names such as "http" from the
	// local services table; it does not use the network.
	if _, err := net.LookupPort("tcp", port); err != nil {
		return []*errs.Error{valueError(string(ConfigFieldListen), "invalid listen port %q", port)}
	}
	return nil
}

func validateSessionTTL(raw string) []*errs.Error {
	if _, err := parseSessionTTL(raw); err != nil {
		return []*errs.Error{valueError(string(ConfigFieldSessionTTL), "invalid session TTL: %v", err)}
	}
	return nil
}

// parseSessionTTL parses the SessionTTL setting. Empty selects the default and
// any zero duration disables expiry.
func parseSessionTTL(raw string) (time.Duration, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return defaultSessionTTL, nil
	}
	ttl, err := time.ParseDuration(raw)
	if err != nil {
		return 0, errors.New("must be a Go duration such as 24h, or 0 for sessions that never expire")
	}
	if ttl < 0 {
		return 0, errors.New("must not be negative")
	}
	return ttl, nil
}

func validateRouteAllow(allow map[string][]string) []*errs.Error {
	var details []*errs.Error
	for _, pattern := range sortedKeys(allow) {
		if _, err := netx.ParseMethodPathPattern(pattern); err != nil {
			details = append(details, valueError(
				fieldPath(string(ConfigFieldRoute), string(RouteFieldAllow), pattern),
				"invalid route pattern: %v", err))
		}
	}
	return details
}

func validateLog(logCfg LogConfig) []*errs.Error {
	var details []*errs.Error
	switch strings.ToLower(strings.TrimSpace(logCfg.Format)) {
	case "json", "text":
	default:
		details = append(details, valueError(fieldPath(string(ConfigFieldLog), string(LogFieldFormat)),
			"invalid log format %q: must be json or text", logCfg.Format))
	}

	var level slog.Level
	if err := level.UnmarshalText([]byte(strings.TrimSpace(logCfg.Level))); err != nil {
		details = append(details, valueError(fieldPath(string(ConfigFieldLog), string(LogFieldLevel)),
			"invalid log level %q: %v", logCfg.Level, err))
	}
	return details
}

func validateServices(services map[string]Service) []*errs.Error {
	var details []*errs.Error
	for _, name := range sortedKeys(services) {
		service := services[name]
		if _, err := ParseRestartPolicy(service.Restart); err != nil {
			details = append(details, valueError(serviceField(name, ServiceFieldRestart),
				"invalid restart policy: %v", err))
		}
		if _, _, err := service.SHA256Checksum(); err != nil {
			details = append(details, valueError(serviceField(name, ServiceFieldChecksum),
				"invalid checksum: %v", err))
		}
	}
	return details
}

func serviceField(name string, field ServiceField) string {
	return fieldPath(string(ConfigFieldServices), name, string(field))
}

func validTOMLKey(key toml.Key) bool {
	if len(key) == 0 {
		return true
	}
	switch ConfigField(key[0]) {
	case ConfigFieldListen, ConfigFieldSessionTTL, ConfigFieldTLS, ConfigFieldServiceDir, ConfigFieldServiceTempDir, ConfigFieldAllowUnpacked:
		return len(key) == 1
	case ConfigFieldLog:
		if len(key) == 1 {
			return true
		}
		return len(key) == 2 && (LogField(key[1]) == LogFieldFormat || LogField(key[1]) == LogFieldLevel)
	case ConfigFieldAPI:
		if len(key) == 1 {
			return true
		}
		if len(key) != 2 {
			return false
		}
		switch APICapability(key[1]) {
		case APICapabilityUser, APICapabilityGroup, APICapabilityPages,
			APICapabilityAccess, APICapabilityService, APICapabilityLog,
			APICapabilityNetwork:
			return true
		default:
			return false
		}
	case ConfigFieldUsers, ConfigFieldGroups, ConfigFieldPages, ConfigFieldVolumes:
		return len(key) == 1 || len(key) == 2
	case ConfigFieldRoute:
		if len(key) == 1 {
			return true
		}
		return key[1] == string(RouteFieldAllow) && (len(key) == 2 || len(key) == 3)
	case ConfigFieldServices:
		if len(key) <= 2 {
			return true
		}
		switch ServiceField(key[2]) {
		case ServiceFieldRestart, ServiceFieldRunAsUser, ServiceFieldChecksum, ServiceFieldAllow, ServiceFieldVolumes:
			return len(key) == 3
		case ServiceFieldParams:
			return len(key) == 3 || len(key) == 4
		default:
			return false
		}
	default:
		return false
	}
}
