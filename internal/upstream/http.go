// Package upstream reaches an account: over HTTP here, through a vendor's CLI elsewhere.
package upstream

import (
	"bytes"
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/gyohng/gyrouter/internal/config"
)

// Post sends one request to an http credential's endpoint, about one of its models. Of the
// client's own headers only the API's version and beta switches travel on; everything else
// is the credential's.
func Post(
	ctx context.Context, cr *config.Credential, model, path, contentType string, body []byte,
	client http.Header,
) (*http.Response, error) {
	anthropic := strings.HasPrefix(path, "/messages")

	req, err := newRequest(ctx, cr, http.MethodPost, path, body, anthropic)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", contentType)

	pass := []string{"openai-beta"}
	if anthropic {
		pass = []string{"anthropic-beta", "anthropic-version"}
	}

	for _, name := range pass {
		if v := client.Get(name); v != "" {
			req.Header.Set(name, v)
		}
	}

	return send(req, cr, model)
}

// Get asks a credential's host for something beside its API, such as what is left of a
// quota. The address is whole, and the key or token travels as a bearer token.
func Get(ctx context.Context, cr *config.Credential, address string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Authorization", "Bearer "+secret(cr))
	req.Header.Set("Accept", "application/json")

	return send(req, cr, "")
}

// newRequest is a request to a credential's endpoint, carrying its key or token the way
// OpenAI or Anthropic takes one.
func newRequest(
	ctx context.Context, cr *config.Credential, method, path string, body []byte, anthropic bool,
) (*http.Request, error) {
	// A base URL may end in a query of its own, as Azure's does in ?api-version=.
	base, query, _ := strings.Cut(cr.BaseURL, "?")
	address := strings.TrimRight(base, "/") + path

	req, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	req.URL.RawQuery = strings.Trim(req.URL.RawQuery+"&"+query, "&")

	token := secret(cr)

	auth, key := "Authorization", "Bearer "+token
	if anthropic {
		auth, key = "x-api-key", token
		req.Header.Set("anthropic-version", "2023-06-01")
	}

	if token != "" {
		req.Header.Set(auth, key)
	}

	return req, nil
}

// send gives the credential's own headers the last word and sends the request. A header
// that names the model goes only on a request that is about one.
func send(req *http.Request, cr *config.Credential, model string) (*http.Response, error) {
	filled := strings.NewReplacer("{key}", secret(cr), "{model}", model)

	headers, _ := config.Pairs(cr.Headers, ":")
	for _, h := range headers {
		if model != "" || !strings.Contains(h[1], "{model}") {
			req.Header.Set(h[0], filled.Replace(h[1]))
		}
	}

	t, err := transport(cr.Proxy)
	if err != nil {
		return nil, err
	}

	return t.RoundTrip(req)
}

var (
	mu         sync.Mutex
	transports = map[string]*http.Transport{} // by proxy address; "" is the environment's
)

// transport returns the connection pool for a proxy address, shared by every credential
// that names it.
func transport(proxy string) (*http.Transport, error) {
	mu.Lock()
	defer mu.Unlock()

	if t := transports[proxy]; t != nil {
		return t, nil
	}

	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxIdleConns = 0
	t.MaxIdleConnsPerHost = 64
	t.DisableCompression = true // a decompressor would buffer a stream

	if proxy != "" {
		u, err := url.Parse(proxy)
		if err != nil {
			return nil, err
		}

		t.Proxy = http.ProxyURL(u)
	}

	transports[proxy] = t

	return t, nil
}
