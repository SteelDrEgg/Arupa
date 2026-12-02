package runner

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"arupa/internal/errs"
	adaptergrpc "arupa/internal/service/adapter/grpc"
	"arupa/internal/service/binding"
	"arupa/internal/service/files"
	"arupa/internal/service/host"
	"arupa/internal/service/instance"
	"arupa/internal/service/spec"

	goservice "github.com/SteelDrEgg/go-plugin"
)

// launch carries the state of one gRPC or WASM load. Whatever it acquires is
// recorded on the rollback stack at the moment of acquisition.
type launch struct {
	loader *Loader
	plan   *plan
	access func() spec.AccessPolicy

	scope       *binding.Scope
	fileSession *files.Session
	api         *host.API
	inherited   inheritedProxy
	prepareErr  error

	backend        *goservice.Manager
	handle         *goservice.Handle
	conn           spec.Conn
	inst           *instance.Instance
	stopHostBroker func()
	attached       bool

	undo rollbackStack
}

func (l *Loader) loadRuntime(ctx context.Context, p *plan, access func() spec.AccessPolicy) (*LoadResult, error) {
	name := p.info.Name
	ln := &launch{loader: l, plan: p, access: access}
	ln.scope = l.bindings.Scope(name)
	ln.fileSession = files.NewSession(func() (map[string]string, string) { return l.fileAccess(name) }, p.contentTempDir)
	ln.api = l.api.WithResourceRegistrar(ln.scope).WithFiles(ln.fileSession)
	if p.unpacked && p.info.Type == spec.ServiceTypeGRPC {
		// Unpacked services keep owned listener state outside the source package.
		ln.inherited.tempDir = p.tempDir
	}
	ln.undo.push(ln.inherited.cleanup)
	ln.undo.push(func() { _ = ln.fileSession.Close() })

	err := ln.start(ctx)
	if err == nil {
		err = ln.register(ctx)
	}
	if err != nil {
		return ln.rollback(err)
	}
	return &LoadResult{Loaded: ln.inst, RootPath: ln.handle.RootPath(), RunAsUser: p.runAsUser, TempDir: p.tempDir}, nil
}

// rollback releases everything the launch acquired. When backend cleanup fails
// the instance is returned so the supervisor can retry; files and runtime
// directories then stay with it.
func (ln *launch) rollback(cause error) (*LoadResult, error) {
	closeErr := ln.undo.unwind()
	if closeErr == nil {
		return nil, cause
	}
	name := ln.plan.info.Name
	return &LoadResult{Loaded: ln.inst, RunAsUser: ln.plan.runAsUser, TempDir: ln.plan.tempDir},
		errs.Wrap(errs.KindFailed, spec.CodeStopFailed, errors.Join(cause, closeErr),
			fmt.Sprintf("%s; rollback of service %q also failed", publicMessage(cause), name))
}

// start launches the backend and creates the instance that owns its cleanup.
func (ln *launch) start(ctx context.Context) error {
	p := ln.plan
	grpc := p.info.Type == spec.ServiceTypeGRPC
	var err error
	ln.backend, err = ln.loader.newBackend(p.tempDir, p.runAsUser, ln.api, func(client *goservice.ClientConfig) {
		if grpc {
			ln.prepareErr = ln.inherited.prepare(client)
		}
	})
	if err != nil {
		return startFailed(err, "create service backend")
	}

	var handle *goservice.Handle
	if p.unpacked {
		handle, err = ln.backend.LoadDirContext(ctx, p.info.PackagePath, false)
	} else {
		handle, err = ln.backend.LoadContext(ctx, p.info.PackagePath)
	}
	if handle == nil && err != nil {
		var rollback *goservice.RollbackError
		if errors.As(err, &rollback) {
			handle = rollback.Handle
		}
	}
	ln.inherited.closeParent()
	if handle == nil {
		if err == nil {
			return startFailed(nil, "service backend returned no handle")
		}
		return startFailed(err, "load service backend")
	}
	ln.handle = handle

	// The instance owns cleanup from here on, including when the backend
	// returned a partially rolled-back handle together with an error.
	failure := ln.checkLoaded(err)
	ln.inst = ln.newInstance()
	ln.pushInstanceRollback()
	return failure
}

// checkLoaded validates the loaded backend and resolves the runtime-neutral
// connection, in the order the failures are reported.
func (ln *launch) checkLoaded(loadErr error) error {
	if loadErr != nil {
		return startFailed(loadErr, "load service backend")
	}
	if ln.prepareErr != nil {
		return startFailed(ln.prepareErr, "prepare inherited proxy listener")
	}
	info := ln.handle.Info()
	if info.Name != ln.plan.info.Name {
		return startFailedf(nil, "service package name changed from %q to %q while loading", ln.plan.info.Name, info.Name)
	}
	conn, err := connFor(spec.ServiceType(info.Type), ln.handle.Client())
	if err != nil {
		return startFailed(err, "unsupported service connection")
	}
	ln.conn = conn
	return nil
}

func (ln *launch) newInstance() *instance.Instance {
	handle := ln.handle
	info := handle.Info()
	return instance.New(instance.Options{
		Connection: ln.conn,
		Record: &spec.ServiceRecord{
			InstanceID: ln.plan.info.Name, Name: info.Name, Version: info.Version,
			Type: spec.ServiceType(info.Type), Path: ln.plan.info.PackagePath,
		},
		Access: ln.access, Done: handle.Done(),
		ExitResult: func() (spec.ExitResult, bool) {
			exit, ok := handle.ExitResult()
			value := spec.ExitResult{ExitCode: exit.ExitCode, ExitedAt: exit.ExitedAt}
			if exit.Err != nil {
				value.Error = exit.Err.Error()
			}
			return value, ok
		},
		CloseBackendContext: func(closeCtx context.Context) error { return ln.backend.UnloadContext(closeCtx, handle) },
		RevokeFiles:         ln.fileSession.Revoke,
		CloseFilesContext:   ln.fileSession.CloseContext,
		StopHostBroker: func() {
			if ln.stopHostBroker != nil {
				ln.stopHostBroker()
			}
		},
		CleanupDirs: []string{ln.inherited.runtimeDir},
	})
}

// pushInstanceRollback registers instance cleanup. It unwinds as: cancel and
// revoke callbacks, detach bindings (only when attached), close the backend.
func (ln *launch) pushInstanceRollback() {
	inst := ln.inst
	name := ln.plan.info.Name
	ln.undo.pushRetaining(func() error {
		ctx, cancel := context.WithTimeout(context.Background(), rollbackTimeout)
		defer cancel()
		return inst.CloseContext(ctx)
	})
	ln.undo.push(func() {
		if ln.attached {
			ln.loader.bindings.Detach(name)
		}
	})
	ln.undo.push(func() {
		inst.Cancel()
		inst.Revoke()
	})
}

// register attaches bindings, starts the host broker and performs the
// Register handshake.
func (ln *launch) register(ctx context.Context) error {
	name := ln.plan.info.Name
	l := ln.loader
	ln.fileSession.SetContent(ln.handle.RootPath())
	req := spec.RegisterRequest{InstanceID: name, Params: ln.plan.params}
	inheritedPaths := map[string]string{}
	if ln.inherited.path != "" {
		inheritedPaths["proxy"] = ln.inherited.path
		req.Listeners = []spec.InheritedListener{{ID: "proxy", FD: ln.inherited.fd, Network: "unix", Address: ln.inherited.path}}
	}
	if err := l.bindings.Attach(name, ln.inst, ln.handle.RootPath(), inheritedPaths); err != nil {
		return err
	}
	ln.attached = true
	ln.scope.Bind(ln.inst)

	if ln.plan.info.Type == spec.ServiceTypeGRPC {
		grpcConnection, ok := ln.conn.(adaptergrpc.Conn)
		if !ok {
			return startFailed(nil, "gRPC service connection has no broker")
		}
		brokerID, stop, err := adaptergrpc.StartHostBroker(grpcConnection.Broker(), ln.api, name)
		if err != nil {
			return startFailed(err, "start host broker")
		}
		ln.stopHostBroker = stop
		req.HostBrokerID = brokerID
	}

	registerCtx, cancelRegister := l.registerContext(ctx)
	reg, err := ln.conn.Register(registerCtx, req)
	cancelRegister()
	if err != nil {
		return startFailedf(err, "register service %q", name)
	}
	if err := validateRegisterResultIdentity(ln.handle.Info(), reg); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	ln.inst.UpdateIdentity(reg.Name, reg.Version)
	return nil
}

func validateRegisterResultIdentity(info goservice.Info, reg *spec.RegisterResult) error {
	if reg == nil {
		return errs.New(errs.KindFailed, spec.CodeIdentityMismatch, "RegisterReply is nil")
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
	return errs.New(errs.KindFailed, spec.CodeIdentityMismatch,
		"info.yaml and RegisterReply mismatch: "+strings.Join(mismatches, ", "))
}

// publicMessage returns the client-safe text of err.
func publicMessage(err error) string {
	if e, ok := errs.As(err); ok {
		return e.Message
	}
	return "service load failed"
}
