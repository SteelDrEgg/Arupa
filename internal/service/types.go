// Package service is the composition root and public facade of the kernel
// service system. It is the only package under internal/service that reads
// host configuration (internal/conf); every subpackage receives what it needs
// through spec types and injected functions.
package service

import (
	"arupa/internal/conf"
	"arupa/internal/service/spec"
	"arupa/internal/service/supervisor"
)

// ServiceStatus describes the runtime lifecycle state of a service.
type ServiceStatus = supervisor.ServiceStatus

// ExitResult reports the actual termination of a service backend.
type ExitResult = spec.ExitResult

// ServiceEntry is a snapshot of a discovered service: package metadata and
// runtime state from the supervisor plus the effective host configuration.
type ServiceEntry struct {
	supervisor.Snapshot
	Config conf.Service
}
