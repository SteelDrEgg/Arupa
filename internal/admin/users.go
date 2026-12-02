package admin

import (
	"sort"

	"arupa/internal/auth"
	"arupa/internal/conf"
	"arupa/internal/errs"
)

// User is a configured user with derived group memberships. The password hash
// is never exposed.
type User struct {
	Name   string
	Groups []string
}

// Users lists users sorted by name.
func (a *Admin) Users() []User {
	memberships := conf.GetUsersWithGroups()
	names := make([]string, 0, len(memberships))
	for name := range memberships {
		names = append(names, name)
	}
	sort.Strings(names)

	users := make([]User, 0, len(names))
	for _, name := range names {
		users = append(users, User{Name: name, Groups: nonNil(memberships[name])})
	}
	return users
}

// User returns one user.
func (a *Admin) User(name string) (User, error) {
	groups, ok := conf.GetUserWithGroups(name)
	if !ok {
		return User{}, errs.New(errs.KindNotFound, CodeUserNotFound, "user not found")
	}
	return User{Name: name, Groups: nonNil(groups)}, nil
}

// PutUser creates a user or replaces its password. Existing sessions of the
// user are revoked by auth when the password hash changes.
func (a *Admin) PutUser(name, password string) (User, error) {
	if name == "" {
		return User{}, missing("name")
	}
	if password == "" {
		return User{}, missing("password")
	}
	if err := auth.NewUser(name, password); err != nil {
		return User{}, fromConf(err)
	}
	groups, _ := conf.GetUserWithGroups(name)
	return User{Name: name, Groups: nonNil(groups)}, nil
}

// DeleteUser removes a user. Deleting an unknown user is not an error. Group
// memberships are not touched.
func (a *Admin) DeleteUser(name string) error {
	if name == "" {
		return missing("name")
	}
	if err := conf.Update(conf.Remove(conf.JoinPath(string(conf.ConfigFieldUsers), name))); err != nil {
		return fromConf(err)
	}
	return nil
}

func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}
