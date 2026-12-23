package config

import "testing"

func TestKindNamed(t *testing.T) {
	for id, want := range map[string]string{
		"text-embedding-3-small": "embedding", "gpt-image-2.5-flare": "image", "dall-e-3": "image",
		"chatgpt-image-latest": "image", "tts-1-hd": "speech",
		"gpt-realtime-whisper": "realtime", "omni-moderation-latest": "moderation",
		"gpt-4o-mini-tts-2025-12-15": "speech", "whisper-1": "transcription",
		"openai/whisper-large-v3": "transcription", "gpt-4o-transcribe-diarize": "transcription",
		"BAAI/bge-m3": "embedding", "intfloat/multilingual-e5-large": "embedding",
		"BAAI/bge-reranker-v2-m3": "", "gpt-5.4-mini": "", "google/gemini-2.5-flash-image": "", "gpt-audio-1.5": "",
	} {
		if got := KindNamed(id); got != want {
			t.Errorf("%s is for %q, want %q", id, got, want)
		}
	}
}
