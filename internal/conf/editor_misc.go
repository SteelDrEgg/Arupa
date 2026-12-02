package conf

import "strings"

func (e *configEditor) applyAPI(operation Operation, segments []string) error {
	if len(segments) == 0 {
		return applyWhole(operation,
			func(value APIConfig) { e.next.API = value },
			func() { e.next.API = APIConfig{} })
	}
	if len(segments) != 1 {
		return pathError("API.%s is not a container", segments[0])
	}

	var target *bool
	switch APICapability(segments[0]) {
	case APICapabilityUser:
		target = &e.next.API.User
	case APICapabilityGroup:
		target = &e.next.API.Group
	case APICapabilityPages:
		target = &e.next.API.Pages
	case APICapabilityAccess:
		target = &e.next.API.Access
	case APICapabilityService:
		target = &e.next.API.Service
	case APICapabilityLog:
		target = &e.next.API.Log
	case APICapabilityNetwork:
		target = &e.next.API.Network
	default:
		return pathError("unknown or incorrectly cased API field %q", segments[0])
	}
	return applyScalar(target, operation, nil, segments[0])
}

func (e *configEditor) applyLog(operation Operation, segments []string) error {
	if len(segments) == 0 {
		return applyWhole(operation,
			func(value LogConfig) { e.next.Log = value },
			func() { e.next.Log = LogConfig{} })
	}
	if len(segments) != 1 {
		return pathError("Log.%s is not a container", segments[0])
	}
	switch LogField(segments[0]) {
	case LogFieldFormat:
		return applyScalar(&e.next.Log.Format, operation, nil, segments[0])
	case LogFieldLevel:
		return applyScalar(&e.next.Log.Level, operation, nil, segments[0])
	default:
		return pathError("unknown or incorrectly cased Log field %q", segments[0])
	}
}

func (e *configEditor) applyPages(operation Operation, segments []string) error {
	if len(segments) == 0 {
		err := applyWhole(operation,
			func(value map[string]string) { e.next.Pages = cloneStrings(value) },
			func() { e.next.Pages = nil })
		e.pagesOwned = true
		return err
	}
	if len(segments) != 1 || segments[0] == "" {
		return pathError("Pages requires one non-empty status code")
	}
	status := segments[0]
	_, exists := e.next.Pages[status]
	return applyEntry(operation, exists, e.ensurePages,
		func(value string) { e.next.Pages[status] = value },
		func() { delete(e.next.Pages, status) })
}

func (e *configEditor) ensurePages() {
	if !e.pagesOwned {
		e.next.Pages = cloneStrings(e.next.Pages)
		e.pagesOwned = true
	}
	if e.next.Pages == nil {
		e.next.Pages = make(map[string]string)
	}
}

func (e *configEditor) applyVolumes(operation Operation, segments []string) error {
	// The map is small, and cloning here keeps transactions copy-on-write.
	volumes := cloneStrings(e.next.Volumes)
	if len(segments) == 0 {
		err := applyWhole(operation,
			func(value map[string]string) { volumes = cloneStrings(value) },
			func() { volumes = nil })
		if err != nil {
			return err
		}
	} else {
		if len(segments) != 1 || strings.TrimSpace(segments[0]) == "" {
			return pathError("Volumes requires one non-empty name")
		}
		name := segments[0]
		if volumes == nil {
			volumes = make(map[string]string)
		}
		err := applyEntry(operation, true, func() {},
			func(value string) { volumes[name] = value },
			func() { delete(volumes, name) })
		if err != nil {
			return err
		}
	}
	e.next.Volumes = volumes
	return nil
}
