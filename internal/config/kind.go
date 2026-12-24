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
// name is described as its first member, under its own name. A context, an output limit or
// efforts of its own stand: it may have a member for what is too long for the first.
func (c *Config) Described(m *Model) (Meta, map[string]string) {
	own, efforts := m.Meta, m.Efforts

	for m.Meta.isBlank() && m.Targets[0].Use != "" {
		m = c.Model(m.Targets[0].Use)
		own.Context = cmp.Or(own.Context, m.Meta.Context)
		own.MaxOutput = cmp.Or(own.MaxOutput, m.Meta.MaxOutput)

		if len(efforts) == 0 {
			efforts = m.Efforts
		}
	}

	meta := m.Meta
	meta.Name, meta.Context, meta.MaxOutput = own.Name, own.Context, own.MaxOutput

	return meta, efforts
}

// isBlank reports whether there is nothing here but what Kind and Described see to. The admin form
// sends empty lists for what is not filled in.
func (m Meta) isBlank() bool {
	return !m.Reasoning && !m.Tools &&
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
	{"rerank", regexp.MustCompile(`(?i)rerank`)},
	{"video", regexp.MustCompile(`(?i)\b(sora|veo|grok-imagine-video)\b`)},
	{"embedding", regexp.MustCompile(`(?i)embed|\b(bge|e5)-(m3|small|base|large)\b`)},
	{"image", regexp.MustCompile(`(?i)\b((chat)?gpt-image|dall-e|imagen|flux|stable-diffusion|grok-(2|imagine)-image)\b`)},
	{"speech", regexp.MustCompile(`(?i)\btts\b`)},
	{"transcription", regexp.MustCompile(`(?i)\b(whisper|transcribe)\b`)},
}
