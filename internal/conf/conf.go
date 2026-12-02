package conf

import (
	"errors"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

// defaultSessionTTL applies when SessionTTL is unset.
const defaultSessionTTL = 24 * time.Hour

var defaults = Config{
	Listen: ":8080",
	Log: LogConfig{
		Format: "json",
		Level:  "info",
	},
	ServiceSystem: ServiceSystem{
		ServiceDir:     "services",
		ServiceTempDir: "tmp",
	},
}

var configState = struct {
	mu           sync.RWMutex
	path         string
	current      Config
	groupsByUser map[string][]string
}{}

// LoadConfig selects path as the persistent configuration file and loads it.
// A missing file is created empty; hard-coded defaults remain implicit.
func LoadConfig(path string) error {
	configState.mu.Lock()
	defer configState.mu.Unlock()

	previousPath := configState.path
	configState.path = path
	loaded := false
	defer func() {
		if !loaded {
			configState.path = previousPath
		}
	}()

	_, err := os.Stat(path)
	switch {
	case err == nil:
	case errors.Is(err, os.ErrNotExist):
		file, createErr := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if createErr == nil {
			if closeErr := file.Close(); closeErr != nil {
				return ioError("failed to create configuration file", closeErr)
			}
			publishLocked(Config{})
			loaded = true
			return nil
		}
		if !errors.Is(createErr, os.ErrExist) {
			return ioError("failed to create configuration file", createErr)
		}
	default:
		return ioError("failed to read configuration file", err)
	}

	if err := reloadLocked(); err != nil {
		return err
	}
	loaded = true
	return nil
}

// Reload atomically replaces the in-memory configuration with the complete
// contents of the selected config file. Missing fields are removed.
func Reload() error {
	configState.mu.Lock()
	defer configState.mu.Unlock()
	return reloadLocked()
}

func reloadLocked() error {
	source, err := readConfigLocked()
	if err != nil {
		return err
	}
	next, err := decodeConfig(configState.path, source)
	if err != nil {
		return err
	}

	publishLocked(next)
	return nil
}

func publishLocked(next Config) {
	configState.current = next
	configState.groupsByUser = indexGroupsByUser(next.Auth.Groups)
}

func indexGroupsByUser(groups map[string][]string) map[string][]string {
	if len(groups) == 0 {
		return nil
	}

	index := make(map[string][]string)
	for group, users := range groups {
		seen := make(map[string]struct{}, len(users))
		for _, username := range users {
			if _, duplicate := seen[username]; duplicate {
				continue
			}
			seen[username] = struct{}{}
			index[username] = append(index[username], group)
		}
	}
	for username := range index {
		sort.Strings(index[username])
	}
	return index
}

// APIEnabled reports whether a management capability is currently exposed.
func APIEnabled(capability APICapability) bool {
	configState.mu.RLock()
	defer configState.mu.RUnlock()

	switch capability {
	case APICapabilityUser:
		return configState.current.API.User
	case APICapabilityGroup:
		return configState.current.API.Group
	case APICapabilityPages:
		return configState.current.API.Pages
	case APICapabilityAccess:
		return configState.current.API.Access
	case APICapabilityService:
		return configState.current.API.Service
	case APICapabilityLog:
		return configState.current.API.Log
	case APICapabilityNetwork:
		return configState.current.API.Network
	default:
		return false
	}
}

// GetListen returns the configured listen address or the hard-coded default.
func GetListen() string {
	configState.mu.RLock()
	defer configState.mu.RUnlock()
	if value := strings.TrimSpace(configState.current.Listen); value != "" {
		return value
	}
	return defaults.Listen
}

// GetSessionTTL returns the lifetime of a new login session. Zero means the
// session never expires; an unset value selects the 24 hour default.
func GetSessionTTL() time.Duration {
	configState.mu.RLock()
	raw := configState.current.SessionTTL
	configState.mu.RUnlock()
	ttl, err := parseSessionTTL(raw)
	if err != nil {
		return defaultSessionTTL
	}
	return ttl
}

// GetTLS reports whether the kernel should create its listener with TLS.
func GetTLS() bool {
	configState.mu.RLock()
	defer configState.mu.RUnlock()
	return configState.current.TLS
}

// GetLog returns the effective logging configuration.
func GetLog() LogConfig {
	configState.mu.RLock()
	defer configState.mu.RUnlock()
	return resolveLog(configState.current.Log)
}

func resolveLog(current LogConfig) LogConfig {
	if strings.TrimSpace(current.Format) == "" {
		current.Format = defaults.Log.Format
	}
	if strings.TrimSpace(current.Level) == "" {
		current.Level = defaults.Log.Level
	}
	return current
}

// GetUserPasswordHash returns the stored password hash without cloning all
// users. It is intended for authentication, not management API responses.
func GetUserPasswordHash(username string) (string, bool) {
	configState.mu.RLock()
	defer configState.mu.RUnlock()
	hash, ok := configState.current.Auth.Users[username]
	return hash, ok
}

// GetGroupsForUser returns the current reverse group membership for username.
// The result is derived from Groups and is valid even when Users does not
// contain username, preserving the current session behavior.
func GetGroupsForUser(username string) []string {
	configState.mu.RLock()
	defer configState.mu.RUnlock()
	return cloneSlice(configState.groupsByUser[username])
}

// GetUsersWithGroups returns configured usernames and their derived group
// memberships without exposing password hashes.
func GetUsersWithGroups() map[string][]string {
	configState.mu.RLock()
	defer configState.mu.RUnlock()

	out := make(map[string][]string, len(configState.current.Auth.Users))
	for username := range configState.current.Auth.Users {
		out[username] = cloneSlice(configState.groupsByUser[username])
	}
	return out
}

// GetUserWithGroups returns one configured username and its derived groups.
func GetUserWithGroups(username string) ([]string, bool) {
	configState.mu.RLock()
	defer configState.mu.RUnlock()
	if _, ok := configState.current.Auth.Users[username]; !ok {
		return nil, false
	}
	return cloneSlice(configState.groupsByUser[username]), true
}

// GetGroups returns a copy of the configured group membership.
func GetGroups() map[string][]string {
	configState.mu.RLock()
	defer configState.mu.RUnlock()
	return cloneStringSlices(configState.current.Auth.Groups)
}

// GetRouteAllow returns a copy of the host-level route rules.
func GetRouteAllow() map[string][]string {
	configState.mu.RLock()
	defer configState.mu.RUnlock()
	return cloneStringSlices(configState.current.Route.Allow)
}

// GetAllowUnpacked reports whether unpacked service directories may be loaded.
func GetAllowUnpacked() bool {
	configState.mu.RLock()
	defer configState.mu.RUnlock()
	return configState.current.ServiceSystem.AllowUnpacked
}

// GetServicePaths returns the effective package and extraction directories.
func GetServicePaths() (serviceDir, serviceTempDir string) {
	configState.mu.RLock()
	defer configState.mu.RUnlock()
	return servicePathsLocked()
}

func servicePathsLocked() (serviceDir, serviceTempDir string) {
	serviceDir = strings.TrimSpace(configState.current.ServiceSystem.ServiceDir)
	if serviceDir == "" {
		serviceDir = defaults.ServiceSystem.ServiceDir
	}
	serviceTempDir = strings.TrimSpace(configState.current.ServiceSystem.ServiceTempDir)
	if serviceTempDir == "" {
		serviceTempDir = defaults.ServiceSystem.ServiceTempDir
	}
	return serviceDir, serviceTempDir
}

// GetServices returns copies of the explicitly configured services in the same
// order as names. Missing names produce a zero Service and false.
func GetServices(names ...string) ([]Service, []bool) {
	configState.mu.RLock()
	defer configState.mu.RUnlock()
	return servicesLocked(names)
}

func servicesLocked(names []string) ([]Service, []bool) {
	services := make([]Service, len(names))
	found := make([]bool, len(names))
	for index, name := range names {
		service, ok := configState.current.ServiceSystem.Services[name]
		if !ok {
			continue
		}
		services[index] = cloneService(service)
		found[index] = true
	}
	return services, found
}

// GetServiceSettings returns the effective paths and requested explicit
// services from one read of the current configuration. It is intended for a
// service operation that needs these values to remain mutually consistent.
func GetServiceSettings(names ...string) (
	serviceDir string,
	serviceTempDir string,
	services []Service,
	found []bool,
) {
	configState.mu.RLock()
	defer configState.mu.RUnlock()

	serviceDir, serviceTempDir = servicePathsLocked()
	services, found = servicesLocked(names)
	return serviceDir, serviceTempDir, services, found
}

// GetServiceAllows returns copies of only the Allow fields for the requested
// service names. A nil entry means the service did not explicitly configure it.
func GetServiceAllows(names ...string) [][]string {
	configState.mu.RLock()
	defer configState.mu.RUnlock()

	out := make([][]string, len(names))
	for index, name := range names {
		if service, ok := configState.current.ServiceSystem.Services[name]; ok {
			out[index] = cloneSlice(service.Allow)
		}
	}
	return out
}

// GetServiceNames returns all explicitly configured service names. The conf
// package treats every name uniformly; callers decide whether a name such as
// "default" has domain-specific meaning.
func GetServiceNames() []string {
	configState.mu.RLock()
	defer configState.mu.RUnlock()

	out := make([]string, 0, len(configState.current.ServiceSystem.Services))
	for name := range configState.current.ServiceSystem.Services {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func cloneStrings(values map[string]string) map[string]string {
	if values == nil {
		return nil
	}
	out := make(map[string]string, len(values))
	for key, value := range values {
		out[key] = value
	}
	return out
}

func cloneStringSlices(values map[string][]string) map[string][]string {
	if values == nil {
		return nil
	}
	out := make(map[string][]string, len(values))
	for key, value := range values {
		out[key] = cloneSlice(value)
	}
	return out
}

func cloneSlice(values []string) []string {
	if values == nil {
		return nil
	}
	out := make([]string, len(values))
	copy(out, values)
	return out
}
