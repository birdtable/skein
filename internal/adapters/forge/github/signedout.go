package github

import (
	"context"
	"fmt"
	"io"
	"net/http"
)

// SignedOut reads url as a stranger would, with no token and no cookie, and returns its body
// and Link header. Anything but 200 is an error, so a refusal is never read as an empty answer.
func SignedOut(ctx context.Context, url string) (body, link string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return "", "", err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer res.Body.Close() //nolint:errcheck // read only
	if res.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("status %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	return string(b), res.Header.Get("Link"), err
}
