package upstream

import (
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
