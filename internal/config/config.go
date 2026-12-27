// Package config is everything the operator configures: one JSON file on disk, one
// immutable snapshot of it in memory.
package config

import (
	"crypto/rand"
	"encoding/json/jsontext"
	"slices"
	"strings"
	"time"
)

type Config struct {
	Settings    Settings     `json:"settings"`
	Credentials []Credential `json:"credentials"`
	Models      []Model      `json:"models"`
	Policies    []Policy     `json:"policies"`
	Keys        []Key        `json:"keys"`
	Trackers    []Tracker    `json:"trackers"`

	// Names of deleted keys and credentials by id: the log has only the id.
	Gone map[string]string `json:"gone"`

	// Lookups over the lists above, built by check.
	credentials map[string]*Credential
	models      map[string]*Model
	policies    map[string]*Policy
	keys        map[string]*Key // by the key's secret
}

type Settings struct {
	Password     string    `json:"password"` // bcrypt
	Secret       string    `json:"secret"`   // signs session cookies
	PublicURL    string    `json:"publicURL"`
	RequireKey   bool      `json:"requireKey"`
	PrivateAdmin bool      `json:"privateAdmin"`
	OptOut       bool      `json:"optOut"` // of vendors' telemetry and training, as far as it goes
	Tailscale    Tailscale `json:"tailscale"`
	Log          Log       `json:"log"`
}

type Tailscale struct {
	Enabled  bool   `json:"enabled"`
	Hostname string `json:"hostname"`
	Funnel   bool   `json:"funnel"`
}

type Log struct {
	Bodies   bool `json:"bodies"`
	Days     int  `json:"days"`
	BodyRows int  `json:"bodyRows"`
}

// Credential is one way to reach one account.
type Credential struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Preset string `json:"preset,omitzero"` // what filled the form; a label, nothing reads it
	Method string `json:"method"`          // http | cli | acp | tmux | script

	APIs    []string `json:"apis,omitempty"` // chat | responses | messages | completions
	BaseURL string   `json:"baseURL,omitzero"`
	Auth    string   `json:"auth,omitzero"` // key | oauth
	Key     string   `json:"key,omitzero"`
	OAuth   *OAuth   `json:"oauth,omitzero"`
	Proxy   string   `json:"proxy,omitzero"`

	Command string `json:"command,omitzero"`
	Driver  string `json:"driver,omitzero"` // cli: claude | codex | agy | grok; acp: codex app-server
	Ready   string `json:"ready,omitzero"`  // tmux: pattern of the idle prompt
	Dir     string `json:"dir,omitzero"`    // the process's home
	Env     string `json:"env,omitzero"`    // KEY=value per line
	Sandbox string `json:"sandbox,omitzero"`
	Image   string `json:"image,omitzero"`
	Tools   bool   `json:"tools,omitzero"` // cli, acp: it may use its own, and is no longer only a model

	Headers string                    `json:"headers,omitzero"` // Name: value per line
	Extra   map[string]jsontext.Value `json:"extra,omitempty"`  // by request kind
	Compat  Compat                    `json:"compat,omitzero"`
	Limit   int                       `json:"limit,omitzero"` // concurrent requests; 0 is unlimited

	// Its quota and rate limits are the account's, not each model's: one refusal cools them all.
	Shared bool `json:"shared,omitzero"`

	Parked bool `json:"parked,omitzero"` // kept with all its targets, and not asked
}

type OAuth struct {
	DeviceURL string `json:"deviceURL"`
	TokenURL  string `json:"tokenURL"`
	ClientID  string `json:"clientID"`
	Scope     string `json:"scope,omitzero"`

	Access  string    `json:"access,omitzero"`
	Refresh string    `json:"refresh,omitzero"`
	Expires time.Time `json:"expires,omitzero"`
}

// Compat is the quirks of an endpoint. Every zero value is the ordinary behaviour.
type Compat struct {
	Thinking        string `json:"thinking,omitzero"`
	MaxTokens       string `json:"maxTokens,omitzero"`
	NoDeveloper     bool   `json:"noDeveloper,omitzero"`
	NoStreamUsage   bool   `json:"noStreamUsage,omitzero"`
	ReplayReasoning bool   `json:"replayReasoning,omitzero"`
	NoAutoCache     bool   `json:"noAutoCache,omitzero"`
	CacheTTL        string `json:"cacheTTL,omitzero"`
	CacheControl    bool   `json:"cacheControl,omitzero"`
	PromptCacheKey  bool   `json:"promptCacheKey,omitzero"`
	NoPipe          bool   `json:"noPipe,omitzero"`
}

// Over returns c with every flag that o sets laid over it.
func (c Compat) Over(o Compat) Compat {
	if o.Thinking != "" {
		c.Thinking = o.Thinking
	}
	if o.MaxTokens != "" {
		c.MaxTokens = o.MaxTokens
	}
	if o.CacheTTL != "" {
		c.CacheTTL = o.CacheTTL
	}

	c.NoDeveloper = c.NoDeveloper || o.NoDeveloper
	c.NoStreamUsage = c.NoStreamUsage || o.NoStreamUsage
	c.ReplayReasoning = c.ReplayReasoning || o.ReplayReasoning
	c.NoAutoCache = c.NoAutoCache || o.NoAutoCache
	c.CacheControl = c.CacheControl || o.CacheControl
	c.PromptCacheKey = c.PromptCacheKey || o.PromptCacheKey
	c.NoPipe = c.NoPipe || o.NoPipe

	return c
}

// Model is a name clients ask for. Its path puts it in a folder: glm/glm-5.4 lives in glm.
type Model struct {
	ID      string            `json:"id"`
	Policy  string            `json:"policy,omitzero"`
	Targets []Target          `json:"targets"`
	Efforts map[string]string `json:"efforts,omitempty"` // level → what to send upstream
	Meta    Meta              `json:"meta,omitzero"`
	Hidden  bool              `json:"hidden,omitzero"`
	Created int64             `json:"created,omitzero"`
}

// Target is a credential with an upstream model name, or another model.
type Target struct {
	Credential string `json:"credential,omitzero"`
	Model      string `json:"model,omitzero"`
	Use        string `json:"use,omitzero"`
	Parked     bool   `json:"parked,omitzero"` // kept in the list, and not tried
	Weight     int    `json:"weight,omitzero"` // its part of the requests where they are weighted; 0 is 1
	Limit      int    `json:"limit,omitzero"`  // of this model at once, beside the credential's own limit

	Extra   map[string]jsontext.Value `json:"extra,omitempty"`
	Compat  Compat                    `json:"compat,omitzero"`
	Efforts map[string]string         `json:"efforts,omitempty"`
}

// Meta is what /v1/models reports about a model. Kind is chat, embedding, image, speech,
// transcription, realtime or moderation; the last two are listed, and not served.
type Meta struct {
	Name      string                    `json:"name,omitzero"`
	Kind      string                    `json:"kind,omitzero"`
	Context   int                       `json:"context,omitzero"`
	MaxOutput int                       `json:"maxOutput,omitzero"`
	Input     []string                  `json:"input,omitempty"` // text | image | audio | video | file
	Output    []string                  `json:"output,omitempty"`
	Reasoning bool                      `json:"reasoning,omitzero"`
	Tools     bool                      `json:"tools,omitzero"`
	Price     Price                     `json:"price,omitzero"`
	Extra     map[string]jsontext.Value `json:"extra,omitempty"` // merged into the /v1/models entry
}

// Price is in USD per million tokens.
type Price struct {
	Input      float64 `json:"input,omitzero"`
	Output     float64 `json:"output,omitzero"`
	CacheRead  float64 `json:"cacheRead,omitzero"`
	CacheWrite float64 `json:"cacheWrite,omitzero"`
}

// Policy is how a model walks its targets and how failures cool a target down.
type Policy struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Strategy  string   `json:"strategy"` // failover | round-robin | weighted | random | sticky | least-busy
	Retries   int      `json:"retries"`
	Attempts  int      `json:"attempts,omitzero"` // the most targets a request tries; 0 for all
	Backoff   Duration `json:"backoff"`
	Probe     Duration `json:"probe"`
	Wait      Duration `json:"wait"`
	FirstByte Duration `json:"firstByte"`
	Idle      Duration `json:"idle"`

	// A cooled target is probed with a small prompt of its own, beside the request that found
	// it due, instead of with that request.
	ProbeAside bool `json:"probeAside,omitzero"`

	// A conversation goes where the strategy sends each of its requests, and not, as it does
	// otherwise, back to the target that answered it last and has its prompt cached.
	Roam bool `json:"roam,omitzero"`

	// The same for failover, which otherwise goes back to its first target as soon as it can.
	Stay bool `json:"stay,omitzero"`
}

// DefaultPolicy is the id of the policy a model uses when it names none.
const DefaultPolicy = "default"

// Key is an API key handed to a client, with the models it may use.
type Key struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Key     string   `json:"key"`
	Enabled bool     `json:"enabled"`
	Models  []string `json:"models"` // ids and globs; a leading ! denies; empty allows all
	Note    string   `json:"note,omitzero"`

	Rate  int `json:"rate,omitzero"`  // requests a minute; 0 for no limit
	Daily int `json:"daily,omitzero"` // tokens a day; 0 for no limit
}

// Allows reports whether the key may use the model.
func (k *Key) Allows(model string) bool {
	allowed, listed := false, false

	for _, pattern := range k.Models {
		if deny, ok := strings.CutPrefix(pattern, "!"); ok {
			if match(deny, model) {
				return false
			}

			continue
		}

		listed = true
		allowed = allowed || match(pattern, model)
	}

	// A list that names nothing to allow — empty, or denials only — allows the rest.
	return allowed || !listed
}

// match reports whether s fits pattern, where * stands for any run of characters, / included.
func match(pattern, s string) bool {
	head, rest, wild := strings.Cut(pattern, "*")
	if !wild {
		return pattern == s
	}

	if !strings.HasPrefix(s, head) {
		return false
	}

	for s = s[len(head):]; ; s = s[1:] {
		if match(rest, s) {
			return true
		}

		if s == "" {
			return false
		}
	}
}

// Tracker is one tile on the quota dashboard.
type Tracker struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Credential string `json:"credential"`
	Kind       string `json:"kind"`
	Command    string `json:"command,omitzero"` // kind script

	// Kind url: where to ask, a path standing for one on the credential's host, and where in the
	// JSON of the answer the figures are, as in data.balance.
	URL   string `json:"url,omitzero"`
	Left  string `json:"left,omitzero"`
	Used  string `json:"used,omitzero"`
	Limit string `json:"limit,omitzero"`
	Unit  string `json:"unit,omitzero"` // USD when empty
}

// Duration is a time.Duration written as "2s" or "5m".
type Duration time.Duration

func (d Duration) String() string {
	s := time.Duration(d).String()

	// time prints 5m as 5m0s and 2h as 2h0m0s.
	for _, zero := range []string{"m0s", "h0m"} {
		if strings.HasSuffix(s, zero) {
			s = s[:len(s)-2]
		}
	}

	return s
}

func (d Duration) MarshalText() ([]byte, error) { return []byte(d.String()), nil }

func (d *Duration) UnmarshalText(text []byte) error {
	v, err := time.ParseDuration(string(text))
	*d = Duration(v)

	return err
}

// NewID returns a short random id for a credential, policy, key or tracker.
func NewID() string { return strings.ToLower(rand.Text()[:6]) }

// NewSecret returns 130 random bits in letters and digits: an API key, a signing secret.
func NewSecret() string { return strings.ToLower(rand.Text()) }

func (c *Config) Credential(id string) *Credential { return c.credentials[id] }

// Model finds a model by its id. Capitals are looked past where that leaves one: vendors and
// clients do not agree on them.
func (c *Config) Model(id string) *Model {
	if m := c.models[id]; m != nil {
		return m
	}

	var found *Model
	for i := range c.Models {
		m := &c.Models[i]
		if !strings.EqualFold(m.ID, id) {
			continue
		}

		if found != nil {
			return nil
		}

		found = m
	}

	return found
}

// Asks reports whether a credential is there and not parked, or, for "<credential>/<upstream
// model>", whether some model has that for a target, not parked.
func (c *Config) Asks(target string) bool {
	if id, _, isTarget := strings.Cut(target, "/"); !isTarget {
		cr := c.credentials[id]
		return cr != nil && !cr.Parked
	}

	return slices.ContainsFunc(c.Models, func(m Model) bool {
		return slices.ContainsFunc(m.Targets, func(t Target) bool {
			return t.Credential+"/"+t.Model == target && !c.IsParked(&t)
		})
	})
}

// IsParked reports whether a target is not to be tried, by itself or with its credential.
func (c *Config) IsParked(t *Target) bool {
	return t.Parked || t.Use == "" && c.credentials[t.Credential].Parked
}

// Policy returns the named policy, or the default one for an empty name.
func (c *Config) Policy(id string) *Policy {
	if id == "" {
		id = DefaultPolicy
	}

	return c.policies[id]
}

// Key finds an API key by its secret.
func (c *Config) Key(secret string) *Key { return c.keys[secret] }
