// Package spec defines the backend-neutral contract used by the service
// control plane and data plane.
//
// It deliberately contains no loader, routing, lifecycle, or protobuf logic so
// every service subsystem can depend on it without creating import cycles.
package spec

import (
	"context"
	"net/http"
	"time"

	"arupa/internal/access"
)

type User = access.User
type AccessPolicy = access.AccessPolicy

const ContractVersion = 2

// ServiceType is the runtime kind declared by a package's info.yaml.
type ServiceType string

const (
	ServiceTypeStatic ServiceType = "static"
	ServiceTypeWASM   ServiceType = "wasm"
	ServiceTypeGRPC   ServiceType = "grpc"
)

type TransportType string

const (
	TransportStatic   TransportType = "static"
	TransportHTTP     TransportType = "http"
	TransportSocketIO TransportType = "socket.io"
	TransportProxy    TransportType = "proxy"
)

type ProxyNetwork string

const (
	ProxyInherited ProxyNetwork = "inherited"
	ProxyUnix      ProxyNetwork = "unix"
	ProxyTCP       ProxyNetwork = "tcp"
)

type ProxyTarget struct {
	Network ProxyNetwork `json:"network" yaml:"network"`
	Address string       `json:"address,omitempty" yaml:"address,omitempty"`
	Scheme  string       `json:"scheme,omitempty" yaml:"scheme,omitempty"`
}

type Transport struct {
	ID           string        `json:"id" yaml:"id"`
	Type         TransportType `json:"type" yaml:"type"`
	StaticSource string        `json:"source,omitempty" yaml:"source,omitempty"`
	Proxy        *ProxyTarget  `json:"proxy,omitempty" yaml:"proxy,omitempty"`
}

type RewriteRule struct {
	Prefix   bool `json:"prefix,omitempty" yaml:"prefix,omitempty"`
	Location bool `json:"location,omitempty" yaml:"location,omitempty"`
}

type HTTPRoute struct {
	Method  string       `json:"method,omitempty" yaml:"method,omitempty"`
	Pattern string       `json:"pattern" yaml:"pattern"`
	Rewrite *RewriteRule `json:"rewrite,omitempty" yaml:"rewrite,omitempty"`
	Access  AccessPolicy `json:"access,omitempty" yaml:"access,omitempty"`
}

type SocketIORoute struct {
	Namespace   string                  `json:"namespace" yaml:"namespace"`
	Events      []string                `json:"events" yaml:"events"`
	Access      AccessPolicy            `json:"access,omitempty" yaml:"access,omitempty"`
	EventAccess map[string]AccessPolicy `json:"event_access,omitempty" yaml:"event_access,omitempty"`
}

type Route struct {
	ID          string         `json:"id" yaml:"id"`
	TransportID string         `json:"transport" yaml:"transport"`
	HTTP        *HTTPRoute     `json:"http,omitempty" yaml:"http,omitempty"`
	SocketIO    *SocketIORoute `json:"socket_io,omitempty" yaml:"socket_io,omitempty"`
}

type RegistrationFailure struct {
	ID    string `json:"id"`
	Error string `json:"error"`
}

type RegistrationResult struct {
	Registered []string              `json:"registered,omitempty"`
	Failures   []RegistrationFailure `json:"failures,omitempty"`
	Degraded   bool                  `json:"degraded"`
	Error      string                `json:"error,omitempty"`
}

type InheritedListener struct {
	ID      string
	FD      uint32
	Network string
	Address string
}

type RegisterResult struct {
	Name    string
	Version string
}

type RegisterRequest struct {
	InstanceID   string
	Params       map[string]string
	Listeners    []InheritedListener
	HostBrokerID uint32
}

type HTTPRequest struct {
	RouteID      string
	RoutePattern string
	Method       string
	Path         string
	Query        string
	Headers      http.Header
	Body         []byte
	RemoteAddr   string
	User         *User
}

type HTTPResponse struct {
	Status  int
	Headers http.Header
	Body    []byte
}

type SocketEvent struct {
	RouteID   string
	Namespace string
	Event     string
	SocketID  string
	User      *User
	Payload   []byte
}

type EmitInstruction struct {
	Namespace string
	Target    string
	Event     string
	Payload   []byte
}

type ServiceMessage struct {
	Source  string
	Target  string
	Topic   string
	Payload []byte
}

type ParamsPatch struct {
	Set    map[string]string
	Delete []string
}

// ServiceRecord is the externally visible projection of a running service.
// Runtime state remains private to the supervisor; bindings update this
// projection through BindingOwner.
type ServiceRecord struct {
	InstanceID string      `json:"instance_id"`
	Name       string      `json:"name"`
	Version    string      `json:"version"`
	Type       ServiceType `json:"type"` // static | wasm | grpc
	Path       string      `json:"path"`
	Transports []Transport `json:"transports,omitempty"`
	Routes     []Route     `json:"routes,omitempty"`
}

// ExitResult reports actual backend termination. ExitCode=-1 means a signal
// or an unavailable numeric exit code. Error does not describe runtime health.
type ExitResult struct {
	ExitCode int       `json:"exit_code"`
	Error    string    `json:"error,omitempty"`
	ExitedAt time.Time `json:"exited_at"`
}

func (e ExitResult) Failed() bool { return e.ExitCode != 0 || e.Error != "" }

// Conn is the runtime-neutral connection from the kernel to a service.
type Conn interface {
	Register(context.Context, RegisterRequest) (*RegisterResult, error)
	HandleHTTP(context.Context, *HTTPRequest) (*HTTPResponse, error)
	HandleSocketEvent(context.Context, *SocketEvent) ([]EmitInstruction, error)
	HandleServiceMessage(context.Context, *ServiceMessage) (string, error)
}

// Endpoint is the narrow data-plane view of a running service. Route and
// Socket.IO dispatchers need no access to process handles or lifecycle state.
type Endpoint interface {
	Connection() Conn
	AccessPolicy() AccessPolicy
	CallContext(context.Context) (context.Context, context.CancelFunc)
	EventContext() (context.Context, context.CancelFunc)
}

// BindingOwner extends Endpoint with the projection operations coordinated by
// the binding control plane.
type BindingOwner interface {
	Endpoint
	AddTransport(Transport)
	RemoveTransport(string)
	AddRoute(Route)
	RemoveRoute(string)
	MarkDegraded()
	SnapshotRecord() *ServiceRecord
}

type Emitter interface {
	Emit(EmitInstruction) error
}

type MessageDispatcher interface {
	DispatchServiceMessage(context.Context, ServiceMessage) (string, error)
}

type ParamsStore interface {
	GetServiceParams(string) (map[string]string, error)
	PatchServiceParams(string, ParamsPatch) error
}

type ResourceRegistrar interface {
	RegisterTransport(string, Transport) error
	UnregisterTransport(string, string) error
	RegisterRoutes(string, []Route) RegistrationResult
	UnregisterRoutes(string, []string) RegistrationResult
}
