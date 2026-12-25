package upstream

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gyohng/gyrouter/internal/config"
)

func TestAddress(t *testing.T) {
	tests := []struct{ base, path, want string }{
		{"https://a.test/v1/", "/chat/completions", "https://a.test/v1/chat/completions"},
		{"https://a.test/d/gpt?api-version=2024-10-21", "/chat/completions",
			"https://a.test/d/gpt/chat/completions?api-version=2024-10-21"},
		{"https://a.test/v1/?tenant=x", "/models?limit=1000",
			"https://a.test/v1/models?limit=1000&tenant=x"},
	}

	for _, tt := range tests {
		cr := &config.Credential{BaseURL: tt.base}

		req, err := newRequest(t.Context(), cr, "GET", tt.path, nil, false)
		if err != nil {
			t.Fatal(err)
		}

		if got := req.URL.String(); got != tt.want {
			t.Errorf("%s with %s is asked at %s, want %s", tt.base, tt.path, got, tt.want)
		}
	}
}

func TestUnreached(t *testing.T) {
	plain := httptest.NewServer(http.NotFoundHandler())
	defer plain.Close()

	gone := httptest.NewServer(nil)
	gone.Close()

	moved := httptest.NewServer(http.RedirectHandler("https://new.test/v1?key=k", 301))
	defer moved.Close()

	host := func(s *httptest.Server) string { return strings.TrimPrefix(s.URL, "http://") }

	tests := []struct{ base, proxy, want string }{
		{gone.URL, "", "nothing is listening at " + host(gone)},
		{"https://" + host(plain), "", host(plain) + " does not speak https"},
		{"http://nowhere.invalid", "", "there is no host named nowhere.invalid"},
		{moved.URL, "", host(moved) + " sends on to https://new.test/v1:"},
		{"http://a.test", gone.URL, "the proxy does not work, nothing is listening at its address"},
		{"https://a.test", "https://" + host(plain), "the proxy does not work, its address does not speak https"},
	}

	for _, tt := range tests {
		cr := &config.Credential{Method: "http", BaseURL: tt.base, Proxy: tt.proxy}

		_, err := Post(t.Context(), cr, "m", "/chat/completions", "application/json", nil, nil)
		if err == nil || !strings.HasPrefix(err.Error(), tt.want) {
			t.Errorf("%s: %v, want %s", tt.base, err, tt.want)
		}
	}
}

func TestHush(t *testing.T) {
	for _, tt := range []struct{ key, said, want string }{
		{"sk-12345678", "no such key: sk-12345678.", "no such key: [key]."},
		{"none", "none of these models", "none of these models"},
		{"", "a refusal", "a refusal"},
	} {
		if got := Hush(&config.Credential{Key: tt.key}, tt.said); got != tt.want {
			t.Errorf("%q: %q, want %q", tt.key, got, tt.want)
		}
	}
}
