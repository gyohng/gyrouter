package config

import (
	"cmp"
	"regexp"
)

// Kind is what a model is for, "" being chat: as it is set, or else as the model it uses has
// it, or as its upstream's id tells.
func (c *Config) Kind(m *Model) string {
	for m.Meta.Kind == "" && m.Targets[0].Use != "" {
		m = c.Model(m.Targets[0].Use)
	}

	return cmp.Or(m.Meta.Kind, KindNamed(m.Targets[0].Model))
}

// Described is what there is to tell of a model: a combo that says nothing of itself but a
// name is described as its first member, under its own name.
func (c *Config) Described(m *Model) (Meta, map[string]string) {
	name := m.Meta.Name
	for m.Meta.isBlank() && len(m.Efforts) == 0 && m.Targets[0].Use != "" {
		m = c.Model(m.Targets[0].Use)
	}

	meta := m.Meta
	meta.Name = name

	return meta, m.Efforts
}

// isBlank reports whether there is nothing here but a name and a kind, which Kind sees to. The
// admin form sends empty lists for what is not filled in.
func (m Meta) isBlank() bool {
	return m.Context == 0 && m.MaxOutput == 0 && !m.Reasoning && !m.Tools &&
		len(m.Input)+len(m.Output)+len(m.Extra) == 0 && m.Price == Price{}
}

// KindNamed is the kind an upstream's id tells, or "". An image in it is not enough: some
// draw in a chat, as Gemini's.
func KindNamed(id string) string {
	for _, k := range named {
		if k.ids.MatchString(id) {
			return k.kind
		}
	}

	return ""
}

var named = []struct {
	kind string
	ids  *regexp.Regexp
}{
	{"realtime", regexp.MustCompile(`(?i)\brealtime\b`)},
	{"moderation", regexp.MustCompile(`(?i)\bmoderation\b`)},
	{"embedding", regexp.MustCompile(`(?i)embed|\b(bge|e5)-(m3|small|base|large)\b`)},
	{"image", regexp.MustCompile(`(?i)\b((chat)?gpt-image|dall-e)\b`)},
	{"speech", regexp.MustCompile(`(?i)\btts\b`)},
	{"transcription", regexp.MustCompile(`(?i)\b(whisper|transcribe)\b`)},
}
