package runner

import (
	"context"
	"fmt"
	"os"
	"strings"

	adaptergrpc "arupa/internal/service/adapter/grpc"
	adapterwasm "arupa/internal/service/adapter/wasm"
	"arupa/internal/service/host"
	"arupa/internal/service/spec"
	grpcpb "arupa/servicesdk/grpc/proto"
	wasmpb "arupa/servicesdk/wasm/proto"

	goservice "github.com/SteelDrEgg/go-plugin"
	"github.com/tetratelabs/wazero"
	"google.golang.org/grpc"
)

// newBackend creates the go-plugin manager for one load.
func (l *Loader) newBackend(tempDir, runAsUser string, api *host.API, override func(*goservice.ClientConfig)) (*goservice.Manager, error) {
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
				return wasmLoader(ctx, path, info, cfg, api)
			},
			ClientConfigOverride: func(cfg *goservice.WASMClientConfig) {
				cfg.ModuleConfig = cfg.ModuleConfig.WithSysWalltime()
			},
		},
	})
}

func wasmLoader(ctx context.Context, modulePath string, info goservice.Info, clientConfig *goservice.WASMClientConfig, api *host.API) (any, func(context.Context) error, error) {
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

// connFor adapts a backend client to the runtime-neutral connection.
func connFor(serviceType spec.ServiceType, client any) (spec.Conn, error) {
	switch serviceType {
	case spec.ServiceTypeWASM:
		pc, ok := client.(wasmpb.Service)
		if !ok {
			return nil, fmt.Errorf("unexpected wasm service client type %T", client)
		}
		return adapterwasm.NewConn(pc), nil
	case spec.ServiceTypeGRPC:
		pc, ok := client.(adaptergrpc.Conn)
		if !ok {
			return nil, fmt.Errorf("unexpected grpc service client type %T", client)
		}
		return pc, nil
	default:
		return nil, fmt.Errorf("unsupported service type %q", serviceType)
	}
}
