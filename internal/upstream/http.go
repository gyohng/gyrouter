// Package upstream reaches an account: over HTTP here, through a vendor's CLI elsewhere.
package upstream

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"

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

// send gives the credential's own headers the last word and sends the request. One with no value
// is left out; one that names the model goes only on a request that is about one.
func send(req *http.Request, cr *config.Credential, model string) (*http.Response, error) {
	filled := strings.NewReplacer("{key}", secret(cr), "{model}", model)

	headers, _ := config.Pairs(cr.Headers, ":")
	for _, h := range headers {
		if h[1] == "" {
			req.Header.Del(h[0])
		} else if model != "" || !strings.Contains(h[1], "{model}") {
			req.Header.Set(h[0], filled.Replace(h[1]))
		}
	}

	t, err := transport(cr.Proxy)
	if err != nil {
		return nil, err
	}

	res, err := t.RoundTrip(req)
	if err != nil {
		err = plainly(err, req.URL.Host)
	}
	if err != nil {
		return nil, err
	}

	// Followed, a POST would arrive as a GET, and the key might go to another host.
	if at, err := res.Location(); err == nil && res.StatusCode/100 == 3 {
		res.Body.Close()

		return nil, fmt.Errorf("%s sends on to %s://%s%s: the base URL has to lead there itself",
			req.URL.Host, at.Scheme, at.Host, at.Path)
	}

	return res, nil
}

// plainly says in words what is wrong with the address of a host that could not be asked, or of
// the proxy on the way there.
func plainly(err error, host string) error {
	var (
		op     *net.OpError
		lookup *net.DNSError
		record tls.RecordHeaderError
	)
	isDialed := errors.As(err, &op) && op.Op == "dial"

	switch {
	case op != nil && op.Op == "proxyconnect":
		return fmt.Errorf("the proxy does not work, %w", plainly(op.Err, "its address"))
	case isDialed && errors.Is(err, syscall.ECONNREFUSED):
		return fmt.Errorf("nothing is listening at %s", host)
	case isDialed && errors.As(err, &lookup) && lookup.IsNotFound && strings.HasSuffix(lookup.Name, ".ts.net"):
		return fmt.Errorf("%s is not on a tailnet that gyrouter is on: Tailscale is switched on "+
			"from the Endpoint page", lookup.Name)
	case isDialed && errors.As(err, &lookup) && lookup.IsNotFound:
		return fmt.Errorf("there is no host named %s", lookup.Name)
	case isDialed && op.Timeout(), errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("%s does not answer", host)
	case errors.As(err, &record):
		return fmt.Errorf("%s does not speak https", host)
	}

	return err
}

// Hush takes a credential's key out of what its upstream said, which goes on to clients: some
// repeat the key they refuse.
func Hush(cr *config.Credential, said string) string {
	key := secret(cr)
	if len(key) < 8 {
		return said // a stand-in, such as "none", that may be a word of the message
	}

	return strings.ReplaceAll(said, key, "[key]")
}

// Dial connects to a host. It is set as gyrouter starts, for those on its tailnet.
var Dial = (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext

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
	t.DialContext = Dial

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
