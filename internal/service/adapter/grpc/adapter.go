package grpc

import (
	"context"
	"fmt"

	"arupa/internal/service/host"
	"arupa/internal/service/spec"
	grpcpb "arupa/servicesdk/grpc/proto"

	goservice "github.com/SteelDrEgg/go-plugin"
	googlegrpc "google.golang.org/grpc"
)

type Conn struct {
	client grpcpb.ServiceClient
	broker *goservice.GRPCBroker
}

func NewConn(client grpcpb.ServiceClient, broker *goservice.GRPCBroker) Conn {
	return Conn{client: client, broker: broker}
}

func (c Conn) Broker() *goservice.GRPCBroker { return c.broker }

func (c Conn) Register(ctx context.Context, request spec.RegisterRequest) (*spec.RegisterResult, error) {
	listeners := make([]*grpcpb.InheritedListener, 0, len(request.Listeners))
	for _, listener := range request.Listeners {
		listeners = append(listeners, &grpcpb.InheritedListener{
			Id: listener.ID, Fd: listener.FD, Network: listener.Network, Address: listener.Address,
		})
	}
	reply, err := c.client.Register(ctx, &grpcpb.RegisterRequest{
		InstanceId: request.InstanceID, Params: request.Params,
		Listeners: listeners, HostBrokerId: request.HostBrokerID,
	})
	if err != nil {
		return nil, err
	}
	return registerResultFromProto(reply), nil
}

func (c Conn) HandleHTTP(ctx context.Context, request *spec.HTTPRequest) (*spec.HTTPResponse, error) {
	response, err := c.client.HandleHTTP(ctx, httpRequestToProto(request))
	if err != nil {
		return nil, err
	}
	return httpResponseFromProto(response), nil
}

func (c Conn) HandleSocketEvent(ctx context.Context, event *spec.SocketEvent) ([]spec.EmitInstruction, error) {
	reply, err := c.client.HandleSocketEvent(ctx, socketEventToProto(event))
	if err != nil {
		return nil, err
	}
	return emitsFromProto(reply), nil
}

func (c Conn) HandleServiceMessage(ctx context.Context, message *spec.ServiceMessage) (string, error) {
	reply, err := c.client.HandleServiceMessage(ctx, serviceMessageToProto(message))
	if err != nil {
		return "", err
	}
	return serviceMessageResult(reply)
}

type hostServer struct {
	grpcpb.UnimplementedHostServer
	api    *host.API
	source string
}

// StartHostBroker exposes Host capabilities on a caller-scoped go-plugin
// broker stream. The source identity is fixed by the kernel.
func StartHostBroker(broker *goservice.GRPCBroker, api *host.API, source string) (uint32, func(), error) {
	if broker == nil {
		return 0, nil, fmt.Errorf("go-plugin gRPC broker is unavailable")
	}
	id := broker.NextID()
	go broker.AcceptAndServe(id, func(server *googlegrpc.Server) {
		grpcpb.RegisterHostServer(server, &hostServer{api: api, source: source})
	})
	return id, func() {}, nil
}
