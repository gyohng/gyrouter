package proxy

import (
	"bytes"
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/dialect"
	"github.com/gyohng/gyrouter/internal/effort"
	"github.com/gyohng/gyrouter/internal/quirk"
	"github.com/gyohng/gyrouter/internal/route"
	"github.com/gyohng/gyrouter/internal/shallow"
	"github.com/gyohng/gyrouter/internal/upstream"
)

// terms are how one target takes a request: what its credential and the target itself are
// set to, and over that what the upstream has taught.
type terms struct {
	to      string // the dialect it is asked in, or the endpoint's kind where there is none
	compat  config.Compat
	efforts map[string]string
	know    quirk.Learned
	optOut  bool // of being trained on
}

func termsOf(l route.Leaf, to string, know quirk.Learned, optOut bool) terms {
	t := terms{to: to, know: know, optOut: optOut, efforts: levels(l)}

	t.compat = l.Credential.Compat.Over(l.Target.Compat).Over(config.Compat{
		Thinking: know.Thinking, MaxTokens: know.MaxTokens, NoDeveloper: know.NoDeveloper,
	})

	// The levels an upstream named are the levels it has; what each is called there, and
	// which is the default, stay as configured.
	if len(know.Levels) > 0 {
		set := t.efforts
		t.efforts = map[string]string{}

		for _, level := range know.Levels {
			t.efforts[level] = cmp.Or(set[level], level)
		}

		if level, ok := set["default"]; ok {
			t.efforts["default"] = level
		}
	}

	return t
}

// levels are the efforts a target takes, level → the word sent for it: its own, else its
// model's, else those its CLI names. An empty list is none, as the web sends it.
func levels(l route.Leaf) map[string]string {
	switch {
	case len(l.Target.Efforts) > 0:
		return l.Target.Efforts
	case len(l.Model.Efforts) > 0:
		return l.Model.Efforts
	}

	named := upstream.Levels(l.Credential)
	if named == nil {
		return nil
	}

	efforts := map[string]string{}
	for _, level := range named {
		efforts[level] = level
	}

	return efforts
}

// fit makes a body the one a target takes: effort at a level it has and in its spelling,
// the output cap under its name and within its limit, nothing it has refused — and over
// all of that the extra JSON, which is the operator's last word. It says so where the effort
// went out at another level than was asked for.
func (t terms) fit(o *shallow.Object, l route.Leaf, in effort.Intent, how effort.Target) string {
	most := t.know.MaxOutput

	how.Format, how.Dialect, how.MaxOutput = t.compat.Thinking, t.to, l.Model.Meta.MaxOutput
	how.Google = isGemini(l)

	if most > 0 && (how.MaxOutput == 0 || most < how.MaxOutput) {
		how.MaxOutput = most
	}

	// The cap first: a thinking budget is fitted under it.
	for _, name := range []string{"max_tokens", "max_completion_tokens", "max_output_tokens"} {
		var n int
		if most > 0 && json.Unmarshal(o.Get(name), &n) == nil && n > most {
			o.SetValue(name, most)
		}
	}

	efforts := t.efforts
	if t.know.FreeTools && isForced(o.Get("tool_choice")) {
		in, efforts = effort.Intent{Level: "none"}, nil // a list without none would round it up
	}

	effort.Apply(o, in, efforts, how)

	if t.to == dialect.Chat {
		switch t.compat.MaxTokens {
		case "max_completion_tokens":
			o.Rename("max_tokens", "max_completion_tokens")
		case "max_tokens":
			o.Rename("max_completion_tokens", "max_tokens")
		}

		if !isKimi(l.Credential.BaseURL) {
			dialect.HoistTools(o)
		}

		if t.compat.NoDeveloper {
			o.Set("messages", asSystem(o.Get("messages")))
		}

		if t.know.SystemFirst {
			o.Set("messages", systemFirst(o.Get("messages")))
		}

		if len(t.know.DropSaid) > 0 {
			o.Set("messages", without(o.Get("messages"), t.know.DropSaid))
		}

		if t.know.Thoughts {
			o.Set("messages", each(o.Get("messages"), dialect.Rethink))
		}

		if t.know.ShortCalls {
			o.Set("messages", each(o.Get("messages"), dialect.ShortCalls))
		}

		if how.Google {
			o.Set("messages", each(o.Get("messages"), dialect.LinkFiles))
		}

		if t.know.Signed {
			dialect.Sign(o)
		}
	}

	for _, name := range t.know.Drop {
		if !quirk.Needs(o, name) { // the request that taught it may have asked for less
			o.Delete(name)
		}
	}

	// Unless told not to, OpenRouter also asks providers that train on what they are sent.
	if t.optOut && strings.Contains(l.Credential.BaseURL, "openrouter.ai") {
		o.Merge([]byte(`{"provider":{"data_collection":"deny"}}`))
	}

	extra(o, l, t.to)

	if t.know.OneSampler && o.Has("temperature") {
		o.Delete("top_p")
	}

	if how.Mute || t.compat.Thinking == "off" {
		return ""
	}

	return in.Moved(efforts)
}

// isForced reports a tool_choice, of any dialect, that leaves a model no answer but a tool call.
func isForced(choice jsontext.Value) bool {
	var how string
	if json.Unmarshal(choice, &how) == nil {
		return how == "required"
	}

	var of struct {
		Type string `json:"type"`
	}
	_ = json.Unmarshal(choice, &of)

	return !slices.Contains([]string{"", "auto", "none", "allowed_tools"}, of.Type)
}

// isGemini tells Gemini, by either of Google's doors, from the other models behind Vertex.
func isGemini(l route.Leaf) bool {
	return strings.Contains(l.Credential.BaseURL, "generativelanguage.googleapis.com") ||
		strings.Contains(l.Credential.BaseURL, "aiplatform.googleapis.com") &&
			strings.HasPrefix(l.Target.Model, "google/")
}

// isKimi tells Kimi's own endpoints, overseas and in China, by the end of the host's name.
func isKimi(base string) bool {
	u, err := url.Parse(base)
	if err != nil {
		return false
	}

	isUnder := func(domain string) bool { return strings.HasSuffix("."+u.Hostname(), "."+domain) }

	return slices.ContainsFunc([]string{"kimi.ai", "kimi.com", "moonshot.ai", "moonshot.cn"}, isUnder)
}

// asSystem gives the developer messages of a chat body the role every endpoint knows.
func asSystem(messages jsontext.Value) jsontext.Value {
	if !bytes.Contains(messages, []byte(`"developer"`)) {
		return messages
	}

	return each(messages, func(m *shallow.Object) bool {
		if m.Text("role") != "developer" {
			return false
		}

		m.SetValue("role", "system")

		return true
	})
}

// systemFirst has the system messages of a chat body, all but one it begins with, say the same as
// the user's, in their place.
func systemFirst(messages jsontext.Value) jsontext.Value {
	isFirst := true

	return each(messages, func(m *shallow.Object) bool {
		was, role := isFirst, m.Text("role")
		isFirst = false

		if was || role != "system" && role != "developer" {
			return false
		}

		m.SetValue("role", "user")

		return true
	})
}

// without removes fields from the messages of a chat body.
func without(messages jsontext.Value, fields []string) jsontext.Value {
	return each(messages, func(m *shallow.Object) bool {
		had := slices.ContainsFunc(fields, m.Has)
		for _, name := range fields {
			m.Delete(name)
		}

		return had
	})
}

// each edits the messages of a chat body, one at a time. One that edit leaves alone, and says
// so, keeps its bytes.
func each(messages jsontext.Value, edit func(m *shallow.Object) bool) jsontext.Value {
	var all []jsontext.Value
	if json.Unmarshal(messages, &all) != nil {
		return messages
	}

	out := []byte{'['}

	for i, m := range all {
		if o, err := shallow.Parse(m); err == nil && edit(o) {
			m = o.Bytes()
		}

		if i > 0 {
			out = append(out, ',')
		}

		out = append(out, m...)
	}

	return append(out, ']')
}

// target names what a lesson is about: a credential, the model it is asked for and the
// dialect it is asked in.
func target(l route.Leaf, to string) string {
	return l.Credential.ID + "/" + l.Target.Model + "/" + to
}

func (s *Server) known(target string) quirk.Learned {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.lessons()[target]
}

// lessons is everything learned, read from the store when first asked. The caller holds mu.
func (s *Server) lessons() map[string]quirk.Learned {
	if s.learned == nil {
		var err error
		if s.learned, err = s.Store.Learned(); err != nil {
			s.Log.Error("what was learned could not be read", "err", err)
			s.learned = map[string]quirk.Learned{}
		}
	}

	return s.learned
}

func (s *Server) learn(target string, know quirk.Learned) {
	know.NoThinking = false // that was for the request in hand

	s.mu.Lock()
	s.lessons()[target] = know
	s.mu.Unlock()

	if err := s.Store.Learn(target, know); err != nil {
		s.Log.Error("what was learned could not be kept", "err", err)
	}

	s.taught()
}

// Learned is what the upstreams have taught so far, by target.
func (s *Server) Learned() map[string]quirk.Learned {
	s.mu.Lock()
	defer s.mu.Unlock()

	return maps.Clone(s.lessons())
}

func (s *Server) taught() {
	if s.Taught != nil {
		s.Taught()
	}
}

// Forget drops what a target has taught: it will be asked plainly again.
func (s *Server) Forget(target string) error {
	s.mu.Lock()
	delete(s.lessons(), target)
	s.mu.Unlock()

	s.taught()

	return s.Store.Forget(target)
}
