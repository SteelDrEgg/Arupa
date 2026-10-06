package runner

import (
	"context"
	"errors"

	wasmpb "arupa/servicesdk/wasm/proto"
	goservice "github.com/SteelDrEgg/go-plugin"
	"github.com/tetratelabs/wazero/sys"
)

// observedWASM reports proc_exit, including code zero. RPC/application errors
// and traps in a still usable module do not imply backend termination.
type observedWASM struct {
	wasmpb.Service
	reportExit goservice.ReportExit
}

func (w *observedWASM) observe(err error) {
	var exit *sys.ExitError
	if w.reportExit != nil && errors.As(err, &exit) {
		result := goservice.ExitResult{ExitCode: int(exit.ExitCode())}
		if exit.ExitCode() != 0 {
			result.Err = err
		}
		w.reportExit(result)
	}
}

func (w *observedWASM) Register(ctx context.Context, req *wasmpb.RegisterRequest) (*wasmpb.RegisterReply, error) {
	reply, err := w.Service.Register(ctx, req)
	w.observe(err)
	return reply, err
}
func (w *observedWASM) HandleHTTP(ctx context.Context, req *wasmpb.HTTPRequest) (*wasmpb.HTTPResponse, error) {
	reply, err := w.Service.HandleHTTP(ctx, req)
	w.observe(err)
	return reply, err
}
func (w *observedWASM) HandleSocketEvent(ctx context.Context, req *wasmpb.SocketEvent) (*wasmpb.SocketEventReply, error) {
	reply, err := w.Service.HandleSocketEvent(ctx, req)
	w.observe(err)
	return reply, err
}
func (w *observedWASM) HandleServiceMessage(ctx context.Context, req *wasmpb.ServiceMessage) (*wasmpb.ServiceMessageReply, error) {
	reply, err := w.Service.HandleServiceMessage(ctx, req)
	w.observe(err)
	return reply, err
}
