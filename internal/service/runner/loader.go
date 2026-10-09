// Package runner starts service runtimes and owns backend-specific resources.
package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"arupa/internal/auth"
	"arupa/internal/conf"
	adaptergrpc "arupa/internal/service/adapter/grpc"
	adapterwasm "arupa/internal/service/adapter/wasm"
	"arupa/internal/service/binding"
	"arupa/internal/service/catalog"
	"arupa/internal/service/files"
	"arupa/internal/service/host"
	"arupa/internal/service/instance"
	"arupa/internal/service/spec"
	grpcpb "arupa/servicesdk/grpc/proto"
	wasmpb "arupa/servicesdk/wasm/proto"

	goservice "github.com/SteelDrEgg/go-plugin"
	"github.com/tetratelabs/wazero"
	"google.golang.org/grpc"
)

// handshake is shared with gRPC services. Services must use the same values.
var handshake = goservice.HandshakeConfig{
	ProtocolVersion:  spec.ContractVersion,
	MagicCookieKey:   "ARUPA_SERVICE",
	MagicCookieValue: "arupa-service-v2",
}

// defaultRegisterTimeout bounds the host control-plane wait for service
// registration.
const defaultRegisterTimeout = 15 * time.Second

type Options struct {
	API      *host.API
	Bindings *binding.Controller
	// AllowUnpacked is checked on every load. Nil disallows directory packages.
	AllowUnpacked func() bool
	// RegisterTimeout bounds Register calls while loading services. A zero value
	// uses defaultRegisterTimeout; a negative value disables the timeout.
	RegisterTimeout time.Duration
}

type Loader struct {
	api             *host.API
	bindings        *binding.Controller
	registerTimeout time.Duration
	allowUnpacked   func() bool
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
	l := &Loader{
		api:             opts.API,
		bindings:        opts.Bindings,
		registerTimeout: registerTimeout,
		allowUnpacked:   opts.AllowUnpacked,
	}
	if l.bindings == nil {
		return nil, fmt.Errorf("binding controller is required")
	}
	if l.api == nil {
		return nil, fmt.Errorf("host API is required")
	}
	return l, nil
}

// Load is retained for callers without a startup context.
func (l *Loader) Load(scanned catalog.DiscoveredService, cfg conf.Service, tempDir string, access func() auth.AccessPolicy) (*LoadResult, error) {
	return l.LoadContext(context.Background(), scanned, cfg, tempDir, access)
}

// LoadContext bounds startup and preserves a handle if rollback fails. Callers
// must finish cleaning a non-nil Loaded result before attempting another load.
func (l *Loader) LoadContext(ctx context.Context, scanned catalog.DiscoveredService, cfg conf.Service, tempDir string, access func() auth.AccessPolicy) (result *LoadResult, loadErr error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	stat, err := os.Stat(scanned.PackagePath)
	if err != nil {
		return nil, fmt.Errorf("stat service package: %w", err)
	}
	unpacked := stat.IsDir()
	if unpacked && (l.allowUnpacked == nil || !l.allowUnpacked()) {
		return nil, fmt.Errorf("unpacked service packages are disabled; enable AllowUnpacked to load %q", scanned.PackagePath)
	}
	current, err := catalog.ReadInfo(scanned.PackagePath)
	if err != nil {
		return nil, err
	}
	if current.Name != scanned.Name {
		return nil, fmt.Errorf("service package name changed from %q to %q", scanned.Name, current.Name)
	}
	contentTempDir := strings.TrimSpace(tempDir)
	scanned = current
	// gRPC still needs a temporary directory for its inherited proxy listener.
	// Unpacked static and WASM services use only their source directories.
	if !unpacked || scanned.Type == "grpc" {
		tempDir = strings.TrimSpace(tempDir)
		if tempDir == "" {
			return nil, fmt.Errorf("service temp directory is required")
		}
		if err := os.MkdirAll(tempDir, 0o755); err != nil {
			return nil, fmt.Errorf("create temp dir: %w", err)
		}
	} else {
		tempDir = ""
	}
	if scanned.Type == "static" {
		return l.loadStatic(ctx, scanned, cfg, tempDir, unpacked, access)
	}
	if err := verifyPackageChecksumContext(ctx, scanned.PackagePath, cfg); err != nil {
		return nil, fmt.Errorf("verify service %q package checksum: %w", scanned.Name, err)
	}
	params, err := cfg.ResolveParams(os.LookupEnv)
	if err != nil {
		return nil, fmt.Errorf("resolve params for service %q: %w", scanned.Name, err)
	}
	cfg = cfg.Clone()
	cfg.Params = params
	runAsUser := ""
	if scanned.Type == "grpc" {
		runAsUser = strings.TrimSpace(cfg.RunAsUser)
	}
	var inherited inheritedProxy
	if unpacked && scanned.Type == "grpc" {
		inherited.tempDir = tempDir
	}
	var prepareErr error
	scope := l.bindings.Scope(scanned.Name)
	fileSession := files.NewSession(func() (map[string]string, string) { return conf.GetFileAccess(scanned.Name) }, contentTempDir)
	scopedAPI := l.api.WithResourceRegistrar(scope).WithFiles(fileSession)
	loader, err := l.newInner(tempDir, runAsUser, scopedAPI, func(client *goservice.ClientConfig) {
		if scanned.Type == "grpc" {
			prepareErr = inherited.prepare(client)
		}
	})
	if err != nil {
		return nil, err
	}
	var lp *instance.Instance
	attached := false
	defer func() {
		if loadErr == nil {
			return
		}
		if lp != nil {
			lp.Cancel()
			lp.Revoke()
			if attached {
				l.bindings.Detach(scanned.Name)
			}
			cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			closeErr := lp.CloseContext(cleanupCtx)
			cancel()
			if closeErr != nil {
				result = &LoadResult{Loaded: lp, RunAsUser: runAsUser, TempDir: tempDir}
				loadErr = errors.Join(loadErr, fmt.Errorf("rollback service %q: %w", scanned.Name, closeErr))
				return
			}
		}
		fileSession.Close()
		inherited.cleanup()
	}()
	var handle *goservice.Handle
	if unpacked {
		handle, err = loader.LoadDirContext(ctx, scanned.PackagePath, false)
	} else {
		handle, err = loader.LoadContext(ctx, scanned.PackagePath)
	}
	if handle == nil && err != nil {
		var rollback *goservice.RollbackError
		if errors.As(err, &rollback) {
			handle = rollback.Handle
		}
	}
	inherited.closeParent()
	var conn spec.Conn
	var stopHostBroker func()
	if handle != nil {
		// Create the cleanup owner immediately, including when the backend returned
		// a partially rolled-back handle together with a startup error.
		newInstance := func() *instance.Instance {
			info := handle.Info()
			return instance.New(instance.Options{
				Connection: conn,
				Record:     &spec.ServiceRecord{InstanceID: scanned.Name, Name: info.Name, Version: info.Version, Type: info.Type, Path: scanned.PackagePath},
				Access:     access, Done: handle.Done(),
				ExitResult: func() (spec.ExitResult, bool) {
					exit, ok := handle.ExitResult()
					value := spec.ExitResult{ExitCode: exit.ExitCode, ExitedAt: exit.ExitedAt}
					if exit.Err != nil {
						value.Error = exit.Err.Error()
					}
					return value, ok
				},
				CloseBackendContext: func(closeCtx context.Context) error { return loader.UnloadContext(closeCtx, handle) },
				RevokeFiles:         fileSession.Revoke,
				CloseFilesContext:   fileSession.CloseContext,
				StopHostBroker: func() {
					if stopHostBroker != nil {
						stopHostBroker()
					}
				},
				CleanupDirs: []string{inherited.runtimeDir},
			})
		}
		lp = newInstance()
		if err != nil {
			return nil, err
		}
		if prepareErr != nil {
			return nil, fmt.Errorf("prepare inherited proxy listener: %w", prepareErr)
		}
		info := handle.Info()
		if info.Name != scanned.Name {
			return nil, fmt.Errorf("service package name changed from %q to %q while loading", scanned.Name, info.Name)
		}
		conn, err = l.connFor(info.Type, handle.Client())
		if err != nil {
			return nil, err
		}
		lp = newInstance()
	} else {
		return nil, err
	}
	fileSession.SetContent(handle.RootPath())
	req := spec.RegisterRequest{InstanceID: scanned.Name, Params: cfg.Params}
	inheritedPaths := map[string]string{}
	if inherited.path != "" {
		inheritedPaths["proxy"] = inherited.path
		req.Listeners = []spec.InheritedListener{{ID: "proxy", FD: inherited.fd, Network: "unix", Address: inherited.path}}
	}
	if err := l.bindings.Attach(scanned.Name, lp, handle.RootPath(), inheritedPaths); err != nil {
		return nil, err
	}
	attached = true
	scope.Bind(lp)
	if handle.Info().Type == "grpc" {
		grpcConnection, ok := conn.(adaptergrpc.Conn)
		if !ok {
			return nil, fmt.Errorf("gRPC service connection has no broker")
		}
		brokerID, stopBroker, err := adaptergrpc.StartHostBroker(grpcConnection.Broker(), scopedAPI, scanned.Name)
		if err != nil {
			return nil, fmt.Errorf("start host broker: %w", err)
		}
		stopHostBroker = stopBroker
		req.HostBrokerID = brokerID
	}
	registerCtx, cancelRegister := l.registerContext(ctx)
	reg, err := conn.Register(registerCtx, req)
	cancelRegister()
	if err != nil {
		return nil, fmt.Errorf("register service %q: %w", scanned.Name, err)
	}
	if err := validateRegisterResultIdentity(handle.Info(), reg); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	lp.UpdateIdentity(reg.Name, reg.Version)
	return &LoadResult{Loaded: lp, RootPath: handle.RootPath(), RunAsUser: runAsUser, TempDir: tempDir}, nil
}

// verifyPackageChecksum verifies the raw .plg archive bytes before the archive
// is extracted or its service code is loaded.
func verifyPackageChecksum(path string, cfg conf.Service) error {
	return verifyPackageChecksumContext(context.Background(), path, cfg)
}

func verifyPackageChecksumContext(ctx context.Context, path string, cfg conf.Service) error {
	expected, enabled, err := cfg.SHA256Checksum()
	if err != nil {
		return fmt.Errorf("invalid configured checksum: %w", err)
	}
	if !enabled {
		return nil
	}

	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open service package: %w", err)
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		return fmt.Errorf("stat service package: %w", err)
	}
	if stat.IsDir() {
		return fmt.Errorf("Checksum is not supported for unpacked service packages")
	}

	hash := sha256.New()
	if _, err := io.Copy(hash, contextReader{ctx: ctx, reader: f}); err != nil {
		return fmt.Errorf("hash service package: %w", err)
	}
	actual := hex.EncodeToString(hash.Sum(nil))
	if actual != expected {
		return fmt.Errorf("checksum mismatch: expected sha256:%s, got sha256:%s", expected, actual)
	}
	return nil
}

type UnfaithfulServiceError struct {
	reason string
}

func (e *UnfaithfulServiceError) Error() string {
	return e.reason
}

func validateRegisterResultIdentity(info goservice.Info, reg *spec.RegisterResult) error {
	if reg == nil {
		return &UnfaithfulServiceError{reason: "RegisterReply is nil"}
	}

	var mismatches []string
	if reg.Name != info.Name {
		mismatches = append(mismatches, fmt.Sprintf("Name info.yaml=%q RegisterReply=%q", info.Name, reg.Name))
	}
	if reg.Version != info.Version {
		mismatches = append(mismatches, fmt.Sprintf("Version info.yaml=%q RegisterReply=%q", info.Version, reg.Version))
	}
	if len(mismatches) == 0 {
		return nil
	}
	return &UnfaithfulServiceError{
		reason: "info.yaml and RegisterReply mismatch: " + strings.Join(mismatches, ", "),
	}
}

// registerContext returns the host control-plane context used for Register.
func (l *Loader) registerContext(parent context.Context) (context.Context, context.CancelFunc) {
	if l.registerTimeout <= 0 {
		return context.WithCancel(parent)
	}
	return context.WithTimeout(parent, l.registerTimeout)
}

func (l *Loader) newInner(tempDir, runAsUser string, api *host.API, override func(*goservice.ClientConfig)) (*goservice.Manager, error) {
	return goservice.NewManager(goservice.Config{
		TempDir: tempDir,
		GRPC: &goservice.GRPCConfig{
			HandshakeConfig:      handshake,
			RunAsUser:            strings.TrimSpace(runAsUser),
			SkipHostEnv:          true,
			AllowedProtocols:     []goservice.Protocol{goservice.ProtocolGRPC},
			SyncStderr:           os.Stderr,
			ClientConfigOverride: override,
			LoaderWithBroker: func(_ context.Context, broker *goservice.GRPCBroker, c *grpc.ClientConn) (any, error) {
				return adaptergrpc.NewConn(grpcpb.NewServiceClient(c), broker), nil
			},
		},
		WASM: &goservice.WASMConfig{
			Loader: func(ctx context.Context, path string, info goservice.Info, cfg *goservice.WASMClientConfig) (any, func(context.Context) error, error) {
				return l.wasmLoader(ctx, path, info, cfg, api)
			},
			ClientConfigOverride: func(cfg *goservice.WASMClientConfig) {
				cfg.ModuleConfig = cfg.ModuleConfig.WithSysWalltime()
			},
		},
	})
}

func (l *Loader) wasmLoader(ctx context.Context, modulePath string, info goservice.Info, clientConfig *goservice.WASMClientConfig, api *host.API) (any, func(context.Context) error, error) {
	var runtime wazero.Runtime
	newRuntime := func(ctx context.Context) (wazero.Runtime, error) {
		created, err := clientConfig.NewRuntime(ctx)
		runtime = created
		return created, err
	}
	cleanup := func(ctx context.Context) error {
		if runtime != nil {
			return runtime.Close(ctx)
		}
		return nil
	}
	loader, err := wasmpb.NewServicePlugin(
		ctx,
		wasmpb.WazeroRuntime(newRuntime),
		wasmpb.WazeroModuleConfig(clientConfig.ModuleConfig),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("new wasm loader: %w", err)
	}
	client, err := loader.Load(ctx, modulePath, adapterwasm.NewHostFunctions(api, info.Name))
	if err != nil {
		return nil, cleanup, fmt.Errorf("load wasm module: %w", err)
	}
	return &observedWASM{Service: client, reportExit: clientConfig.ReportExit}, cleanup, nil
}

func (l *Loader) connFor(serviceType string, client any) (spec.Conn, error) {
	switch serviceType {
	case "wasm":
		pc, ok := client.(wasmpb.Service)
		if !ok {
			return nil, fmt.Errorf("unexpected wasm service client type %T", client)
		}
		return adapterwasm.NewConn(pc), nil
	case "grpc":
		pc, ok := client.(adaptergrpc.Conn)
		if !ok {
			return nil, fmt.Errorf("unexpected grpc service client type %T", client)
		}
		return pc, nil
	default:
		return nil, fmt.Errorf("unsupported service type %q", serviceType)
	}
}

type inheritedProxy struct {
	// Unpacked services keep owned listener state outside the source package.
	tempDir    string
	runtimeDir string
	path       string
	listener   inheritedUnixListener
	file       *os.File
	fd         uint32
}

func (p *inheritedProxy) prepare(config *goservice.ClientConfig) error {
	return p.prepareWith(config, func(address *net.UnixAddr) (inheritedUnixListener, error) {
		listener, err := net.ListenUnix("unix", address)
		if err != nil {
			return nil, err
		}
		// The child process owns a duplicate of this listener after launch.
		// Closing the parent's copy must not unlink the socket path while that
		// inherited listener is still serving.
		listener.SetUnlinkOnClose(false)
		return listener, nil
	})
}

type inheritedUnixListener interface {
	File() (*os.File, error)
	Close() error
}

func (p *inheritedProxy) prepareWith(
	config *goservice.ClientConfig,
	listen func(*net.UnixAddr) (inheritedUnixListener, error),
) error {
	if config == nil || config.Cmd == nil || strings.TrimSpace(config.Cmd.Dir) == "" {
		return fmt.Errorf("go-plugin command directory is unavailable")
	}
	if listen == nil {
		return fmt.Errorf("inherited listener factory is unavailable")
	}
	if p.tempDir != "" {
		tempDir, err := filepath.Abs(p.tempDir)
		if err != nil {
			return err
		}
		p.runtimeDir, err = os.MkdirTemp(tempDir, "runtime-")
		if err != nil {
			return err
		}
	} else {
		p.runtimeDir = filepath.Join(filepath.Dir(config.Cmd.Dir), ".runtime")
		if err := os.Mkdir(p.runtimeDir, 0o700); err != nil {
			return err
		}
	}
	if err := os.Chmod(p.runtimeDir, 0o700); err != nil {
		return err
	}
	p.path = filepath.Join(p.runtimeDir, "proxy.sock")
	address := &net.UnixAddr{Name: p.path, Net: "unix"}
	listener, err := listen(address)
	if err != nil {
		return err
	}
	p.listener = listener
	if err := os.Chmod(p.path, 0o600); err != nil {
		p.closeParent()
		return err
	}
	file, err := listener.File()
	if err != nil {
		p.closeParent()
		return err
	}
	p.file = file
	p.fd = uint32(3 + len(config.Cmd.ExtraFiles))
	config.Cmd.ExtraFiles = append(config.Cmd.ExtraFiles, file)
	config.Cmd.Env = append(config.Cmd.Env,
		fmt.Sprintf("ARUPA_PROXY_FD=%d", p.fd),
		"ARUPA_PROXY_LISTENER=proxy",
		"ARUPA_PROXY_NETWORK=unix",
		"ARUPA_PROXY_ADDRESS="+p.path,
	)
	return nil
}

func (p *inheritedProxy) closeParent() {
	if p.file != nil {
		_ = p.file.Close()
		p.file = nil
	}
	if p.listener != nil {
		_ = p.listener.Close()
		p.listener = nil
	}
}

func (p *inheritedProxy) cleanup() {
	p.closeParent()
	if p.runtimeDir != "" {
		_ = os.RemoveAll(p.runtimeDir)
	}
}

// contextReader makes archive extraction and checksum streaming cancellable
// between bounded file reads, rather than only between startup phases.
type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(buffer)
}
