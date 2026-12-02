package admin

import (
	"strings"

	"arupa/internal/conf"
)

// Listen returns the configured listen address.
func (a *Admin) Listen() Setting[string] {
	current := conf.GetListen()
	return Setting[string]{Value: current, RequiresRestart: current != a.applied.Listen}
}

// SetListen persists the listen address.
func (a *Admin) SetListen(listen string) (Setting[string], error) {
	listen = strings.TrimSpace(listen)
	if listen == "" {
		return Setting[string]{}, missing("listen")
	}
	if err := conf.Update(conf.Set(conf.JoinPath(string(conf.ConfigFieldListen)), listen)); err != nil {
		return Setting[string]{}, fromConf(err)
	}
	return a.Listen(), nil
}

// TLS returns the configured TLS switch.
func (a *Admin) TLS() Setting[bool] {
	current := conf.GetTLS()
	return Setting[bool]{Value: current, RequiresRestart: current != a.applied.TLS}
}

// SetTLS persists the TLS switch. tls must not be nil.
func (a *Admin) SetTLS(tls *bool) (Setting[bool], error) {
	if tls == nil {
		return Setting[bool]{}, missing("tls")
	}
	if err := conf.Update(conf.Set(conf.JoinPath(string(conf.ConfigFieldTLS)), *tls)); err != nil {
		return Setting[bool]{}, fromConf(err)
	}
	return a.TLS(), nil
}

// LogLevel returns the configured log level.
func (a *Admin) LogLevel() Setting[string] {
	current := conf.GetLog().Level
	return Setting[string]{Value: current, RequiresRestart: !sameFold(current, a.applied.Log.Level)}
}

// SetLogLevel persists the log level.
func (a *Admin) SetLogLevel(level string) (Setting[string], error) {
	level = strings.TrimSpace(level)
	if level == "" {
		return Setting[string]{}, missing("level")
	}
	if err := conf.Update(conf.Set(
		conf.JoinPath(string(conf.ConfigFieldLog), string(conf.LogFieldLevel)), level,
	)); err != nil {
		return Setting[string]{}, fromConf(err)
	}
	return a.LogLevel(), nil
}

// LogFormat returns the configured log format.
func (a *Admin) LogFormat() Setting[string] {
	current := conf.GetLog().Format
	return Setting[string]{Value: current, RequiresRestart: !sameFold(current, a.applied.Log.Format)}
}

// SetLogFormat persists the log format.
func (a *Admin) SetLogFormat(format string) (Setting[string], error) {
	format = strings.TrimSpace(format)
	if format == "" {
		return Setting[string]{}, missing("format")
	}
	if err := conf.Update(conf.Set(
		conf.JoinPath(string(conf.ConfigFieldLog), string(conf.LogFieldFormat)), format,
	)); err != nil {
		return Setting[string]{}, fromConf(err)
	}
	return a.LogFormat(), nil
}

func sameFold(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}
