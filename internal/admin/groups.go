package admin

import (
	"sort"

	"arupa/internal/conf"
	"arupa/internal/errs"
)

// Group is a configured group and its member names.
type Group struct {
	Name  string
	Users []string
}

// Groups lists groups sorted by name.
func (a *Admin) Groups() []Group {
	configured := conf.GetGroups()
	names := make([]string, 0, len(configured))
	for name := range configured {
		names = append(names, name)
	}
	sort.Strings(names)

	groups := make([]Group, 0, len(names))
	for _, name := range names {
		groups = append(groups, Group{Name: name, Users: configured[name]})
	}
	return groups
}

// Group returns one group.
func (a *Admin) Group(name string) (Group, error) {
	users, ok := conf.GetGroups()[name]
	if !ok {
		return Group{}, errs.New(errs.KindNotFound, CodeGroupNotFound, "group not found")
	}
	return Group{Name: name, Users: users}, nil
}

// PutGroup replaces the complete member list of a group. users must not be
// nil.
func (a *Admin) PutGroup(name string, users *[]string) (Group, error) {
	if name == "" {
		return Group{}, missing("name")
	}
	if users == nil {
		return Group{}, missing("users")
	}
	if err := conf.Update(conf.Set(
		conf.JoinPath(string(conf.ConfigFieldGroups), name),
		cloneStrings(*users),
	)); err != nil {
		return Group{}, fromConf(err)
	}
	return Group{Name: name, Users: cloneStrings(*users)}, nil
}

// DeleteGroup removes a group.
func (a *Admin) DeleteGroup(name string) error {
	if name == "" {
		return missing("name")
	}
	if err := conf.Update(conf.Remove(conf.JoinPath(string(conf.ConfigFieldGroups), name))); err != nil {
		return fromConf(err)
	}
	return nil
}
