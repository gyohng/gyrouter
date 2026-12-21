package dialect

import (
	"testing"

	"github.com/gyohng/gyrouter/internal/shallow"
)

func TestWordFiles(t *testing.T) {
	for _, tt := range []struct{ name, body, want string }{
		{
			name: "chat",
			body: `{"messages":[{"role":"user","content":[{"type":"file","file":` +
				`{"file_data":"data:text/csv;base64,YSxi","filename":"t.csv"}}]}],"seed":1}`,
			want: `{"messages":[{"role":"user","content":[{"type":"text","text":"t.csv\n\na,b"}]}],"seed":1}`,
		},
		{
			name: "what a tool answered with, in Responses",
			body: `{"input":[{"type":"function_call_output","call_id":"c","output":[` +
				`{"type":"input_file","file_data":"data:text/csv;base64,YSxi","filename":"t.csv"}]}]}`,
			want: `{"input":[{"type":"function_call_output","call_id":"c","output":[` +
				`{"type":"input_text","text":"t.csv\n\na,b"}]}]}`,
		},
		{
			name: "an Anthropic document, with what was said of it",
			body: `{"messages":[{"role":"user","content":[{"type":"document","title":"t.csv",` +
				`"context":"Sales","citations":{"enabled":true},"cache_control":{"type":"ephemeral"},` +
				`"source":{"type":"base64","media_type":"text/csv","data":"YSxi"}}]}]}`,
			want: `{"messages":[{"role":"user","content":[{"type":"text",` +
				`"cache_control":{"type":"ephemeral"},"text":"Sales\n\nt.csv\n\na,b"}]}]}`,
		},
		{
			name: "a PDF, and input that is only words",
			body: `{"input":"hi","messages":[{"content":[{"type":"file","file":` +
				`{"file_data":"data:application/pdf;base64,JVBERg=="}}]}]}`,
			want: `{"input":"hi","messages":[{"content":[{"type":"file","file":` +
				`{"file_data":"data:application/pdf;base64,JVBERg=="}}]}]}`,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			o, err := shallow.Parse([]byte(tt.body))
			if err != nil {
				t.Fatal(err)
			}

			WordFiles(o)

			if got := string(o.Bytes()); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}
