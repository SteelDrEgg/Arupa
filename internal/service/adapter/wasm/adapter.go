package wasm

import (
	"context"
	"sync"

	"arupa/internal/service/host"
	"arupa/internal/service/spec"
	wasmpb "arupa/servicesdk/wasm/proto"
)

type hostFunctions struct {
	api    *host.API
	source string
}

func NewHostFunctions(api *host.API, source string) wasmpb.Host {
	return hostFunctions{api: api, source: source}
}

// Conn serializes calls because a WASM service instance is not reentrant.
type Conn struct {
	client wasmpb.Service
	mu     sync.Mutex
}

func NewConn(client wasmpb.Service) *Conn {
	return &Conn{client: client}
}

func (c *Conn) Register(ctx context.Context, request spec.RegisterRequest) (*spec.RegisterResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	reply, err := c.client.Register(ctx, &wasmpb.RegisterRequest{
		InstanceId: request.InstanceID, Params: request.Params,
	})
	if err != nil {
		return nil, err
	}
	return registerResultFromProto(reply), nil
}

func (c *Conn) HandleHTTP(ctx context.Context, request *spec.HTTPRequest) (*spec.HTTPResponse, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	response, err := c.client.HandleHTTP(ctx, httpRequestToProto(request))
	if err != nil {
		return nil, err
	}
	return httpResponseFromProto(response), nil
}

func (c *Conn) HandleSocketEvent(ctx context.Context, event *spec.SocketEvent) ([]spec.EmitInstruction, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	reply, err := c.client.HandleSocketEvent(ctx, socketEventToProto(event))
	if err != nil {
		return nil, err
	}
	return emitsFromProto(reply), nil
}

func (c *Conn) HandleServiceMessage(ctx context.Context, message *spec.ServiceMessage) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	reply, err := c.client.HandleServiceMessage(ctx, serviceMessageToProto(message))
	if err != nil {
		return "", err
	}
	return serviceMessageResult(reply)
}
