package app

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"douyin/internal/dy"
)

type mockRT func(*http.Request) (*http.Response, error)

func (f mockRT) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// newDyMockClient is a signed-out client whose every answer is fn's.
func newDyMockClient(t *testing.T, fn func(*http.Request) string) *dy.Client {
	t.Helper()
	tr := &http.Transport{}
	tr.RegisterProtocol("https", mockRT(func(r *http.Request) (*http.Response, error) {
		body := `{}`
		if r.URL.Path != "/ttwid/union/register/" {
			body = fn(r)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	}))
	return guessClientOn(t, tr)
}
