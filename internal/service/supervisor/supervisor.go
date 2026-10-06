// Package supervisor owns service discovery state and lifecycle transitions.
package supervisor

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"arupa/internal/auth"
	"arupa/internal/conf"
	"arupa/internal/service/binding"
	"arupa/internal/service/catalog"
	"arupa/internal/service/instance"
	"arupa/internal/service/runner"
	"arupa/internal/service/spec"
)

type Registry interface {
	Add(*spec.ServiceRecord)
	Remove(string)
}

// Loader is injectable so lifecycle tests do not require real subprocesses.
type Loader interface {
	LoadContext(context.Context, catalog.DiscoveredService, conf.Service, string, func() auth.AccessPolicy) (*runner.LoadResult, error)
}

type Options struct {
	ServiceDir             func() string
	AllowUnpacked          func() bool
	ServiceConfig          func(string) (conf.Service, string)
	ServiceAccess          func(string) auth.AccessPolicy
	ConfiguredServiceNames func() []string
	Catalog                *catalog.Catalog
	Loader                 Loader
	Bindings               *binding.Controller
	Registry               Registry
	Logger                 *slog.Logger
	// Timing overrides are useful for deterministic lifecycle tests. Zero selects
	// startup=30s, stop=5s, backoff=1s..30s, stable period=30s.
	StartTimeout time.Duration
	StopTimeout  time.Duration
	BackoffMin   time.Duration
	BackoffMax   time.Duration
	StablePeriod time.Duration
	RetryDelay   func(int) time.Duration
}

type Supervisor struct {
	catalog  *catalog.Catalog
	loader   Loader
	bindings *binding.Controller
	registry Registry
	log      *slog.Logger

	serviceDir             func() string
	allowUnpacked          func() bool
	serviceConfig          func(string) (conf.Service, string)
	serviceAccess          func(string) auth.AccessPolicy
	configuredServiceNames func() []string

	scanMu       sync.Mutex
	workers      sync.WaitGroup
	closing      bool
	closeMu      sync.Mutex
	startTimeout time.Duration
	stopTimeout  time.Duration
	stablePeriod time.Duration
	retryDelay   func(int) time.Duration
	mu           sync.RWMutex
	services     map[string]*serviceEntry
}

type serviceEntry struct {
	// opMu serializes load, publication, detach and backend cleanup for one name.
	// mu protects the other fields; cancellation never waits for opMu.
	opMu        sync.Mutex
	generation  uint64
	wanted      bool
	cycle       context.Context
	cancel      context.CancelFunc
	retries     int
	startedAt   time.Time
	nextRetryAt time.Time
	lastExit    *spec.ExitResult
	lastError   string

	info          catalog.DiscoveredService
	discovered    bool
	loaded        *instance.Instance
	loadedTempDir string
	status        ServiceStatus
}

// ServiceEntry is a snapshot of a service known to the manager.
type ServiceEntry struct {
	catalog.DiscoveredService
	Config      conf.Service
	Status      ServiceStatus
	RetryCount  int
	NextRetryAt *time.Time
	LastExit    *spec.ExitResult
	LastError   string
}

// ServiceStatus describes the runtime lifecycle state of a service.
type ServiceStatus string

const (
	ServiceStatusDiscovered ServiceStatus = "discovered"
	ServiceStatusStarting   ServiceStatus = "starting"
	ServiceStatusRunning    ServiceStatus = "running"
	ServiceStatusDegraded   ServiceStatus = "degraded"
	ServiceStatusStopping   ServiceStatus = "stopping"
	ServiceStatusFailed     ServiceStatus = "failed"
	ServiceStatusBackoff    ServiceStatus = "backoff"
	ServiceStatusExited     ServiceStatus = "exited"
)

func New(opts Options) *Supervisor {
	log := opts.Logger
	if log == nil {
		log = slog.Default()
	}
	serviceDir := opts.ServiceDir
	if serviceDir == nil {
		serviceDir = func() string { return "" }
	}
	allowUnpacked := opts.AllowUnpacked
	if allowUnpacked == nil {
		allowUnpacked = func() bool { return false }
	}
	serviceConfig := opts.ServiceConfig
	if serviceConfig == nil {
		serviceConfig = func(string) (conf.Service, string) { return conf.Service{}, "" }
	}
	serviceAccess := opts.ServiceAccess
	if serviceAccess == nil {
		serviceAccess = func(string) auth.AccessPolicy { return auth.AccessPolicy{} }
	}
	configuredServiceNames := opts.ConfiguredServiceNames
	if configuredServiceNames == nil {
		configuredServiceNames = func() []string { return nil }
	}
	startTimeout := opts.StartTimeout
	if startTimeout <= 0 {
		startTimeout = 30 * time.Second
	}
	stopTimeout := opts.StopTimeout
	if stopTimeout <= 0 {
		stopTimeout = 5 * time.Second
	}
	stable := opts.StablePeriod
	if stable <= 0 {
		stable = 30 * time.Second
	}
	delay := opts.RetryDelay
	if delay == nil {
		minimum, maximum := opts.BackoffMin, opts.BackoffMax
		if minimum <= 0 {
			minimum = time.Second
		}
		if maximum <= 0 {
			maximum = 30 * time.Second
		}
		if maximum < minimum {
			maximum = minimum
		}
		delay = func(retries int) time.Duration {
			value := minimum
			for i := 0; i < retries && value < maximum; i++ {
				if value > maximum/2 {
					value = maximum
					break
				}
				value *= 2
			}
			// Jitter remains within the configured maximum.
			return value - time.Duration(rand.Int64N(max(1, int64(value/5))))
		}
	}
	return &Supervisor{
		startTimeout: startTimeout, stopTimeout: stopTimeout, stablePeriod: stable, retryDelay: delay,
		catalog:                opts.Catalog,
		loader:                 opts.Loader,
		bindings:               opts.Bindings,
		registry:               opts.Registry,
		log:                    log,
		serviceDir:             serviceDir,
		allowUnpacked:          allowUnpacked,
		serviceConfig:          serviceConfig,
		serviceAccess:          serviceAccess,
		configuredServiceNames: configuredServiceNames,
		services:               make(map[string]*serviceEntry),
	}
}

func (e *serviceEntry) currentStatus() ServiceStatus {
	if e == nil {
		return ServiceStatusDiscovered
	}
	if e.loaded != nil && e.loaded.Degraded() &&
		(e.status == ServiceStatusRunning || e.status == ServiceStatusDegraded) {
		return ServiceStatusDegraded
	}
	if e.status != "" {
		return e.status
	}
	if e.loaded != nil {
		return ServiceStatusRunning
	}
	return ServiceStatusDiscovered
}

func statusAllowsStart(status ServiceStatus) bool {
	return status == ServiceStatusDiscovered || status == ServiceStatusFailed || status == ServiceStatusExited
}

func statusIsRunning(status ServiceStatus) bool {
	return status == ServiceStatusRunning || status == ServiceStatusDegraded
}

func (r *Supervisor) DispatchServiceMessage(ctx context.Context, msg spec.ServiceMessage) (string, error) {
	r.mu.RLock()
	entry, ok := r.services[msg.Target]
	var lp *instance.Instance
	if ok {
		lp = entry.loaded
	}
	r.mu.RUnlock()
	if lp == nil || lp.Connection() == nil {
		return "", fmt.Errorf("target service %q does not accept service messages", msg.Target)
	}
	ctx, cancel := lp.CallContext(ctx)
	defer cancel()
	return lp.Connection().HandleServiceMessage(ctx, &msg)
}

func (r *Supervisor) LoadConfigured() error {
	if err := r.Scan(); err != nil {
		return err
	}
	return r.StartConfigured()
}

func (r *Supervisor) Scan() error {
	r.scanMu.Lock()
	defer r.scanMu.Unlock()
	r.mu.RLock()
	closed := r.closing
	r.mu.RUnlock()
	if closed {
		return fmt.Errorf("service manager is closed")
	}
	serviceDir := strings.TrimSpace(r.serviceDir())
	discovered, err := r.catalog.Discover(serviceDir, r.allowUnpacked())
	if err != nil {
		return err
	}
	scanned := make(map[string]catalog.DiscoveredService, len(discovered))
	for _, info := range discovered {
		scanned[info.Name] = info
	}
	for _, name := range r.configuredServiceNames() {
		if _, ok := scanned[name]; !ok {
			r.log.Warn("configured service was not found in scan results", "name", name, "dir", serviceDir)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closing {
		return fmt.Errorf("service manager is closed")
	}
	// Preserve entries and their operation locks across scans, including running
	// sessions whose package has disappeared from the directory.
	for name, entry := range r.services {
		if _, ok := scanned[name]; !ok {
			if entry.discovered {
				r.catalog.Unpublish(name)
			}
			entry.discovered = false
			if entry.status == ServiceStatusBackoff {
				entry.wanted = false
				entry.generation++
				entry.cancel()
				entry.nextRetryAt = time.Time{}
				entry.status = ServiceStatusFailed
				if entry.lastExit != nil && !entry.lastExit.Failed() {
					entry.status = ServiceStatusExited
				}
			}
			if entry.loaded == nil && !entry.wanted && entry.status != ServiceStatusStopping {
				delete(r.services, name)
			}
		}
	}
	for name, info := range scanned {
		entry := r.services[name]
		if entry == nil {
			entry = &serviceEntry{status: ServiceStatusDiscovered}
			r.services[name] = entry
		}
		entry.info = info
		entry.discovered = true
		r.catalog.Publish(info)
	}
	return nil
}

func (r *Supervisor) Entries() []ServiceEntry {
	r.mu.RLock()
	defer r.mu.RUnlock()

	out := make([]ServiceEntry, 0, len(r.services))
	for _, entry := range r.services {
		if !entry.discovered {
			continue
		}
		cfg, _ := r.serviceConfig(entry.info.Name)
		var nextRetryAt *time.Time
		if !entry.nextRetryAt.IsZero() {
			value := entry.nextRetryAt
			nextRetryAt = &value
		}
		var lastExit *spec.ExitResult
		if entry.lastExit != nil {
			value := *entry.lastExit
			lastExit = &value
		}
		out = append(out, ServiceEntry{
			RetryCount: entry.retries, NextRetryAt: nextRetryAt, LastExit: lastExit, LastError: entry.lastError,
			DiscoveredService: entry.info,
			Config:            cfg,
			Status:            entry.currentStatus(),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (r *Supervisor) Discovered() []catalog.DiscoveredService {
	entries := r.Entries()
	out := make([]catalog.DiscoveredService, 0, len(entries))
	for _, entry := range entries {
		out = append(out, entry.DiscoveredService)
	}
	return out
}

func (r *Supervisor) StartByName(name string) (*instance.Instance, error) {
	return r.beginStart(strings.TrimSpace(name), nil)
}

func (r *Supervisor) beginStart(name string, scanned *catalog.DiscoveredService) (*instance.Instance, error) {
	if name == "" {
		return nil, fmt.Errorf("service name is required")
	}
	r.mu.Lock()
	if r.closing {
		r.mu.Unlock()
		return nil, fmt.Errorf("service manager is closed")
	}
	entry := r.services[name]
	if entry == nil && scanned != nil {
		entry = &serviceEntry{info: *scanned, discovered: true, status: ServiceStatusDiscovered}
		r.services[name] = entry
	}
	if entry == nil {
		r.mu.Unlock()
		return nil, fmt.Errorf("service %q not found in scan results", name)
	}
	if scanned == nil && !entry.discovered {
		r.mu.Unlock()
		return nil, fmt.Errorf("service %q is not available in scan results", name)
	}
	if !statusAllowsStart(entry.currentStatus()) || entry.loaded != nil {
		status := entry.currentStatus()
		r.mu.Unlock()
		return nil, fmt.Errorf("service %q is %s (finish stopping retained resources before starting)", name, status)
	}
	if scanned != nil {
		entry.info = *scanned
		entry.discovered = true
	}
	generation := r.newCycleLocked(entry)
	r.workers.Add(1)
	r.mu.Unlock()
	defer r.workers.Done()
	entry.opMu.Lock()
	defer entry.opMu.Unlock()
	return r.attemptLocked(entry, generation)
}

// newCycleLocked establishes fresh manual intent and resets the retry budget.
func (r *Supervisor) newCycleLocked(entry *serviceEntry) uint64 {
	if entry.cancel != nil {
		entry.cancel()
	}
	entry.cycle, entry.cancel = context.WithCancel(context.Background())
	entry.generation++
	entry.wanted = true
	entry.retries = 0
	entry.lastExit = nil
	entry.lastError = ""
	entry.nextRetryAt = time.Time{}
	entry.status = ServiceStatusStarting
	return entry.generation
}

func (r *Supervisor) Start(name string) error { _, err := r.StartByName(name); return err }

func (r *Supervisor) Stop(name string) error {
	return r.stopOrRestart(strings.TrimSpace(name), false)
}

func (r *Supervisor) Restart(name string) error {
	return r.stopOrRestart(strings.TrimSpace(name), true)
}

func (r *Supervisor) stopOrRestart(name string, restart bool) error {
	if name == "" {
		return fmt.Errorf("service name is required")
	}
	r.mu.Lock()
	if r.closing {
		r.mu.Unlock()
		return fmt.Errorf("service manager is closed")
	}
	entry := r.services[name]
	if entry == nil {
		r.mu.Unlock()
		return fmt.Errorf("service %q not found", name)
	}
	if restart && !entry.discovered {
		r.mu.Unlock()
		return fmt.Errorf("service %q is not available in scan results", name)
	}
	// Invalidate notifications and cancel startup/backoff BEFORE waiting for the
	// operation lock. A manual stop wins over an in-flight automatic restart.
	entry.wanted = false
	entry.generation++
	token := entry.generation
	if entry.cancel != nil {
		entry.cancel()
	}
	entry.nextRetryAt = time.Time{}
	entry.status = ServiceStatusStopping
	r.workers.Add(1)
	r.mu.Unlock()
	defer r.workers.Done()
	entry.opMu.Lock()
	defer entry.opMu.Unlock()
	if err := r.stopLocked(entry, token); err != nil {
		return err
	}
	if !restart {
		return nil
	}
	r.mu.Lock()
	if r.closing || entry.generation != token {
		r.mu.Unlock()
		return context.Canceled
	}
	generation := r.newCycleLocked(entry)
	r.mu.Unlock()
	_, err := r.attemptLocked(entry, generation)
	return err
}

// stopLocked owns opMu. Failed cleanup retains the instance for a later Stop.
func (r *Supervisor) stopLocked(entry *serviceEntry, token uint64) error {
	r.mu.RLock()
	if entry.generation != token {
		r.mu.RUnlock()
		return context.Canceled
	}
	lp, name := entry.loaded, entry.info.Name
	r.mu.RUnlock()
	err := r.cleanupLoaded(name, lp)
	r.mu.Lock()
	defer r.mu.Unlock()
	if err != nil {
		entry.lastError = err.Error()
		entry.status = ServiceStatusFailed
		return fmt.Errorf("unload service %q: %w", name, err)
	}
	entry.loaded = nil
	entry.loadedTempDir = ""
	if entry.generation == token {
		entry.status = ServiceStatusDiscovered
	}
	return nil
}

func (r *Supervisor) StartConfigured() error {
	r.mu.RLock()
	closed := r.closing
	r.mu.RUnlock()
	if closed {
		return fmt.Errorf("service manager is closed")
	}
	var wg sync.WaitGroup
	for _, entry := range r.Entries() {
		if !entry.Config.AutoStart() {
			r.log.Info("service auto-start disabled by config", "name", entry.Name)
			continue
		}
		if !statusAllowsStart(entry.Status) {
			continue
		}
		wg.Go(func() {
			if _, err := r.StartByName(entry.Name); err != nil {
				// StartByName records the load failure with its package path. Continue
				// starting the kernel even when an individual service is unavailable.
			}
		})
	}
	wg.Wait()
	return nil
}

func (r *Supervisor) Load(path string) (*instance.Instance, error) {
	scanned, err := catalog.ReadInfo(path)
	if err != nil {
		return nil, err
	}
	return r.beginStart(scanned.Name, &scanned)
}

// attemptLocked owns opMu for the entire load and publication transaction.
func (r *Supervisor) attemptLocked(entry *serviceEntry, generation uint64) (*instance.Instance, error) {
	r.mu.Lock()
	if r.closing || !entry.wanted || entry.generation != generation || entry.cycle.Err() != nil {
		r.mu.Unlock()
		return nil, context.Canceled
	}
	info, cycle := entry.info, entry.cycle
	cfg, tempDir := r.serviceConfig(info.Name)
	if _, err := conf.ParseRestartPolicy(cfg.Restart); err != nil {
		entry.wanted = false
		entry.status = ServiceStatusFailed
		entry.lastError = err.Error()
		r.mu.Unlock()
		return nil, err
	}
	entry.status = ServiceStatusStarting
	entry.nextRetryAt = time.Time{}
	r.mu.Unlock()
	ctx, cancel := context.WithTimeout(cycle, r.startTimeout)
	result, err := r.loader.LoadContext(ctx, info, cfg, tempDir, func() auth.AccessPolicy { return r.serviceAccess(info.Name) })
	if err == nil {
		err = ctx.Err()
	}
	cancel()
	var lp *instance.Instance
	if result != nil {
		lp = result.Loaded
	}
	if err == nil && lp == nil {
		err = fmt.Errorf("service loader returned no instance")
	}
	r.mu.Lock()
	valid := !r.closing && entry.wanted && entry.generation == generation && cycle.Err() == nil
	if err == nil && valid {
		entry.loaded = lp
		entry.loadedTempDir = result.TempDir
		entry.startedAt = time.Now()
		entry.lastError = ""
		entry.status = ServiceStatusRunning
		if lp.Degraded() {
			entry.status = ServiceStatusDegraded
		}
		// Hold lifecycle state through publication. Stop cannot remove a record
		// and then have this completed start publish it again.
		if r.registry != nil {
			if r.bindings != nil {
				r.bindings.Publish(info.Name, r.registry.Add)
			} else {
				r.registry.Add(lp.SnapshotRecord())
			}
		}
		if lp.Done() != nil {
			r.workers.Add(1)
			go r.watchExit(entry, generation, cycle, lp)
		}
		r.mu.Unlock()
		r.logLoadResult(result, lp.Degraded())
		return lp, nil
	}
	r.mu.Unlock()
	if err == nil {
		err = context.Canceled
	}
	// Even a loader error can retain a partially rolled-back backend. Finish
	// cleanup before scheduling anything; preserve the handle if it still fails.
	cleanupErr := r.cleanupLoaded(info.Name, lp)
	r.mu.Lock()
	defer r.mu.Unlock()
	if cleanupErr != nil {
		entry.loaded = lp
		entry.lastError = errors.Join(err, cleanupErr).Error()
		entry.status = ServiceStatusFailed
		entry.wanted = false
		return nil, errors.Join(err, cleanupErr)
	}
	if entry.generation == generation {
		entry.loaded = nil
		entry.loadedTempDir = ""
		entry.lastError = err.Error()
		entry.status = ServiceStatusFailed
		if valid {
			r.scheduleRetryLocked(entry, generation, true)
		}
	}
	r.log.Error("failed to load service", "name", info.Name, "path", info.PackagePath, "err", err)
	return nil, err
}

// watchExit waits on backend termination or cancellation; it never polls.
func (r *Supervisor) watchExit(entry *serviceEntry, generation uint64, cycle context.Context, lp *instance.Instance) {
	defer r.workers.Done()
	select {
	case <-cycle.Done():
		return
	case <-lp.Done():
	}
	entry.opMu.Lock()
	defer entry.opMu.Unlock()
	r.mu.Lock()
	if r.closing || !entry.wanted || entry.generation != generation || entry.loaded != lp || cycle.Err() != nil {
		r.mu.Unlock()
		return
	}
	exit, ok := lp.ExitResult()
	if !ok {
		exit = spec.ExitResult{ExitCode: -1, Error: "backend exited without a result", ExitedAt: time.Now()}
	}
	if time.Since(entry.startedAt) >= r.stablePeriod {
		entry.retries = 0
	}
	entry.lastExit = &exit
	entry.lastError = exit.Error
	entry.status = ServiceStatusStopping
	name := entry.info.Name
	r.mu.Unlock()
	cleanupErr := r.cleanupLoaded(name, lp)
	r.mu.Lock()
	defer r.mu.Unlock()
	if cleanupErr != nil {
		entry.lastError = cleanupErr.Error()
		entry.status = ServiceStatusFailed
		entry.wanted = false
		return
	}
	entry.loaded = nil
	entry.loadedTempDir = ""
	if entry.generation != generation {
		return
	}
	entry.status = ServiceStatusExited
	if exit.Failed() {
		entry.status = ServiceStatusFailed
	}
	r.log.Info("service exited", "name", name, "exit_code", exit.ExitCode, "err", exit.Error)
	r.scheduleRetryLocked(entry, generation, exit.Failed())
}

// scheduleRetryLocked adds tracked timer work while holding mu, so Close's
// cancellation and Wait cannot race a WaitGroup.Add.
func (r *Supervisor) scheduleRetryLocked(entry *serviceEntry, generation uint64, failed bool) {
	if r.closing || !entry.wanted || entry.cycle.Err() != nil {
		return
	}
	if !entry.discovered {
		entry.wanted = false
		return
	}
	cfg, _ := r.serviceConfig(entry.info.Name)
	policy, err := conf.ParseRestartPolicy(cfg.Restart)
	if err != nil || !policy.AllowsRetry(failed, entry.retries) {
		entry.wanted = false
		return
	}
	delay := r.retryDelay(entry.retries)
	entry.status = ServiceStatusBackoff
	entry.nextRetryAt = time.Now().Add(delay)
	cycle := entry.cycle
	r.workers.Add(1)
	go func() {
		defer r.workers.Done()
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-cycle.Done():
			return
		case <-timer.C:
		}
		entry.opMu.Lock()
		defer entry.opMu.Unlock()
		r.mu.Lock()
		if r.closing || !entry.wanted || !entry.discovered || entry.generation != generation || cycle.Err() != nil || entry.status != ServiceStatusBackoff {
			r.mu.Unlock()
			return
		}
		cfg, _ := r.serviceConfig(entry.info.Name)
		policy, err := conf.ParseRestartPolicy(cfg.Restart)
		if err != nil || !policy.AllowsRetry(failed, entry.retries) {
			entry.wanted = false
			entry.nextRetryAt = time.Time{}
			entry.status = ServiceStatusExited
			if failed {
				entry.status = ServiceStatusFailed
			}
			r.mu.Unlock()
			return
		}
		entry.retries++
		entry.generation++
		next := entry.generation
		r.mu.Unlock()
		_, _ = r.attemptLocked(entry, next)
	}()
}

func (r *Supervisor) logLoadResult(result *runner.LoadResult, degraded bool) {
	rec := result.Loaded.SnapshotRecord()
	logArgs := []any{
		"name", rec.Name,
		"version", rec.Version,
		"type", rec.Type,
		"transports", len(rec.Transports),
		"routes", len(rec.Routes),
	}
	if rec.Type == "grpc" && result.RunAsUser != "" {
		logArgs = append(logArgs, "run_as_user", result.RunAsUser)
	}
	if degraded {
		r.log.Warn("loaded service with degraded host bindings", logArgs...)
	} else {
		r.log.Info("loaded service", logArgs...)
	}
}

// TempDirRequiresRestart reports whether a running service was loaded with a
// different extraction directory from the current effective configuration.
func (r *Supervisor) TempDirRequiresRestart(current string) bool {
	current = filepath.Clean(strings.TrimSpace(current))

	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, entry := range r.services {
		if entry.loaded == nil || !statusIsRunning(entry.currentStatus()) || entry.loadedTempDir == "" {
			continue
		}
		if filepath.Clean(strings.TrimSpace(entry.loadedTempDir)) != current {
			return true
		}
	}
	return false
}

func (r *Supervisor) cleanupLoaded(name string, lp *instance.Instance) error {
	if lp == nil {
		return nil
	}
	lp.Cancel()
	lp.Revoke()
	if r.bindings != nil {
		r.bindings.Detach(name)
	}
	if r.registry != nil {
		r.registry.Remove(lp.InstanceID())
	}
	ctx, cancel := context.WithTimeout(context.Background(), r.stopTimeout)
	defer cancel()
	return lp.CloseContext(ctx)
}

// Close is a shutdown barrier. It cancels starts and timers, waits for all
// tracked operations, and retains failed cleanup handles for another Close.
func (r *Supervisor) Close() error {
	r.closeMu.Lock()
	defer r.closeMu.Unlock()
	r.mu.Lock()
	r.closing = true
	entries := make([]*serviceEntry, 0, len(r.services))
	for _, entry := range r.services {
		entry.wanted = false
		entry.generation++
		if entry.cancel != nil {
			entry.cancel()
		}
		entry.nextRetryAt = time.Time{}
		entry.status = ServiceStatusStopping
		entries = append(entries, entry)
	}
	r.mu.Unlock()
	r.workers.Wait()
	var errs []error
	for _, entry := range entries {
		entry.opMu.Lock()
		r.mu.RLock()
		token := entry.generation
		r.mu.RUnlock()
		if err := r.stopLocked(entry, token); err != nil {
			errs = append(errs, err)
		}
		entry.opMu.Unlock()
	}
	return errors.Join(errs...)
}
