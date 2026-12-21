package upstream

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
)

// office is an authorization server that answers from a script: for a device code, and
// then, call after call, for tokens; the last answer repeats.
type office struct {
	mu     sync.Mutex
	device string
	tokens []string
	asked  []string // the forms it was sent
}

func (o *office) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()

	o.mu.Lock()
	defer o.mu.Unlock()

	o.asked = append(o.asked, r.URL.Path+"?"+r.PostForm.Encode())

	said := o.device
	if r.URL.Path == "/token" {
		said = o.tokens[0]

		if len(o.tokens) > 1 {
			o.tokens = o.tokens[1:]
		}
	}

	w.Header().Set("Content-Type", "application/json")
	if strings.Contains(said, `"error"`) {
		w.WriteHeader(http.StatusBadRequest)
	}

	io.WriteString(w, said)
}

func (o *office) heard() []string {
	o.mu.Lock()
	defer o.mu.Unlock()

	return slices.Clone(o.asked)
}

// signedIn is a config with one credential that signs in at an office, and what keeps its
// tokens.
func signedIn(t *testing.T, o *office, held config.OAuth) (*Tokens, chan string) {
	at := httptest.NewServer(o)
	t.Cleanup(at.Close)

	file, err := config.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	held.DeviceURL, held.TokenURL, held.ClientID = at.URL+"/device", at.URL+"/token", "gy"

	err = file.Update(func(c *config.Config) error {
		c.Credentials = []config.Credential{{
			ID: "x", Name: "Account", Method: "http", Auth: "oauth", OAuth: &held,
			APIs: []string{"responses"}, BaseURL: "https://api.example/v1",
		}}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	ended := make(chan string, 1)

	return &Tokens{
		Config: file,
		Log:    slog.New(slog.DiscardHandler),
		Ended:  func(_, failure string) { ended <- failure },
	}, ended
}

const (
	pending = `{"error":"authorization_pending"}`
	code    = `{"device_code":"dev-1","user_code":"WDJB-MJHT","interval":0.01,"expires_in":60,` +
		`"verification_uri":"https://example.com/device",` +
		`"verification_uri_complete":"https://example.com/device?user_code=WDJB-MJHT"}`
)

func TestSignIn(t *testing.T) {
	tests := []struct {
		name    string
		device  string
		tokens  []string
		refused string // by the server, before there is a code
		failure string // of the sign-in, once it is over
		holds   string // access and refresh token afterwards
	}{
		{
			name:   "through after a while",
			device: code,
			tokens: []string{pending, pending, `{"access_token":"a1","refresh_token":"r1"}`},
			holds:  "a1 r1",
		},
		{
			name:    "the person says no",
			device:  code,
			tokens:  []string{pending, `{"error":"access_denied","error_description":"denied"}`},
			failure: "denied",
			holds:   "a0 r0",
		},
		{
			name:    "the code runs out",
			device:  strings.Replace(code, `"expires_in":60`, `"expires_in":0.3`, 1),
			tokens:  []string{pending},
			failure: "the code ran out before the sign-in was finished",
			holds:   "a0 r0",
		},
		{
			name:    "a client the server does not know",
			device:  `{"error":"invalid_client","error_description":"unknown client"}`,
			refused: "unknown client",
		},
		{
			name:    "a page that is no page",
			device:  strings.Replace(code, `"https://example.com/device"`, `"javascript:alert(1)"`, 1),
			refused: "the answer names no page to sign in at",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := &office{device: tt.device, tokens: tt.tokens}
			tokens, ended := signedIn(t, o, config.OAuth{Access: "a0", Refresh: "r0", Scope: "all"})
			cr := tokens.Config.Snapshot().Credential("x")

			device, err := tokens.SignIn(t.Context(), cr)
			if tt.refused != "" {
				if err == nil || err.Error() != tt.refused {
					t.Fatalf("refused with %v, want %q", err, tt.refused)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if device.Code != "WDJB-MJHT" || device.URL != "https://example.com/device" ||
				!strings.HasSuffix(device.Link, "?user_code=WDJB-MJHT") {
				t.Errorf("shown %+v", device)
			}

			if failure := <-ended; failure != tt.failure {
				t.Errorf("ended with %q, want %q", failure, tt.failure)
			}

			now := tokens.Config.Snapshot().Credential("x").OAuth
			if holds := now.Access + " " + now.Refresh; holds != tt.holds {
				t.Errorf("holds %q, want %q", holds, tt.holds)
			}

			poll := "/token?client_id=gy&device_code=dev-1" +
				"&grant_type=urn%3Aietf%3Aparams%3Aoauth%3Agrant-type%3Adevice_code"

			asked := o.heard()
			if asked[0] != "/device?client_id=gy&scope=all" || asked[1] != poll {
				t.Errorf("asked for a code with %s, and for tokens with %s", asked[0], asked[1])
			}
		})
	}
}

// A second sign-in takes over: the first ends without a word, and without its tokens.
func TestSignInAgain(t *testing.T) {
	o := &office{device: code, tokens: []string{pending}}
	tokens, ended := signedIn(t, o, config.OAuth{})
	cr := tokens.Config.Snapshot().Credential("x")

	for range 2 {
		if _, err := tokens.SignIn(t.Context(), cr); err != nil {
			t.Fatal(err)
		}
	}

	o.mu.Lock()
	o.tokens = []string{`{"access_token":"a1"}`}
	o.mu.Unlock()

	if failure := <-ended; failure != "" {
		t.Errorf("ended with %q", failure)
	}

	select {
	case failure := <-ended:
		t.Errorf("the sign-in that was taken over ended too, with %q", failure)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestRenew(t *testing.T) {
	tests := []struct {
		name   string
		answer string
		stale  bool   // the caller's token is one renewal behind already
		holds  string // access and refresh token afterwards
		fails  string
		asked  int
	}{
		{
			name:   "a new token, the refresh token as it was",
			answer: `{"access_token":"a1","expires_in":7200}`,
			holds:  "a1 r0", asked: 1,
		},
		{
			name:   "both anew",
			answer: `{"access_token":"a1","refresh_token":"r1"}`,
			holds:  "a1 r1", asked: 1,
		},
		{
			name:   "a sign-in that is over",
			answer: `{"error":"invalid_grant","error_description":"token revoked"}`,
			holds:  " ", fails: "Account is signed out: token revoked", asked: 1,
		},
		{
			name:   "a server in trouble",
			answer: `{"error":"temporarily_unavailable"}`,
			holds:  "a0 r0", fails: "temporarily_unavailable", asked: 1,
		},
		{
			name:  "renewed by another while this one waited",
			stale: true,
			holds: "a0 r0",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := &office{tokens: []string{tt.answer}}
			held := config.OAuth{Access: "a0", Refresh: "r0", Expires: time.Now().Add(time.Hour)}
			tokens, _ := signedIn(t, o, held)

			cr := tokens.Config.Snapshot().Credential("x")
			if tt.stale {
				old := *cr.OAuth
				old.Access = "before a0"
				cr = &config.Credential{ID: "x", Name: "Account", OAuth: &old}
			}

			got, err := tokens.Renew(t.Context(), cr)

			switch {
			case tt.fails != "":
				if err == nil || err.Error() != tt.fails {
					t.Errorf("failed with %v, want %q", err, tt.fails)
				}
			case err != nil:
				t.Fatal(err)
			case got.OAuth.Access != strings.Fields(tt.holds)[0]:
				t.Errorf("answered with the token %q", got.OAuth.Access)
			}

			now := tokens.Config.Snapshot().Credential("x").OAuth
			if holds := now.Access + " " + now.Refresh; holds != tt.holds {
				t.Errorf("holds %q, want %q", holds, tt.holds)
			}

			if now.Access == "" != now.Expires.IsZero() {
				t.Errorf("holds %q until %v", now.Access, now.Expires)
			}

			want := []string{"/token?client_id=gy&grant_type=refresh_token&refresh_token=r0"}
			if asked := o.heard(); !slices.Equal(asked, want[:tt.asked]) {
				t.Errorf("the server was asked %v", asked)
			}
		})
	}
}

// Keep renews what is about to run out and leaves the rest alone.
func TestKeep(t *testing.T) {
	o := &office{tokens: []string{`{"access_token":"a1"}`}}
	held := config.OAuth{Access: "a0", Refresh: "r0", Expires: time.Now().Add(time.Hour)}
	tokens, _ := signedIn(t, o, held)

	// A second credential, looked at after the first, has four minutes left.
	err := tokens.Config.Update(func(c *config.Config) error {
		soon, held := c.Credentials[0], *c.Credentials[0].OAuth
		held.Expires = time.Now().Add(4 * time.Minute)
		soon.ID, soon.Name, soon.OAuth = "soon", "Soon", &held
		c.Credentials = append(c.Credentials, soon)

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	go tokens.Keep(ctx)

	access := func(id string) string { return tokens.Config.Snapshot().Credential(id).OAuth.Access }

	for began := time.Now(); access("soon") != "a1"; time.Sleep(time.Millisecond) {
		if time.Since(began) > 5*time.Second {
			t.Fatal("the token with four minutes left was not renewed")
		}
	}

	if access("x") != "a0" {
		t.Error("the token with an hour left was renewed")
	}
}
