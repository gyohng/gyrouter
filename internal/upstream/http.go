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

// Post sends one request to an http credential's endpoint. Of the client's own headers
// only the API's version and beta switches travel on; everything else is the credential's.
func Post(
	ctx context.Context, cr *config.Credential, path, contentType string, body []byte,
	client http.Header,
) (*http.Response, error) {
	address := strings.TrimRight(cr.BaseURL, "/") + path

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", contentType)

	auth, pass := "Authorization", []string{"openai-beta"}
	key := "Bearer " + cr.Key

	if strings.HasPrefix(path, "/messages") {
		auth, pass = "x-api-key", []string{"anthropic-beta", "anthropic-version"}
		key = cr.Key
		req.Header.Set("anthropic-version", "2023-06-01")
	}

	if cr.Key != "" {
		req.Header.Set(auth, key)
	}

	for _, name := range pass {
		if v := client.Get(name); v != "" {
			req.Header.Set(name, v)
		}
	}

	headers, _ := config.Pairs(cr.Headers, ":")
	for _, h := range headers {
		req.Header.Set(h[0], strings.ReplaceAll(h[1], "{key}", cr.Key))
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
