package dialect

import (
	"cmp"
	"testing"

	"github.com/gyohng/gyrouter/internal/shallow"
)

func TestUnthink(t *testing.T) {
	for _, tt := range []struct {
		name string
		all  bool
		body string
		want string
	}{
		{
			name: "all of it, and nothing beside", all: true,
			body: `{"input":[{"type":"reasoning","encrypted_content":"abc"},` +
				`{"type":"web_search_call","id":"ws"}],"tools":[{"type":"web_search"}]}`,
			want: `{"input":[{"type":"web_search_call","id":"ws"}],"tools":[{"type":"web_search"}]}`,
		},
		{
			name: "messages keep the thinking Claude signed",
			body: `{"messages":[{"role":"user","content":"hi"},` +
				`{"role":"assistant","content":[{"type":"thinking","thinking":"A","signature":"sig"}]},` +
				`{"role":"assistant","content":[{"type":"thinking","thinking":"B","signature":"gy:chat:"},` +
				`{"type":"text","text":"Hello"}]},` +
				`{"role":"assistant","content":[{"type":"thinking","thinking":"C","signature":"gy:chat:"}]}]}`,
			want: `{"messages":[{"role":"user","content":"hi"},` +
				`{"role":"assistant","content":[{"type":"thinking","thinking":"A","signature":"sig"}]},` +
				`{"role":"assistant","content":[{"type":"text","text":"Hello"}]}]}`,
		},
		{
			name: "responses keep OpenAI's own",
			body: `{"input":[{"type":"reasoning","encrypted_content":"abc"},` +
				`{"type":"reasoning","encrypted_content":"gy:messages:sig"},` +
				`{"role":"user","content":"what is \"gy:?"}]}`,
			want: `{"input":[{"type":"reasoning","encrypted_content":"abc"},` +
				`{"role":"user","content":"what is \"gy:?"}]}`,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			o, err := shallow.Parse([]byte(tt.body))
			if err != nil {
				t.Fatal(err)
			}

			if !Unthink(o, tt.all) || string(o.Bytes()) != tt.want {
				t.Errorf("got  %s\nwant %s", o.Bytes(), tt.want)
			}

			if Unthink(o, tt.all) {
				t.Error("found more the second time")
			}
		})
	}
}

func TestHoistTools(t *testing.T) {
	const body = `{"tools":[{"type":"function","function":{"name":"a"}},` +
		`{"type":"function","function":{"name":"b"}}],"messages":[{"role":"user","content":"hi"},` +
		`{"role":"system","tools":[{"type":"function","function":{"name":"a","description":"new"}}]},` +
		`{"role":"system","content":"More.","tools":[{"type":"function","function":{"name":"c"}}]}]}`

	o, _ := shallow.Parse([]byte(body))
	HoistTools(o)

	const want = `{"tools":[{"type":"function","function":{"name":"b"}},` +
		`{"type":"function","function":{"name":"a","description":"new"}},` +
		`{"type":"function","function":{"name":"c"}}],"messages":[{"role":"user","content":"hi"},` +
		`{"role":"system","content":"More."}]}`
	if got := string(o.Bytes()); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}

	r, err := For(Chat).Parse([]byte(body))
	if err != nil || len(r.Tools) != 3 || len(r.Messages) != 2 {
		t.Errorf("read as %+v, %v", r, err)
	}
}

func TestRethink(t *testing.T) {
	for _, tt := range []struct{ message, want string }{
		{`{"role":"assistant","content":"Hi"}`,
			`{"role":"assistant","content":"Hi","reasoning_content":" "}`},
		{`{"role":"assistant","content":null,"reasoning":"Hm."}`,
			`{"role":"assistant","content":null,"reasoning":"Hm.","reasoning_content":"Hm."}`},
		{`{"role":"assistant","reasoning_content":"Hm."}`, ""},
		{`{"role":"user","content":"Hi"}`, ""},
	} {
		o, _ := shallow.Parse([]byte(tt.message))

		changed := Rethink(o)
		if got := string(o.Bytes()); changed != (tt.want != "") || got != cmp.Or(tt.want, tt.message) {
			t.Errorf("changed %v: %s", changed, got)
		}
	}
}

func TestLinkFiles(t *testing.T) {
	const words = `{"type":"text","text":"Sum it up."}`

	for _, tt := range []struct{ name, content, want string }{
		{"a pdf", `[{"type":"file","file":{"file_data":"data:application/pdf;base64,JVBERi0=",` +
			`"filename":"a.pdf"}},` + words + `]`,
			`[{"type":"image_url","image_url":{"url":"data:application/pdf;base64,JVBERi0="}},` +
				words + `]`},
		{"an upload", `[{"type":"file","file":{"file_id":"file_1"}}]`, ""},
		{"only words", `[` + words + `]`, ""},
		{"a string", `"hi"`, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			o, _ := shallow.Parse([]byte(`{"role":"user","content":` + tt.content + `}`))

			linked := LinkFiles(o)
			if got := string(o.Get("content")); linked != (tt.want != "") ||
				got != cmp.Or(tt.want, tt.content) {
				t.Errorf("linked %v: %s", linked, got)
			}
		})
	}
}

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
