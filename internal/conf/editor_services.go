package conf

func (e *configEditor) applyServices(operation Operation, segments []string) error {
	if len(segments) == 0 {
		err := applyWhole(operation,
			func(value map[string]Service) {
				e.next.ServiceSystem.Services = cloneServices(value)
				e.paramsOwned = make(map[string]bool, len(value))
				for name := range value {
					e.paramsOwned[name] = true
				}
			},
			func() {
				e.next.ServiceSystem.Services = nil
				e.paramsOwned = make(map[string]bool)
			})
		e.servicesOwned = true
		return err
	}
	name := segments[0]
	if name == "" {
		return pathError("Services requires a non-empty service name")
	}
	if len(segments) == 1 {
		_, exists := e.next.ServiceSystem.Services[name]
		return applyEntry(operation, exists, e.ensureServices,
			func(value Service) {
				e.next.ServiceSystem.Services[name] = cloneService(value)
				e.paramsOwned[name] = true
			},
			func() {
				delete(e.next.ServiceSystem.Services, name)
				delete(e.paramsOwned, name)
			})
	}
	return e.applyServiceField(name, operation, segments[1:])
}

func (e *configEditor) applyServiceField(name string, operation Operation, segments []string) error {
	if operation.Type == OperationRemove {
		if _, exists := e.next.ServiceSystem.Services[name]; !exists {
			return nil
		}
	}
	e.ensureServices()
	service := e.next.ServiceSystem.Services[name]
	field, rest := segments[0], segments[1:]
	var err error
	switch ServiceField(field) {
	case ServiceFieldRestart:
		err = applyScalar(&service.Restart, operation, rest, field)
	case ServiceFieldRunAsUser:
		err = applyScalar(&service.RunAsUser, operation, rest, field)
	case ServiceFieldChecksum:
		err = applyScalar(&service.Checksum, operation, rest, field)
	case ServiceFieldAllow:
		err = applyList(&service.Allow, operation, rest, field)
	case ServiceFieldVolumes:
		err = applyList(&service.Volumes, operation, rest, field)
	case ServiceFieldParams:
		err = e.applyParams(name, &service, operation, rest)
	default:
		err = pathError("unknown or incorrectly cased Service field %q", field)
	}
	if err != nil {
		return err
	}
	e.next.ServiceSystem.Services[name] = service
	return nil
}

// applyList replaces or clears an array field, which is only updated whole.
func applyList(target *[]string, operation Operation, rest []string, name string) error {
	if len(rest) != 0 {
		return pathError("%s must be replaced as a complete array", name)
	}
	return applyWhole(operation,
		func(value []string) { *target = cloneSlice(value) },
		func() { *target = nil })
}

func (e *configEditor) applyParams(name string, service *Service, operation Operation, segments []string) error {
	if len(segments) == 0 {
		err := applyWhole(operation,
			func(value map[string]string) { service.Params = cloneStrings(value) },
			func() { service.Params = nil })
		e.paramsOwned[name] = true
		return err
	}
	if len(segments) != 1 || segments[0] == "" {
		return pathError("Params requires one non-empty key")
	}
	key := segments[0]
	_, exists := service.Params[key]
	return applyEntry(operation, exists,
		func() {
			if !e.paramsOwned[name] {
				service.Params = cloneStrings(service.Params)
				e.paramsOwned[name] = true
			}
			if service.Params == nil {
				service.Params = make(map[string]string)
			}
		},
		func(value string) { service.Params[key] = value },
		func() { delete(service.Params, key) })
}

func (e *configEditor) ensureServices() {
	if !e.servicesOwned {
		e.next.ServiceSystem.Services = cloneServicesShallow(e.next.ServiceSystem.Services)
		e.servicesOwned = true
	}
	if e.next.ServiceSystem.Services == nil {
		e.next.ServiceSystem.Services = make(map[string]Service)
	}
}

func cloneServices(values map[string]Service) map[string]Service {
	if values == nil {
		return nil
	}
	out := make(map[string]Service, len(values))
	for name, service := range values {
		out[name] = cloneService(service)
	}
	return out
}

func cloneServicesShallow(values map[string]Service) map[string]Service {
	if values == nil {
		return nil
	}
	out := make(map[string]Service, len(values))
	for name, service := range values {
		out[name] = service
	}
	return out
}
