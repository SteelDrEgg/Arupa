package service

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sort"

	"arupa/internal/conf"
	"arupa/internal/netx"
	"arupa/internal/service/binding"
	"arupa/internal/service/catalog"
	"arupa/internal/service/host"
	serviceregistry "arupa/internal/service/registry"
	"arupa/internal/service/route"
	"arupa/internal/service/runner"
	"arupa/internal/service/socketio"
	"arupa/internal/service/spec"
	"arupa/internal/service/supervisor"
	"arupa/internal/service/transport"
)

// Options configures a Manager.
type Options struct {
	// Mux receives the service HTTP dispatcher fallback. Host routes registered
	// on more specific patterns keep precedence over service routes.
	Mux *http.ServeMux
	// Socket is the global Socket.IO server services attach namespaces to. Required.
	Socket *netx.Socket
	// Logger is used for host and service logs. Optional.
	Logger *slog.Logger
	// ReservedHTTP lists kernel-owned paths that services may not claim. A path
	// ending in "/" reserves its whole subtree.
	ReservedHTTP []string
}

// Manager is the public facade for the service system.
//
// The heavy pieces live behind narrower collaborators: catalog scanning,
// backend loading, lifecycle state, and HTTP/static/socket registration. Keep
// this type boring; it is the object other packages depend on. All methods
// return classified *errs.Error values; see README.md for the codes.
type Manager struct {
	registry *serviceregistry.Registry
	routes   *route.Registry
	runtime  *supervisor.Supervisor
}

// NewManager builds a service manager and registers its HTTP dispatcher.
func NewManager(opts Options) (*Manager, error) {
	if opts.Mux == nil {
		return nil, fmt.Errorf("mux is required")
	}
	if opts.Socket == nil {
		return nil, fmt.Errorf("socket is required")
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	managerLog := logger.With("component", "kernel", "from", "service_manager")

	store := host.NewStore()
	registry := serviceregistry.New(store)
	socketBridge := socketio.New(opts.Socket, logger)
	transports := transport.NewRegistry()
	routes := route.NewRegistry(route.Options{
		Transports: transports,
		Socket:     socketBridge,
		Logger:     logger,
		ErrorPage:  conf.GetPagePath,
	})
	if err := routes.Reserve("kernel", opts.ReservedHTTP...); err != nil {
		return nil, err
	}
	bindings := binding.NewController(transports, routes, func(owner spec.BindingOwner) {
		record := owner.SnapshotRecord()
		if record != nil && registry.Has(record.InstanceID) {
			registry.Add(record)
		}
	})
	api := host.NewAPI(store, socketBridge, logger)
	api.SetResourceRegistrar(bindings)
	loader, err := runner.New(runner.Options{
		API:           api,
		Bindings:      bindings,
		AllowUnpacked: conf.GetAllowUnpacked,
		FileAccess:    conf.GetFileAccess,
	})
	if err != nil {
		return nil, err
	}

	runtime := supervisor.New(supervisor.Options{
		ServiceDir: func() string {
			dir, _ := conf.GetServicePaths()
			return dir
		},
		AllowUnpacked:          conf.GetAllowUnpacked,
		LaunchConfig:           launchConfig,
		RestartPolicy:          restartPolicy,
		ServiceAccess:          currentServiceAccess,
		ConfiguredServiceNames: configuredServiceNames,
		Catalog:                catalog.New(store, managerLog),
		Loader:                 loader,
		Bindings:               bindings,
		Registry:               registry,
		Logger:                 managerLog,
	})

	m := &Manager{registry: registry, routes: routes, runtime: runtime}
	api.SetMessageDispatcher(m)
	api.SetParamsStore(m)

	if err := netx.HandleSafe(opts.Mux, "/", http.HandlerFunc(m.ServeHTTP)); err != nil {
		_ = m.Close()
		return nil, err
	}
	return m, nil
}

// DispatchServiceMessage delivers a host-authenticated service message to the
// target service named in msg.Target.
func (m *Manager) DispatchServiceMessage(ctx context.Context, msg spec.ServiceMessage) (string, error) {
	return m.runtime.DispatchServiceMessage(ctx, msg)
}

// LoadConfigured scans the configured service directory and starts services
// whose effective Restart policy enables auto-start.
func (m *Manager) LoadConfigured() error {
	return m.runtime.LoadConfigured()
}

// Scan scans the configured service directory and records package metadata.
func (m *Manager) Scan() error {
	return m.runtime.Scan()
}

// Entries returns a snapshot of discovered services, including effective config
// and runtime status, sorted by name.
func (m *Manager) Entries() []ServiceEntry {
	snapshots := m.runtime.Entries()
	out := make([]ServiceEntry, 0, len(snapshots))
	for _, snapshot := range snapshots {
		out = append(out, ServiceEntry{Snapshot: snapshot, Config: currentServiceConfig(snapshot.Name)})
	}
	return out
}

// Running returns the published records of running services, sorted by
// InstanceID. Records include routes and transports.
func (m *Manager) Running() []*spec.ServiceRecord {
	records := m.registry.List()
	sort.Slice(records, func(i, j int) bool { return records[i].InstanceID < records[j].InstanceID })
	return records
}

// Start rescans and starts a service by name.
func (m *Manager) Start(name string) error {
	if err := m.runtime.Scan(); err != nil {
		return err
	}
	return m.runtime.Start(name)
}

// Stop unloads a running service by instance/name and removes its live host
// bindings.
func (m *Manager) Stop(name string) error {
	return m.runtime.Stop(name)
}

// Restart stops a service when it is running, then starts the latest scanned
// package for the same name.
func (m *Manager) Restart(name string) error {
	if err := m.runtime.Scan(); err != nil {
		return err
	}
	return m.runtime.Restart(name)
}

// TempDirRequiresRestart reports whether any running service still uses a
// different extraction directory from the current effective configuration.
func (m *Manager) TempDirRequiresRestart() bool {
	if m == nil || m.runtime == nil {
		return false
	}
	_, tempDir := conf.GetServicePaths()
	return m.runtime.TempDirRequiresRestart(tempDir)
}

// ServeHTTP dispatches requests that did not match host routes to the current
// service HTTP/static route table.
func (m *Manager) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.routes.ServeHTTP(w, r)
}

// Close unloads all services and their broker-hosted callback servers.
func (m *Manager) Close() error {
	if m.runtime != nil {
		return m.runtime.Close()
	}
	return nil
}
