package conf

import (
	"net/url"
	"strconv"
	"strings"

	"arupa/internal/errs"
)

// GetPages returns a copy of the configured status-page mappings.
func GetPages() map[string]string {
	configState.mu.RLock()
	defer configState.mu.RUnlock()
	return cloneStrings(configState.current.Pages)
}

// GetPagePath returns the configured local page path for an HTTP status code.
// Pages are validated when the configuration is loaded.
func GetPagePath(statusCode int) (string, bool) {
	if statusCode < 100 || statusCode > 599 {
		return "", false
	}

	configState.mu.RLock()
	defer configState.mu.RUnlock()

	path, ok := configState.current.Pages[strconv.Itoa(statusCode)]
	return path, ok
}

// ValidatePage checks one Pages entry: status must be the canonical decimal
// form of an HTTP status code from 100 to 599 and path must be a local
// absolute path. The returned error is nil when the entry is valid.
func ValidatePage(status, path string) *errs.Error {
	if err := ValidatePageStatus(status); err != nil {
		return err
	}
	return ValidatePagePath(status, path)
}

// ValidatePageStatus checks the key of a Pages entry.
func ValidatePageStatus(status string) *errs.Error {
	if code, err := strconv.Atoi(status); err != nil || strconv.Itoa(code) != status || code < 100 || code > 599 {
		return valueError(fieldPath(string(ConfigFieldPages), status),
			"page status must be an HTTP status code from 100 to 599")
	}
	return nil
}

// ValidatePagePath checks the value of the Pages entry for status.
func ValidatePagePath(status, path string) *errs.Error {
	if !isLocalPagePath(path) {
		return valueError(fieldPath(string(ConfigFieldPages), status),
			"page path must be a local absolute path")
	}
	return nil
}

func validatePages(pages map[string]string) []*errs.Error {
	var details []*errs.Error
	for _, status := range sortedKeys(pages) {
		if err := ValidatePageStatus(status); err != nil {
			details = append(details, err)
		}
		if err := ValidatePagePath(status, pages[status]); err != nil {
			details = append(details, err)
		}
	}
	return details
}

func isLocalPagePath(path string) bool {
	if path == "" || !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") {
		return false
	}
	u, err := url.Parse(path)
	if err != nil {
		return false
	}
	return !u.IsAbs() && u.Host == "" && strings.HasPrefix(u.Path, "/")
}
