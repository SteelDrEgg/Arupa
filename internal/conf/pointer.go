package conf

import (
	"strings"

	"arupa/internal/errs"
)

type ConfigField string

const (
	ConfigFieldListen         ConfigField = "Listen"
	ConfigFieldSessionTTL     ConfigField = "SessionTTL"
	ConfigFieldTLS            ConfigField = "TLS"
	ConfigFieldLog            ConfigField = "Log"
	ConfigFieldAPI            ConfigField = "API"
	ConfigFieldUsers          ConfigField = "Users"
	ConfigFieldGroups         ConfigField = "Groups"
	ConfigFieldRoute          ConfigField = "Route"
	ConfigFieldServiceDir     ConfigField = "ServiceDir"
	ConfigFieldServiceTempDir ConfigField = "ServiceTempDir"
	ConfigFieldAllowUnpacked  ConfigField = "AllowUnpacked"
	ConfigFieldServices       ConfigField = "Services"
	ConfigFieldPages          ConfigField = "Pages"
	ConfigFieldVolumes        ConfigField = "Volumes"
)

type APICapability string

const (
	APICapabilityUser    APICapability = "User"
	APICapabilityGroup   APICapability = "Group"
	APICapabilityPages   APICapability = "Pages"
	APICapabilityAccess  APICapability = "Access"
	APICapabilityService APICapability = "Service"
	APICapabilityLog     APICapability = "Log"
	APICapabilityNetwork APICapability = "Network"
)

type LogField string

const (
	LogFieldFormat LogField = "Format"
	LogFieldLevel  LogField = "Level"
)

type RouteField string

const (
	RouteFieldAllow RouteField = "Allow"
)

type ServiceField string

const (
	ServiceFieldRestart   ServiceField = "Restart"
	ServiceFieldRunAsUser ServiceField = "RunAsUser"
	ServiceFieldChecksum  ServiceField = "Checksum"
	ServiceFieldAllow     ServiceField = "Allow"
	ServiceFieldParams    ServiceField = "Params"
	ServiceFieldVolumes   ServiceField = "Volumes"
)

type OperationType uint8

const (
	OperationSet OperationType = iota + 1
	OperationRemove
)

type Operation struct {
	Type  OperationType
	Path  string
	Value any
}

func Set(path string, value any) Operation {
	return Operation{Type: OperationSet, Path: path, Value: value}
}

func Remove(path string) Operation {
	return Operation{Type: OperationRemove, Path: path}
}

// JoinPath creates a JSON Pointer from decoded path segments.
func JoinPath(segments ...string) string {
	var builder strings.Builder
	for _, segment := range segments {
		builder.WriteByte('/')
		segment = strings.ReplaceAll(segment, "~", "~0")
		segment = strings.ReplaceAll(segment, "/", "~1")
		builder.WriteString(segment)
	}
	return builder.String()
}

func operationName(operationType OperationType) string {
	switch operationType {
	case OperationSet:
		return "set"
	case OperationRemove:
		return "remove"
	default:
		return "unknown"
	}
}

func parsePointer(path string) ([]string, *errs.Error) {
	if path == "" {
		return nil, errs.New(errs.KindInvalid, CodeInvalidPath, "config root cannot be updated")
	}
	if !strings.HasPrefix(path, "/") {
		return nil, errs.Newf(errs.KindInvalid, CodeInvalidPath, "path %q must be a JSON Pointer", path)
	}

	raw := strings.Split(path[1:], "/")
	segments := make([]string, len(raw))
	for index, segment := range raw {
		var builder strings.Builder
		for offset := 0; offset < len(segment); offset++ {
			if segment[offset] != '~' {
				builder.WriteByte(segment[offset])
				continue
			}
			if offset+1 >= len(segment) {
				return nil, errs.Newf(errs.KindInvalid, CodeInvalidPath, "path %q contains an invalid escape", path)
			}
			offset++
			switch segment[offset] {
			case '0':
				builder.WriteByte('~')
			case '1':
				builder.WriteByte('/')
			default:
				return nil, errs.Newf(errs.KindInvalid, CodeInvalidPath, "path %q contains an invalid escape", path)
			}
		}
		segments[index] = builder.String()
	}
	return segments, nil
}
