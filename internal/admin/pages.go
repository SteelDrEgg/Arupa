package admin

import (
	"sort"
	"strings"

	"arupa/internal/conf"
)

// Page maps an HTTP status code to a local page path.
type Page struct {
	Status string
	Path   string
}

// Pages lists status pages sorted by status.
func (a *Admin) Pages() []Page {
	configured := conf.GetPages()
	statuses := make([]string, 0, len(configured))
	for status := range configured {
		statuses = append(statuses, status)
	}
	sort.Strings(statuses)

	pages := make([]Page, 0, len(statuses))
	for _, status := range statuses {
		pages = append(pages, Page{Status: status, Path: configured[status]})
	}
	return pages
}

// PutPage sets the page for status. The entry is validated with
// conf.ValidatePage.
func (a *Admin) PutPage(status, path string) (Page, error) {
	path = strings.TrimSpace(path)
	if err := conf.ValidatePage(status, path); err != nil {
		return Page{}, err
	}
	if err := conf.Update(conf.Set(conf.JoinPath(string(conf.ConfigFieldPages), status), path)); err != nil {
		return Page{}, fromConf(err)
	}
	return Page{Status: status, Path: path}, nil
}

// DeletePage removes the page for status.
func (a *Admin) DeletePage(status string) error {
	if err := conf.ValidatePageStatus(status); err != nil {
		return err
	}
	if err := conf.Update(conf.Remove(conf.JoinPath(string(conf.ConfigFieldPages), status))); err != nil {
		return fromConf(err)
	}
	return nil
}
