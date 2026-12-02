package conf

func (e *configEditor) applyUsers(operation Operation, segments []string) error {
	if len(segments) == 0 {
		err := applyWhole(operation,
			func(value map[string]string) { e.next.Auth.Users = cloneStrings(value) },
			func() { e.next.Auth.Users = nil })
		e.usersOwned = true
		return err
	}
	if len(segments) != 1 || segments[0] == "" {
		return pathError("Users requires one non-empty username")
	}
	name := segments[0]
	_, exists := e.next.Auth.Users[name]
	return applyEntry(operation, exists, e.ensureUsers,
		func(value string) { e.next.Auth.Users[name] = value },
		func() { delete(e.next.Auth.Users, name) })
}

func (e *configEditor) applyGroups(operation Operation, segments []string) error {
	if len(segments) == 0 {
		err := applyWhole(operation,
			func(value map[string][]string) { e.next.Auth.Groups = cloneStringSlices(value) },
			func() { e.next.Auth.Groups = nil })
		e.groupsOwned = true
		return err
	}
	if len(segments) != 1 || segments[0] == "" {
		return pathError("Groups requires one non-empty group name")
	}
	name := segments[0]
	_, exists := e.next.Auth.Groups[name]
	return applyEntry(operation, exists, e.ensureGroups,
		func(value []string) { e.next.Auth.Groups[name] = cloneSlice(value) },
		func() { delete(e.next.Auth.Groups, name) })
}

func (e *configEditor) applyRoute(operation Operation, segments []string) error {
	if len(segments) == 0 {
		err := applyWhole(operation,
			func(value RouteConfig) { e.next.Route = RouteConfig{Allow: cloneStringSlices(value.Allow)} },
			func() { e.next.Route = RouteConfig{} })
		e.routeAllowOwned = true
		return err
	}
	if RouteField(segments[0]) != RouteFieldAllow {
		return pathError("unknown or incorrectly cased Route field %q", segments[0])
	}
	if len(segments) == 1 {
		err := applyWhole(operation,
			func(value map[string][]string) { e.next.Route.Allow = cloneStringSlices(value) },
			func() { e.next.Route.Allow = nil })
		e.routeAllowOwned = true
		return err
	}
	if len(segments) != 2 || segments[1] == "" {
		return pathError("Route.Allow requires one non-empty path pattern")
	}
	pattern := segments[1]
	_, exists := e.next.Route.Allow[pattern]
	return applyEntry(operation, exists, e.ensureRouteAllow,
		func(value []string) { e.next.Route.Allow[pattern] = cloneSlice(value) },
		func() { delete(e.next.Route.Allow, pattern) })
}

func (e *configEditor) ensureUsers() {
	if !e.usersOwned {
		e.next.Auth.Users = cloneStrings(e.next.Auth.Users)
		e.usersOwned = true
	}
	if e.next.Auth.Users == nil {
		e.next.Auth.Users = make(map[string]string)
	}
}

func (e *configEditor) ensureGroups() {
	if !e.groupsOwned {
		e.next.Auth.Groups = cloneStringSlices(e.next.Auth.Groups)
		e.groupsOwned = true
	}
	if e.next.Auth.Groups == nil {
		e.next.Auth.Groups = make(map[string][]string)
	}
}

func (e *configEditor) ensureRouteAllow() {
	if !e.routeAllowOwned {
		e.next.Route.Allow = cloneStringSlices(e.next.Route.Allow)
		e.routeAllowOwned = true
	}
	if e.next.Route.Allow == nil {
		e.next.Route.Allow = make(map[string][]string)
	}
}
