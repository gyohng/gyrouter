package upstream

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
)

// Tokens signs credentials in — the device flow of RFC 8628 — and renews what they hold.
type Tokens struct {
	Config *config.File
	Log    *slog.Logger
	Ended  func(credential, failure string) // a sign-in is over; no failure is a success

	renewing sync.Mutex // one renewal at a time: whoever waited finds the work done

	mu      sync.Mutex
	waiting map[string]context.CancelFunc // the latest sign-in of each credential
}

// Device is what a person takes to a browser to finish a sign-in.
type Device struct {
	Code    string `json:"code"`
	URL     string `json:"url"`           // where to type the code
	Link    string `json:"link,omitzero"` // the same page with the code filled in
	Expires int64  `json:"expires"`       // unix ms
}

// grant is what an authorization server answers with: a device code, tokens, or a refusal.
type grant struct {
	DeviceCode string  `json:"device_code"`
	UserCode   string  `json:"user_code"`
	URL        string  `json:"verification_uri"`
	Link       string  `json:"verification_uri_complete"`
	Interval   float64 `json:"interval"` // seconds from one poll to the next

	Access    string  `json:"access_token"`
	Refresh   string  `json:"refresh_token"`
	ExpiresIn float64 `json:"expires_in"` // seconds: of the device code, or of the access token

	Error string `json:"error"`
	Said  string `json:"error_description"`
}

func (g grant) refusal() error { return errors.New(cmp.Or(g.Said, g.Error)) }

func seconds(n float64) time.Duration { return time.Duration(n * float64(time.Second)) }

// secret is what a credential proves itself with: its key, or the token it signed in for.
func secret(cr *config.Credential) string {
	if cr.Auth == "oauth" {
		return cr.OAuth.Access
	}

	return cr.Key
}

// request posts a form to a credential's authorization server. A refusal in the server's
// own terms comes back in the grant; the error is for an answer that is no grant at all.
func request(
	ctx context.Context, cr *config.Credential, address string, form url.Values,
) (grant, error) {
	body := strings.NewReader(form.Encode())

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, body)
	if err != nil {
		return grant{}, err
	}

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	t, err := transport(cr.Proxy)
	if err != nil {
		return grant{}, err
	}

	res, err := t.RoundTrip(req)
	if err != nil {
		return grant{}, err
	}
	defer res.Body.Close()

	said, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return grant{}, err
	}

	var g grant
	if json.Unmarshal(said, &g) != nil || (res.StatusCode/100 != 2 && g.Error == "") {
		return grant{}, fmt.Errorf("%s answered %d %.200s", req.URL.Host, res.StatusCode, said)
	}

	return g, nil
}

// SignIn begins a sign-in and answers with what to show the person. The tokens land in the
// credential once they are through, and Ended is told either way.
func (t *Tokens) SignIn(ctx context.Context, cr *config.Credential) (Device, error) {
	o := cr.OAuth

	form := url.Values{"client_id": {o.ClientID}}
	if o.Scope != "" {
		form.Set("scope", o.Scope)
	}

	g, err := request(ctx, cr, o.DeviceURL, form)
	if err != nil {
		return Device{}, err
	}

	if g.Error != "" {
		return Device{}, g.refusal()
	}

	// The page is shown as a link, so it has to be one.
	isPage := func(address string) bool {
		u, err := url.Parse(address)

		return err == nil && (u.Scheme == "https" || u.Scheme == "http")
	}

	if g.DeviceCode == "" || !isPage(g.URL) {
		return Device{}, errors.New("the answer names no page to sign in at")
	}

	if !isPage(g.Link) {
		g.Link = ""
	}

	life := seconds(cmp.Or(g.ExpiresIn, 600))
	waiting, cancel := context.WithTimeout(context.Background(), life)

	// A second sign-in takes the place of the first.
	t.mu.Lock()
	if stop := t.waiting[cr.ID]; stop != nil {
		stop()
	}

	if t.waiting == nil {
		t.waiting = map[string]context.CancelFunc{}
	}

	t.waiting[cr.ID] = cancel
	t.mu.Unlock()

	go func() {
		defer cancel()
		t.await(waiting, cr, g)
	}()

	return Device{g.UserCode, g.URL, g.Link, time.Now().Add(life).UnixMilli()}, nil
}

// await asks for the tokens until the person is through, has said no, or the code has run
// out.
func (t *Tokens) await(ctx context.Context, cr *config.Credential, g grant) {
	every := seconds(cmp.Or(g.Interval, 5))

	form := url.Values{
		"grant_type":  {"urn:ietf:params:oauth:grant-type:device_code"},
		"device_code": {g.DeviceCode},
		"client_id":   {cr.OAuth.ClientID},
	}

	for {
		select {
		case <-ctx.Done():
			// A sign-in that another took over ends without a word.
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				t.Ended(cr.ID, "the code ran out before the sign-in was finished")
			}

			return
		case <-time.After(every):
		}

		got, err := request(ctx, cr, cr.OAuth.TokenURL, form)

		switch {
		case err != nil, got.Error == "authorization_pending": // asked again in a while
		case got.Error == "slow_down":
			every += 5 * time.Second
		case got.Error != "":
			t.Ended(cr.ID, got.refusal().Error())
			return
		default:
			failure := ""
			if err := t.save(cr.ID, got); err != nil {
				failure = err.Error()
			}

			t.Ended(cr.ID, failure)

			return
		}
	}
}

// save writes the tokens of a grant into the credential; a grant without any signs it out.
func (t *Tokens) save(id string, g grant) error {
	return t.Config.Update(func(c *config.Config) error {
		i := slices.IndexFunc(c.Credentials, func(cr config.Credential) bool { return cr.ID == id })
		if i < 0 || c.Credentials[i].OAuth == nil {
			return errors.New("the credential is no longer one that signs in")
		}

		o := c.Credentials[i].OAuth
		o.Access, o.Refresh, o.Expires = g.Access, g.Refresh, time.Time{}

		if g.Access != "" {
			life := seconds(cmp.Or(g.ExpiresIn, 3600))
			o.Expires = time.Now().UTC().Add(life).Truncate(time.Second)
		}

		return nil
	})
}

// Renew trades a credential's refresh token for new tokens, and answers with the
// credential as it is afterwards.
func (t *Tokens) Renew(ctx context.Context, cr *config.Credential) (*config.Credential, error) {
	t.renewing.Lock()
	defer t.renewing.Unlock()

	now := t.Config.Snapshot().Credential(cr.ID)

	switch {
	case now == nil || now.OAuth == nil:
		return nil, fmt.Errorf("%s is no longer a credential that signs in", cr.Name)
	case now.OAuth.Access != cr.OAuth.Access:
		return now, nil
	case now.OAuth.Refresh == "":
		return nil, fmt.Errorf("%s has nothing to renew its sign-in with", cr.Name)
	}

	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	g, err := request(ctx, now, now.OAuth.TokenURL, url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {now.OAuth.Refresh},
		"client_id":     {now.OAuth.ClientID},
	})
	if err != nil {
		return nil, err
	}

	// A refresh token the server no longer takes will not be taken later either.
	if g.Error == "invalid_grant" {
		if err := t.save(cr.ID, grant{}); err != nil {
			return nil, err
		}

		return nil, fmt.Errorf("%s is signed out: %w", cr.Name, g.refusal())
	}

	if g.Error != "" {
		return nil, g.refusal()
	}

	g.Refresh = cmp.Or(g.Refresh, now.OAuth.Refresh) // a server that does not rotate sends none

	if err := t.save(cr.ID, g); err != nil {
		return nil, err
	}

	return t.Config.Snapshot().Credential(cr.ID), nil
}

// Keep renews, each minute, every token that has less than five minutes left.
func (t *Tokens) Keep(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()

	for {
		for _, cr := range t.Config.Snapshot().Credentials {
			if cr.Auth != "oauth" || cr.OAuth.Refresh == "" ||
				time.Until(cr.OAuth.Expires) > 5*time.Minute {
				continue
			}

			if _, err := t.Renew(ctx, &cr); err != nil {
				t.Log.Warn("a sign-in was not renewed", "credential", cr.Name, "err", err)
			}
		}

		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
