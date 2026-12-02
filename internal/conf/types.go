package conf

type Config struct {
	Listen string `toml:",omitempty"`
	// SessionTTL is a Go duration string for the login session lifetime. Empty
	// selects 24h; any zero duration ("0", "0s") means sessions never expire.
	SessionTTL string    `toml:",omitempty"`
	TLS        bool      `toml:",omitempty"`
	Log        LogConfig `toml:",omitempty"`
	API        APIConfig `toml:",omitempty"`
	Auth
	Route RouteConfig `toml:",omitempty"`
	ServiceSystem
	Pages   map[string]string
	Volumes map[string]string
}

// APIConfig controls which management capabilities are exposed over HTTP.
// Session and kernel reload endpoints are not capability-gated.
type APIConfig struct {
	User    bool `toml:",omitempty"`
	Group   bool `toml:",omitempty"`
	Pages   bool `toml:",omitempty"`
	Access  bool `toml:",omitempty"`
	Service bool `toml:",omitempty"`
	Log     bool `toml:",omitempty"`
	Network bool `toml:",omitempty"`
}

// LogConfig controls the process-wide structured log output.
// Format is either "json" or "text"; Level follows slog's level names.
type LogConfig struct {
	Format string `toml:",omitempty"`
	Level  string `toml:",omitempty"`
}

type Auth struct {
	Users  map[string]string
	Groups map[string][]string
}

// RouteConfig contains host-level access rules. Rules are matched before the
// request reaches either a host handler or a service handler. Patterns are
// exact unless they end in "/", which selects a subtree; "/*" is unsupported.
type RouteConfig struct {
	Allow map[string][]string
}

// ServiceSystem holds service manager configuration and per-service policy.
type ServiceSystem struct {
	// ServiceDir is the directory scanned for service packages.
	ServiceDir string `toml:",omitempty"`
	// AllowUnpacked permits loading unpacked service directories in place.
	// It does not enable file watching or automatic reloads.
	AllowUnpacked bool `toml:",omitempty"`
	// ServiceTempDir is where service packages are extracted at load time.
	// Unpacked gRPC services also place inherited listener state here.
	ServiceTempDir string `toml:",omitempty"`
	// Services maps service name to configuration. Names have no special meaning
	// to conf; the service manager interprets "default" as a runtime base.
	Services map[string]Service
}

// Service controls runtime behavior from [Services.<name>].
type Service struct {
	// Restart is no, always, or on-failure[:max-retries]. Always and on-failure
	// also enable startup when the host boots. Legacy boolean aliases are accepted.
	Restart string `json:"restart" toml:",omitempty"`
	// RunAsUser controls file access identity and the OS user of gRPC processes.
	// Empty means the service runs as the current arupa process user.
	RunAsUser string `json:"run_as_user,omitempty" toml:",omitempty"`
	// Checksum is the optional SHA-256 digest of the complete .plg package.
	// It must use the form "sha256:<64 lowercase-or-uppercase hex digits>".
	// An empty value disables package integrity checking.
	// Configured checksums reject unpacked directory packages.
	Checksum string `json:"checksum,omitempty" toml:",omitempty"`
	// Allow lists groups that may access the service as a whole. Nil means
	// unspecified; an explicit empty list leaves the service open.
	Allow []string `json:"allow,omitempty"`
	// Volumes lists named host volumes. Nil inherits defaults; [] grants none.
	Volumes []string `json:"volumes,omitempty"`
	// Params are arbitrary string config values passed directly to the service
	// at registration, from [Services.<name>.params].
	Params map[string]string `json:"params,omitempty"`
}
