package config

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

var (
	apis       = []string{"chat", "responses", "messages", "completions"}
	drivers    = []string{"claude", "codex", "agy", "grok"}
	sandboxes  = []string{"", "auto", "none", "landlock", "bwrap", "seatbelt", "docker"}
	strategies = []string{"failover", "round-robin", "weighted", "random", "sticky", "least-busy"}
	modelKinds = []string{"", "chat", "embedding", "image", "speech", "transcription",
		"realtime", "moderation", "rerank", "video"}

	// Vendors whose terms forbid signing in to their API through a proxy: they are reached
	// through their own CLI instead, as claude, codex and agy.
	unproxied = []string{
		"anthropic.com", "claude.ai", "claude.com", "openai.com", "chatgpt.com",
		"google.com", "googleapis.com",
	}

	// A name on a tailnet is one DNS label.
	hostname = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

	thinkings = []string{
		"", "effort", "reasoning", "adaptive", "budget", "toggle", "string", "qwen", "template",
		"off",
	}
	// What a request going upstream can be; extra JSON is kept per kind.
	requestKinds = []string{
		"chat", "responses", "messages", "completions", "embeddings", "images", "audio",
	}
)

// check validates c and builds its lookups. The error names the first problem in words the
// admin UI can show as they are.
func (c *Config) check() error {
	if h := c.Settings.Tailscale.Hostname; h != "" && !hostname.MatchString(h) {
		return errors.New("the Tailscale hostname has to be lowercase letters, digits and dashes")
	}

	c.credentials = make(map[string]*Credential, len(c.Credentials))
	c.models = make(map[string]*Model, len(c.Models))
	c.policies = make(map[string]*Policy, len(c.Policies))
	c.keys = make(map[string]*Key, len(c.Keys))

	for i := range c.Credentials {
		cr := &c.Credentials[i]
		if err := cr.check(); err != nil {
			return fmt.Errorf("credential %q: %w", cr.Name, err)
		}

		if c.credentials[cr.ID] != nil {
			return fmt.Errorf("credential id %q is used twice", cr.ID)
		}

		c.credentials[cr.ID] = cr
	}

	for i := range c.Policies {
		p := &c.Policies[i]
		if err := p.check(); err != nil {
			return fmt.Errorf("policy %q: %w", p.Name, err)
		}

		if c.policies[p.ID] != nil {
			return fmt.Errorf("policy id %q is used twice", p.ID)
		}

		c.policies[p.ID] = p
	}

	if c.policies[DefaultPolicy] == nil {
		return errors.New("the default policy can be edited, not deleted")
	}

	for i := range c.Models {
		m := &c.Models[i]
		if c.models[m.ID] != nil {
			return fmt.Errorf("there is a model %q already", m.ID)
		}

		c.models[m.ID] = m
	}

	for i := range c.Models {
		m := &c.Models[i]
		if err := c.checkModel(m); err != nil {
			return fmt.Errorf("model %q: %w", m.ID, err)
		}
	}

	if id := c.cycle(); id != "" {
		return fmt.Errorf("model %q leads back to itself", id)
	}

	for i := range c.Keys {
		k := &c.Keys[i]
		if k.ID == "" || k.Key == "" {
			return fmt.Errorf("key %q needs an id and a value", k.Name)
		}

		if c.keys[k.Key] != nil {
			return fmt.Errorf("key %q has the same value as key %q", k.Name, c.keys[k.Key].Name)
		}

		c.keys[k.Key] = k
	}

	for _, t := range c.Trackers {
		if t.ID == "" || t.Kind == "" {
			return fmt.Errorf("tracker %q needs an id and a kind", t.Name)
		}

		if c.credentials[t.Credential] == nil {
			return fmt.Errorf("tracker %q names a credential that does not exist", t.Name)
		}

		if t.Kind == "url" && (t.URL == "" || t.Left == "" && t.Used == "") {
			return fmt.Errorf("tracker %q needs an address, and which figure is what is left or used", t.Name)
		}
	}

	return nil
}

func (cr *Credential) check() error {
	if cr.ID == "" {
		return errors.New("needs an id")
	}

	if cr.Auth == "oauth" && cr.Method != "http" {
		return errors.New("only an HTTP credential signs in with an account: a CLI has a login of its own")
	}

	switch cr.Method {
	case "http":
		if len(cr.APIs) == 0 {
			return errors.New("needs at least one API it speaks")
		}

		for _, api := range cr.APIs {
			if !slices.Contains(apis, api) {
				return fmt.Errorf("does not know the API %q", api)
			}
		}

		isAddress := func(s string) bool {
			u, err := url.Parse(s)

			return err == nil && u.Host != "" && (u.Scheme == "http" || u.Scheme == "https")
		}

		if !isAddress(cr.BaseURL) {
			return errors.New("the base URL has to be an http or https address")
		}

		if cr.Auth != "key" && cr.Auth != "oauth" {
			return errors.New("auth has to be key or oauth")
		}

		if o := cr.OAuth; cr.Auth == "oauth" &&
			(o == nil || !isAddress(o.DeviceURL) || !isAddress(o.TokenURL) || o.ClientID == "") {
			return errors.New("signing in needs a device URL, a token URL and a client id")
		}

		if cr.Auth == "oauth" {
			for _, address := range []string{cr.BaseURL, cr.OAuth.DeviceURL, cr.OAuth.TokenURL} {
				if vendor := unproxiedAt(address); vendor != "" {
					return fmt.Errorf("%s forbids signing in through a proxy: use its CLI", vendor)
				}
			}
		}

	case "cli", "acp", "tmux", "script":
		if cr.Command == "" {
			return errors.New("needs a command")
		}

		if cr.Method == "cli" && !slices.Contains(drivers, cr.Driver) {
			return fmt.Errorf("does not know the driver %q", cr.Driver)
		}

		if cr.Method == "acp" && cr.Driver != "" && cr.Driver != "codex" {
			return fmt.Errorf("speaks ACP, or codex app-server with the driver codex, not %q",
				cr.Driver)
		}

		if cr.Method == "tmux" {
			if _, err := regexp.Compile(cr.Ready); err != nil || cr.Ready == "" {
				return errors.New("needs a pattern for the idle prompt")
			}
		}

		if !slices.Contains(sandboxes, cr.Sandbox) {
			return fmt.Errorf("does not know the sandbox %q", cr.Sandbox)
		}

		if cr.Sandbox == "docker" && cr.Image == "" {
			return errors.New("needs an image to run its container from")
		}

		if cr.Tools && cr.Sandbox == "none" {
			return errors.New("can have the CLI's own tools only in a sandbox")
		}

	default:
		return fmt.Errorf("does not know the access method %q", cr.Method)
	}

	if _, err := Pairs(cr.Headers, ":"); err != nil {
		return fmt.Errorf("headers: %w", err)
	}

	if _, err := Pairs(cr.Env, "="); err != nil {
		return fmt.Errorf("environment: %w", err)
	}

	if cr.Limit < 0 {
		return errors.New("the concurrency limit cannot be negative")
	}

	return checkTuning(cr.Extra, cr.Compat)
}

// checkTuning validates what a credential and a target both carry.
func checkTuning(extra map[string]jsontext.Value, compat Compat) error {
	for kind, fields := range extra {
		if !slices.Contains(requestKinds, kind) {
			return fmt.Errorf("extra JSON is kept per request kind, and %q is not one", kind)
		}

		if fields.Kind() != '{' {
			return fmt.Errorf("the extra JSON for %s has to be an object", kind)
		}
	}

	if !slices.Contains(thinkings, compat.Thinking) {
		return fmt.Errorf("does not know the thinking format %q", compat.Thinking)
	}

	switch compat.MaxTokens {
	case "", "max_tokens", "max_completion_tokens":
	default:
		return fmt.Errorf("maxTokens cannot be %q", compat.MaxTokens)
	}

	if compat.CacheTTL != "" && compat.CacheTTL != "1h" {
		return fmt.Errorf("cacheTTL cannot be %q", compat.CacheTTL)
	}

	return nil
}

func (p *Policy) check() error {
	if p.ID == "" {
		return errors.New("needs an id")
	}

	if !slices.Contains(strategies, p.Strategy) {
		return fmt.Errorf("does not know the strategy %q", p.Strategy)
	}

	if p.Retries < 0 || p.Attempts < 0 || p.Backoff < 0 || p.Wait < 0 {
		return errors.New("retries, attempts, backoff and wait cannot be negative")
	}

	if p.Probe <= 0 || p.FirstByte <= 0 || p.Idle <= 0 {
		return errors.New("probe, firstByte and idle have to be positive")
	}

	return nil
}

func (c *Config) checkModel(m *Model) error {
	clean := strings.Trim(m.ID, "/")
	if m.ID == "" || m.ID != clean || strings.ContainsAny(m.ID, " \t\n*!") {
		return errors.New("a model id is a path like folder/name, without spaces, * or !")
	}

	if c.policies[m.Policy] == nil && m.Policy != "" {
		return errors.New("names a policy that does not exist")
	}

	if !slices.Contains(modelKinds, m.Meta.Kind) {
		return fmt.Errorf("does not know the kind %q", m.Meta.Kind)
	}

	if len(m.Targets) == 0 {
		return errors.New("needs at least one target")
	}

	for i, t := range m.Targets {
		isUse, isCredential := t.Use != "", t.Credential != "" && t.Model != ""

		switch {
		case isUse == isCredential:
			return fmt.Errorf("target %d is not filled in: give it a credential and its name for the model, "+
				"or another model", i+1)
		case isUse && c.models[t.Use] == nil:
			return fmt.Errorf("target %d uses model %q, which does not exist", i+1, t.Use)
		case isCredential && c.credentials[t.Credential] == nil:
			return fmt.Errorf("target %d names a credential that does not exist", i+1)
		case t.Weight < 0:
			return fmt.Errorf("target %d cannot have a negative weight", i+1)
		case t.Limit < 0:
			return fmt.Errorf("target %d cannot have a negative concurrency limit", i+1)
		}

		if err := checkTuning(t.Extra, t.Compat); err != nil {
			return fmt.Errorf("target %d: %w", i+1, err)
		}
	}

	return nil
}

// cycle returns a model on a loop, one that reaches itself through its use targets, or "".
func (c *Config) cycle() string {
	const visiting, done = 1, 2
	state := make(map[string]int, len(c.Models))

	var loop func(id string) string
	loop = func(id string) string {
		switch state[id] {
		case visiting:
			return id
		case done:
			return ""
		}

		state[id] = visiting

		for _, t := range c.models[id].Targets {
			if t.Use == "" {
				continue
			}

			if on := loop(t.Use); on != "" {
				return on
			}
		}

		state[id] = done

		return ""
	}

	for _, m := range c.Models {
		if on := loop(m.ID); on != "" {
			return on
		}
	}

	return ""
}

// Pairs splits text into its lines, each cut at sep into a trimmed name and value. Empty ones
// and comments are passed over.
// It reads a credential's headers ("Name: value") and environment ("KEY=value").
func Pairs(text, sep string) ([][2]string, error) {
	var out [][2]string

	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}

		name, value, ok := strings.Cut(line, sep)
		name = strings.TrimSpace(name)
		if !ok || name == "" {
			return nil, fmt.Errorf("%q is not a name%svalue line", line, sep)
		}

		out = append(out, [2]string{name, strings.TrimSpace(value)})
	}

	return out, nil
}

// unproxiedAt is the vendor at an address that forbids signing in through a proxy, or "".
func unproxiedAt(address string) string {
	u, _ := url.Parse(address)
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")

	for _, vendor := range unproxied {
		if host == vendor || strings.HasSuffix(host, "."+vendor) {
			return vendor
		}
	}

	return ""
}
