package admin

import (
	"sort"
	"strings"

	"arupa/internal/conf"
	"arupa/internal/errs"
	"arupa/internal/netx"
)

// AccessRule is one Route.Allow entry. An empty Method matches every method.
type AccessRule struct {
	Method string
	Path   string
	Groups []string
}

// AccessRules lists rules sorted by path, then method.
func (a *Admin) AccessRules() []AccessRule {
	allow := conf.GetRouteAllow()
	rules := make([]AccessRule, 0, len(allow))
	for key, groups := range allow {
		pattern, err := netx.ParseMethodPathPattern(key)
		if err != nil {
			continue
		}
		rules = append(rules, AccessRule{Method: pattern.Method, Path: pattern.Path, Groups: groups})
	}
	sort.Slice(rules, func(i, j int) bool {
		if rules[i].Path == rules[j].Path {
			return rules[i].Method < rules[j].Method
		}
		return rules[i].Path < rules[j].Path
	})
	return rules
}

// PutAccessRule creates or replaces the rule for method and path with the
// complete groups array. groups must not be nil; an empty array leaves the
// matching route open.
func (a *Admin) PutAccessRule(method, path string, groups *[]string) (AccessRule, error) {
	if groups == nil {
		return AccessRule{}, missing("groups")
	}
	key, pattern, err := accessKey(method, path)
	if err != nil {
		return AccessRule{}, err
	}
	if err := conf.Update(conf.Set(accessPath(key), cloneStrings(*groups))); err != nil {
		return AccessRule{}, fromConf(err)
	}
	return AccessRule{Method: pattern.Method, Path: pattern.Path, Groups: cloneStrings(*groups)}, nil
}

// DeleteAccessRule removes the rule for method and path and returns the
// normalised rule that was addressed (without groups).
func (a *Admin) DeleteAccessRule(method, path string) (AccessRule, error) {
	key, pattern, err := accessKey(method, path)
	if err != nil {
		return AccessRule{}, err
	}
	if err := conf.Update(conf.Remove(accessPath(key))); err != nil {
		return AccessRule{}, fromConf(err)
	}
	return AccessRule{Method: pattern.Method, Path: pattern.Path}, nil
}

func accessPath(key string) string {
	return conf.JoinPath(string(conf.ConfigFieldRoute), string(conf.RouteFieldAllow), key)
}

func accessKey(method, path string) (string, netx.MethodPathPattern, error) {
	key, err := netx.FormatMethodPathPattern(strings.TrimSpace(method), strings.TrimSpace(path))
	if err != nil {
		return "", netx.MethodPathPattern{}, errs.New(errs.KindInvalid, CodeInvalidPattern, err.Error()).WithField("path")
	}
	pattern, _ := netx.ParseMethodPathPattern(key)
	return key, pattern, nil
}
