// Package pdf downloads normativo attachments from normativos.bcb.gov.br
// (spec F6). Checking that the body is a PDF is the service's job (S20).
package pdf

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"bacen/features/bacen_fulltext/port/output"
)

// BaseURL is the attachments list; files live at <BaseURL>/<Id>/<file>.
const BaseURL = "https://normativos.bcb.gov.br/Lists/Normativos/Attachments"

// Fetcher implements output.PDFFetcher.
type Fetcher struct {
	http output.Getter
	base string
}

// New returns a fetcher on the production base URL.
func New(g output.Getter) *Fetcher { return NewWithBase(g, BaseURL) }

// NewWithBase is for tests.
func NewWithBase(g output.Getter, base string) *Fetcher {
	return &Fetcher{http: g, base: strings.TrimRight(base, "/")}
}

var _ output.PDFFetcher = (*Fetcher)(nil)

// URL builds the attachment URL. The item key must be numeric and the file
// name a single path segment, so no input can escape the attachments path.
func (f *Fetcher) URL(itemKey, fileName string) (string, error) {
	if itemKey == "" || strings.Trim(itemKey, "0123456789") != "" {
		return "", fmt.Errorf("pdf: invalid item key %q", itemKey)
	}
	if fileName == "" || fileName == "." || fileName == ".." || strings.ContainsAny(fileName, `/\?#`) {
		return "", fmt.Errorf("pdf: invalid file name %q", fileName)
	}
	return f.base + "/" + itemKey + "/" + url.PathEscape(fileName), nil
}

// Fetch implements output.PDFFetcher.
func (f *Fetcher) Fetch(ctx context.Context, itemKey, fileName string) ([]byte, string, error) {
	u, err := f.URL(itemKey, fileName)
	if err != nil {
		return nil, "", err
	}
	body, status, err := f.http.Get(ctx, u, "application/pdf")
	if err != nil {
		return nil, u, &output.FetchError{URL: u, Status: status, Body: body, Err: err}
	}
	return body, u, nil
}
