package config

import (
	"reflect"
	"testing"
)

func TestKindNamed(t *testing.T) {
	for id, want := range map[string]string{
		"text-embedding-3-small": "embedding", "gpt-image-2.5-flare": "image", "dall-e-3": "image",
		"chatgpt-image-latest": "image", "tts-1-hd": "speech",
		"gpt-realtime-whisper": "realtime", "omni-moderation-latest": "moderation",
		"gpt-4o-mini-tts-2025-12-15": "speech", "whisper-1": "transcription",
		"openai/whisper-large-v3": "transcription", "gpt-4o-transcribe-diarize": "transcription",
		"BAAI/bge-m3": "embedding", "intfloat/multilingual-e5-large": "embedding",
		"BAAI/bge-reranker-v2-m3": "rerank", "grok-2-image-1212": "image",
		"models/imagen-4.0-generate-001": "image", "flux-1-schnell": "image",
		"grok-imagine-video": "video", "veo-3.1-generate-preview": "video",
		"gpt-5.4-mini": "", "google/gemini-2.5-flash-image": "", "gpt-audio-1.5": "",
	} {
		if got := KindNamed(id); got != want {
			t.Errorf("%s is for %q, want %q", id, got, want)
		}
	}
}

func TestDescribed(t *testing.T) {
	c := &Config{models: map[string]*Model{
		"small": {Targets: []Target{{Model: "s"}}, Efforts: map[string]string{"high": "high"},
			Meta: Meta{Name: "Small", Context: 100, MaxOutput: 10, Tools: true}},
		"combo": {Targets: []Target{{Use: "small"}}},
	}}
	long := &Model{Targets: []Target{{Use: "combo"}}, Meta: Meta{Name: "Long", Context: 1000}}

	got, efforts := c.Described(long)
	want := Meta{Name: "Long", Context: 1000, MaxOutput: 10, Tools: true}

	if !reflect.DeepEqual(got, want) || efforts["high"] == "" {
		t.Errorf("a combo with a context of its own is %+v with %v", got, efforts)
	}

	long.Efforts = map[string]string{"max": "max"}

	if got, efforts = c.Described(long); !reflect.DeepEqual(got, want) || len(efforts) != 1 || efforts["max"] == "" {
		t.Errorf("a combo with efforts of its own is %+v with %v", got, efforts)
	}
}
