// Package runner starts service runtimes and owns backend-specific resources.
//
// A load has three phases: prepare (package checks, temp directory policy,
// checksum, params), launch (static manifest, or a gRPC/WASM backend) and, for
// runtime backends, register (bindings, host broker, Register handshake,
// identity check). Anything acquired along the way is released through an
// explicit rollback stack.
package runner

import (
	"context"
	"fmt"
	"time"

	"arupa/internal/service/binding"
	"arupa/internal/service/catalog"
	"arupa/internal/service/host"
	"arupa/internal/service/instance"
	"arupa/internal/service/spec"

	goservice "github.com/SteelDrEgg/go-plugin"
)

// handshake is shared with gRPC services. Services must use the same values.
var handshake = goservice.HandshakeConfig{
	ProtocolVersion:  spec.ContractVersion,
	MagicCookieKey:   "ARUPA_SERVICE",
	MagicCookieValue: "arupa-service-v2",
}

const (
	// defaultRegisterTimeout bounds the host control-plane wait for service
	// registration.
	defaultRegisterTimeout = 15 * time.Second
	// rollbackTimeout bounds backend cleanup after a failed load.
	rollbackTimeout = 5 * time.Second
)

type Options struct {
	API      *host.API
	Bindings *binding.Controller
	// AllowUnpacked is checked on every load. Nil disallows directory packages.
	AllowUnpacked func() bool
	// FileAccess returns the live file volume grants and RunAsUser of a service
	// for its Host file session. Nil grants nothing.
	FileAccess func(service string) (volumes map[string]string, runAsUser string)
	// RegisterTimeout bounds Register calls while loading services. A zero value
	// uses defaultRegisterTimeout; a negative value disables the timeout.
	RegisterTimeout time.Duration
}

type Loader struct {
	api             *host.API
	bindings        *binding.Controller
	registerTimeout time.Duration
	allowUnpacked   func() bool
	fileAccess      func(string) (map[string]string, string)
}

type LoadResult struct {
	Loaded    *instance.Instance
	RootPath  string
	RunAsUser string
	// TempDir is the configured temporary directory actually used by this load.
	// Empty means the service has no temporary filesystem state.
	TempDir string
}

func New(opts Options) (*Loader, error) {
	registerTimeout := opts.RegisterTimeout
	if registerTimeout == 0 {
		registerTimeout = defaultRegisterTimeout
	}
	fileAccess := opts.FileAccess
	if fileAccess == nil {
		fileAccess = func(string) (map[string]string, string) { return nil, "" }
	}
	l := &Loader{
		api:             opts.API,
		bindings:        opts.Bindings,
		registerTimeout: registerTimeout,
		allowUnpacked:   opts.AllowUnpacked,
		fileAccess:      fileAccess,
	}
	if l.bindings == nil {
		return nil, fmt.Errorf("binding controller is required")
	}
	if l.api == nil {
		return nil, fmt.Errorf("host API is required")
	}
	return l, nil
}

// LoadContext bounds startup and preserves a handle if rollback fails. Callers
// must finish cleaning a non-nil Loaded result before attempting another load.
func (l *Loader) LoadContext(
	ctx context.Context,
	scanned catalog.DiscoveredService,
	cfg spec.LaunchConfig,
	tempDir string,
	access func() spec.AccessPolicy,
) (*LoadResult, error) {
	p, err := l.prepare(ctx, scanned, cfg, tempDir)
	if err != nil {
		return nil, err
	}
	if p.info.Type == spec.ServiceTypeStatic {
		return l.loadStatic(ctx, p, access)
	}
	return l.loadRuntime(ctx, p, access)
}

// registerContext returns the host control-plane context used for Register.
func (l *Loader) registerContext(parent context.Context) (context.Context, context.CancelFunc) {
	if l.registerTimeout <= 0 {
		return context.WithCancel(parent)
	}
	return context.WithTimeout(parent, l.registerTimeout)
}
