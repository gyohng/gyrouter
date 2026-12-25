package config

import (
	"encoding/json/jsontext"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestKeyAllows(t *testing.T) {
	tests := []struct {
		models []string
		model  string
		want   bool
	}{
		{nil, "glm/glm-5.4", true},
		{[]string{"glm/*"}, "glm/glm-5.4", true},
		{[]string{"glm/*"}, "glm/coding/glm-5.4", true},
		{[]string{"glm/*"}, "glmx/glm-5.4", false},
		{[]string{"glm/*", "smart"}, "smart", true},
		{[]string{"glm/*", "smart"}, "smarter", false},
		{[]string{"*-mini"}, "openai/gpt-6-mini", true},
		{[]string{"glm/*", "!glm/glm-5.4"}, "glm/glm-5.4", false},
		{[]string{"!glm/glm-5.4", "glm/*"}, "glm/glm-5.4", false},
		{[]string{"!glm/*"}, "glm/glm-5.4", false},
		{[]string{"!glm/*"}, "claude/fable", true},
	}

	for _, tt := range tests {
		k := Key{Models: tt.models}
		if got := k.Allows(tt.model); got != tt.want {
			t.Errorf("%v allows %q = %v, want %v", tt.models, tt.model, got, tt.want)
		}
	}
}

func TestModel(t *testing.T) {
	c := Config{
		Models: []Model{{ID: "glm-5"}, {ID: "Kimi"}, {ID: "KIMI"}},
		models: map[string]*Model{},
	}
	for i := range c.Models {
		c.models[c.Models[i].ID] = &c.Models[i]
	}

	for asked, want := range map[string]string{
		"glm-5": "glm-5", "GLM-5": "glm-5", "KIMI": "KIMI", "kimi": "", "glm": "",
	} {
		got := ""
		if m := c.Model(asked); m != nil {
			got = m.ID
		}

		if got != want {
			t.Errorf("%s is %q, want %q", asked, got, want)
		}
	}
}

func TestDuration(t *testing.T) {
	tests := []struct {
		d    time.Duration
		text string
	}{
		{0, "0s"},
		{2 * time.Second, "2s"},
		{5 * time.Minute, "5m"},
		{90 * time.Second, "1m30s"},
		{2 * time.Hour, "2h"},
		{250 * time.Millisecond, "250ms"},
	}

	for _, tt := range tests {
		if got := Duration(tt.d).String(); got != tt.text {
			t.Errorf("%v prints as %q, want %q", tt.d, got, tt.text)
		}

		var back Duration
		if err := back.UnmarshalText([]byte(tt.text)); err != nil || back != Duration(tt.d) {
			t.Errorf("%q reads as %v (%v), want %v", tt.text, time.Duration(back), err, tt.d)
		}
	}
}

func TestCheck(t *testing.T) {
	http := Credential{ID: "c1", Name: "Z.ai", Method: "http", APIs: []string{"chat"},
		BaseURL: "https://api.z.ai/v4", Auth: "key"}

	tests := []struct {
		name   string
		change func(*Config)
		want   string // part of the error, or "" for a valid config
	}{
		{"valid", func(c *Config) {}, ""},
		{"combo", func(c *Config) {
			c.Models = append(c.Models, Model{ID: "smart", Targets: []Target{{Use: "glm/glm-5.4"}}})
		}, ""},
		{"duplicate credential", func(c *Config) {
			c.Credentials = append(c.Credentials, http)
		}, "used twice"},
		{"unknown method", func(c *Config) { c.Credentials[0].Method = "smoke" }, "access method"},
		{"bad base URL", func(c *Config) { c.Credentials[0].BaseURL = "api.z.ai" }, "base URL"},
		{"sign-in without a token URL", func(c *Config) {
			c.Credentials[0].Auth = "oauth"
			c.Credentials[0].OAuth = &OAuth{DeviceURL: "https://auth.x.ai/device", ClientID: "gy"}
		}, "a token URL"},
		{"sign-in to a vendor that forbids it", func(c *Config) {
			c.Credentials[0].Auth = "oauth"
			c.Credentials[0].BaseURL = "https://API.Anthropic.com./v1"
			c.Credentials[0].OAuth = &OAuth{DeviceURL: "https://console.anthropic.com/device",
				TokenURL: "https://console.anthropic.com/token", ClientID: "gy"}
		}, "anthropic.com forbids"},
		{"sign-in to grok", func(c *Config) {
			c.Credentials[0].Auth = "oauth"
			c.Credentials[0].BaseURL = "https://cli-chat-proxy.grok.com/v1"
			c.Credentials[0].OAuth = &OAuth{DeviceURL: "https://auth.x.ai/device",
				TokenURL: "https://auth.x.ai/token", ClientID: "gy"}
		}, ""},
		{"bad header", func(c *Config) { c.Credentials[0].Headers = "X-Title gyrouter" }, "headers"},
		{"bad extra kind", func(c *Config) {
			c.Credentials[0].Extra = map[string]jsontext.Value{"chatty": jsontext.Value(`{}`)}
		}, "request kind"},
		{"bad thinking", func(c *Config) { c.Credentials[0].Compat.Thinking = "zai" }, "thinking"},
		{"cli without driver", func(c *Config) {
			c.Credentials[0] = Credential{ID: "c1", Method: "cli", Command: "claude"}
		}, "driver"},
		{"cli that signs in with an account", func(c *Config) {
			c.Credentials[0] = Credential{ID: "c1", Method: "cli", Driver: "claude", Command: "claude",
				Auth: "oauth"}
		}, "login of its own"},
		{"docker without image", func(c *Config) {
			c.Credentials[0] = Credential{ID: "c1", Method: "script", Command: "x", Sandbox: "docker"}
		}, "image"},
		{"dangling credential", func(c *Config) {
			c.Models[0].Targets[0].Credential = "gone"
		}, "does not exist"},
		{"dangling use", func(c *Config) {
			c.Models[0].Targets = []Target{{Use: "gone"}}
		}, "does not exist"},
		{"target is both", func(c *Config) {
			c.Models[0].Targets[0].Use = "glm/glm-5.4"
		}, "or another model"},
		{"duplicate model", func(c *Config) { c.Models = append(c.Models, c.Models[0]) }, "already"},
		{"model id with glob", func(c *Config) { c.Models[0].ID = "glm/*" }, "model id"},
		{"cycle", func(c *Config) {
			c.Models = append(c.Models,
				Model{ID: "a", Targets: []Target{{Use: "b"}}},
				Model{ID: "b", Targets: []Target{{Use: "a"}}})
		}, "leads back to itself"},
		{"cycle further on", func(c *Config) {
			c.Models = append(c.Models,
				Model{ID: "z", Targets: []Target{{Use: "a"}}},
				Model{ID: "a", Targets: []Target{{Use: "b"}}},
				Model{ID: "b", Targets: []Target{{Use: "a"}}})
		}, `"a" leads back to itself`},
		{"self reference", func(c *Config) {
			c.Models[0].Targets = []Target{{Use: "glm/glm-5.4"}}
		}, "itself"},
		{"unknown policy", func(c *Config) { c.Models[0].Policy = "gone" }, "policy"},
		{"default policy deleted", func(c *Config) { c.Policies = nil }, "default policy"},
		{"bad strategy", func(c *Config) { c.Policies[0].Strategy = "astrology" }, "strategy"},
		{"duplicate key", func(c *Config) {
			c.Keys = []Key{{ID: "k1", Name: "a", Key: "gy-1"}, {ID: "k2", Name: "b", Key: "gy-1"}}
		}, "same value"},
		{"tailnet name with a dot", func(c *Config) {
			c.Settings.Tailscale.Hostname = "gy.router"
		}, "Tailscale hostname"},
		{"tracker without credential", func(c *Config) {
			c.Trackers = []Tracker{{ID: "t1", Name: "plan", Credential: "gone", Kind: "zai"}}
		}, "does not exist"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := defaults()
			c.Credentials = []Credential{http}
			c.Models = []Model{{
				ID:      "glm/glm-5.4",
				Targets: []Target{{Credential: "c1", Model: "glm-5.4"}},
			}}
			tt.change(c)

			err := c.check()

			switch {
			case tt.want == "" && err != nil:
				t.Fatalf("valid config rejected: %v", err)
			case tt.want != "" && err == nil:
				t.Fatalf("accepted, want an error about %q", tt.want)
			case tt.want != "" && !strings.Contains(err.Error(), tt.want):
				t.Fatalf("error %q does not mention %q", err, tt.want)
			}
		})
	}
}

func TestFile(t *testing.T) {
	dir := t.TempDir()

	f, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}

	before := f.Snapshot()
	if before.Policy("") == nil || !before.Settings.RequireKey || !before.Settings.OptOut {
		t.Fatal("a fresh config lacks its defaults")
	}

	err = f.Update(func(c *Config) error {
		c.Credentials = append(c.Credentials, Credential{ID: "c1", Name: "local", Method: "http",
			APIs: []string{"chat"}, BaseURL: "http://localhost:1234/v1", Auth: "key",
			Extra: map[string]jsontext.Value{"chat": jsontext.Value(`{"tool_stream":true}`)}})
		c.Models = append(c.Models, Model{ID: "local/qwen",
			Targets: []Target{{Credential: "c1", Model: "qwen"}}})
		c.Keys = append(c.Keys, Key{ID: "k1", Name: "laptop", Key: "gy-secret", Enabled: true})

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(before.Models) != 0 {
		t.Error("Update changed a snapshot that was already handed out")
	}

	err = f.Update(func(c *Config) error {
		c.Models[0].Targets[0].Credential = "gone"
		return nil
	})
	if err == nil {
		t.Error("an invalid change was saved")
	}

	info, err := os.Stat(filepath.Join(dir, "config.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("config.json: %v, mode %v, want 0600", err, info.Mode().Perm())
	}

	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}

	c := reopened.Snapshot()
	m, k := c.Model("local/qwen"), c.Key("gy-secret")

	if m == nil || k == nil || c.Credential(m.Targets[0].Credential) == nil {
		t.Fatal("the saved config did not come back whole")
	}

	if got := string(c.Credentials[0].Extra["chat"]); !strings.Contains(got, "tool_stream") {
		t.Errorf("extra JSON came back as %q", got)
	}

	if len(c.Policies) != 1 {
		t.Errorf("%d policies after a round trip, want the one default", len(c.Policies))
	}
}
