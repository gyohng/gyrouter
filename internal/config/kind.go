package config

import (
	"cmp"
	"reflect"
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

// Described is what there is to tell of a model: a combo that says nothing of itself is
// described as its first member, under its own name.
func (c *Config) Described(m *Model) (Meta, map[string]string) {
	own := m
	for reflect.ValueOf(m.Meta).IsZero() && len(m.Efforts) == 0 && m.Targets[0].Use != "" {
		m = c.Model(m.Targets[0].Use)
	}

	meta := m.Meta
	if m != own {
		meta.Name = ""
	}

	return meta, m.Efforts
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
	{"embedding", regexp.MustCompile(`(?i)embed`)},
	{"image", regexp.MustCompile(`(?i)\b((chat)?gpt-image|dall-e)\b`)},
	{"speech", regexp.MustCompile(`(?i)\btts\b`)},
	{"transcription", regexp.MustCompile(`(?i)\b(whisper|transcribe)\b`)},
}
