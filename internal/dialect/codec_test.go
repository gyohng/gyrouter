package dialect

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
)

var update = flag.Bool("update", false, "rewrite the golden files from what the code does now")

var dialects = []string{Chat, Responses, Messages}

// steady gives answers ids and a time that are the same on every run.
func steady(t *testing.T) {
	id, clock := newID, now
	t.Cleanup(func() { newID, now = id, clock })

	n := 0
	newID = func(prefix string) string {
		n++
		return fmt.Sprintf("%s%02d", prefix, n)
	}
	now = func() time.Time { return time.Unix(1797536000, 0) }
}

// golden compares got with a file under testdata, or writes the file under -update.
func golden(t *testing.T, name string, got []byte) {
	t.Helper()

	path := "testdata/" + name
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}

		return
	}

	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(got, want) {
		t.Errorf("%s differs:\n got %s\nwant %s", name, got, want)
	}
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()

	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}

	return data
}

// indented is JSON laid out for reading, its keys in the order they were written.
func indented(t *testing.T, data []byte) []byte {
	t.Helper()

	v := jsontext.Value(bytes.Clone(data))
	if err := v.Indent(); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, data)
	}

	return append(v, '\n')
}

// TestRender parses a client's request in each dialect and renders it for an upstream of
// each dialect.
func TestRender(t *testing.T) {
	for _, from := range dialects {
		for _, to := range dialects {
			t.Run(from+" to "+to, func(t *testing.T) {
				r, err := For(from).Parse(fixture(t, "request."+from+".json"))
				if err != nil {
					t.Fatal(err)
				}

				// Chat and responses carry audio, messages does not; responses takes no
				// stop sequences. The rest of the request is rendered without them.
				if to == Messages {
					for i := range r.Messages {
						r.Messages[i].Blocks = withoutAudio(r.Messages[i].Blocks)
					}
				}

				if to == Responses {
					r.Stop = nil
				}

				out, err := For(to).Render(r, Options{Model: "upstream-model", MaxOutput: 8192})
				if err != nil {
					t.Fatal(err)
				}

				golden(t, "request."+from+".to."+to+".json", indented(t, out))
			})
		}
	}
}

func withoutAudio(blocks []Block) []Block {
	var kept []Block
	for _, b := range blocks {
		if b.Kind != "audio" {
			kept = append(kept, b)
		}
	}

	return kept
}

func TestRenderOptions(t *testing.T) {
	r, err := For(Messages).Parse(fixture(t, "request.messages.json"))
	if err != nil {
		t.Fatal(err)
	}

	out, err := For(Chat).Render(r, Options{Model: "upstream-model", Session: "session-42", Compat: config.Compat{
		MaxTokens: "max_completion_tokens", NoStreamUsage: true, ReplayReasoning: true, CacheControl: true,
		PromptCacheKey: true,
	}})
	if err != nil {
		t.Fatal(err)
	}

	golden(t, "request.messages.to.chat.options.json", indented(t, out))
}

func TestRenderRefuses(t *testing.T) {
	tests := []struct {
		name, from, to, body, want string
	}{
		{"audio into messages", Chat, Messages,
			`{"messages":[{"role":"user","content":[{"type":"input_audio","input_audio":{"data":"UklGRg==","format":"wav"}}]}]}`,
			"messages cannot carry audio"},
		{"video into responses", Chat, Responses,
			`{"messages":[{"role":"user","content":[{"type":"video_url","video_url":{"url":"https://example.com/a.mp4"}}]}]}`,
			"responses cannot carry video"},
		{"several answers", Chat, Messages, `{"n":2,"messages":[{"role":"user","content":"hi"}]}`,
			errSeveral.Error()},
		{"stop sequences into responses", Chat, Responses,
			`{"stop":["END"],"messages":[{"role":"user","content":"hi"}]}`,
			"the Responses API takes no stop sequences"},
		{"an OpenAI upload into messages", Chat, Messages,
			`{"messages":[{"role":"user","content":[{"type":"file","file":{"file_id":"file-1"}}]}]}`,
			"a file uploaded to OpenAI by its file_id opens only there"},
		{"an Anthropic upload into chat", Messages, Chat,
			`{"messages":[{"role":"user","content":[` +
				`{"type":"document","source":{"type":"file","file_id":"file_a"}}]}]}`,
			"a file uploaded to Anthropic by its file_id opens only there"},
		{"an uploaded image into chat", Responses, Chat,
			`{"input":[{"role":"user","content":[{"type":"input_image","file_id":"file-1"}]}]}`,
			"chat takes an image as a link or as data, not by its file_id"},
		{"a linked file into chat", Responses, Chat,
			`{"input":[{"role":"user","content":[` +
				`{"type":"input_file","file_url":"https://a.b/c.pdf"}]}]}`,
			"chat takes a file as data or by its file_id, not as a link"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := For(tt.from).Parse([]byte(tt.body))
			if err != nil {
				t.Fatal(err)
			}

			if _, err := For(tt.to).Render(r, Options{}); err == nil || err.Error() != tt.want {
				t.Errorf("got %v, want %s", err, tt.want)
			}
		})
	}
}

func TestParseRefuses(t *testing.T) {
	tests := []struct {
		name, dialect, body string
	}{
		{"not an object", Chat, `[]`},
		{"no messages", Chat, `{"model":"m"}`},
		{"an answer in audio", Chat, `{"modalities":["text","audio"],"messages":[]}`},
		{"a spoken answer", Chat, `{"messages":[{"role":"assistant","audio":{"id":"audio_1"}}]}`},
		{"no messages", Messages, `{"model":"m","messages":"hi"}`},
		{"a stored conversation", Responses, `{"previous_response_id":"resp_1","input":"and then?"}`},
		{"a conversation it names", Responses, `{"conversation":"conv_1","input":"and then?"}`},
		{"a stored item", Responses, `{"input":[{"type":"item_reference","id":"rs_1"}]}`},
		{"a stored thread", Messages, `{"messages":[{"role":"user","content":"and then?"}],` +
			`"thread":{"type":"continue","previous_message_id":"msg_1"}}`},
		{"a compacted past", Responses, `{"input":[{"type":"compaction","encrypted_content":"x"}]}`},
		{"a past to compact", Responses, `{"input":[{"type":"compaction_trigger"}]}`},
	}

	for _, tt := range tests {
		t.Run(tt.dialect+" "+tt.name, func(t *testing.T) {
			if _, err := For(tt.dialect).Parse([]byte(tt.body)); err == nil {
				t.Error("parsed")
			}
		})
	}
}

func TestAllowedTools(t *testing.T) {
	const (
		hi   = `"messages":[{"role":"user","content":"hi"}],`
		chat = `{` + hi + `"tools":[{"type":"function","function":{"name":"read"}},` +
			`{"type":"function","function":{"name":"write"}}],"tool_choice":{"type":"allowed_tools",` +
			`"allowed_tools":{"mode":"required","tools":[%s]}}}`
		responses = `{"input":"hi","tools":[{"type":"function","name":"read"},` +
			`{"type":"function","name":"write"}],` +
			`"tool_choice":{"type":"allowed_tools","mode":"required","tools":[%s]}}`
	)

	for _, tt := range []struct{ name, dialect, body, allowed, want string }{
		{"one", Chat, chat, `{"type":"function","function":{"name":"read"}}`, "required [read]"},
		{"one", Responses, responses, `{"type":"function","name":"read"}`, "required [read]"},
		{"only one of OpenAI's own", Responses, responses, `{"type":"image_generation"}`, " []"},
	} {
		t.Run(tt.dialect+" "+tt.name, func(t *testing.T) {
			r, err := For(tt.dialect).Parse(fmt.Appendf(nil, tt.body, tt.allowed))
			if err != nil {
				t.Fatal(err)
			}

			names := []string{}
			for _, tool := range r.Tools {
				names = append(names, tool.Name)
			}

			if got := fmt.Sprint(r.Choice.Mode, " ", names); got != tt.want {
				t.Errorf("may call %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSearchResult(t *testing.T) {
	r, err := For(Messages).Parse([]byte(`{"messages":[{"role":"user","content":[` +
		`{"type":"search_result","source":"https://example.com/a","title":"Tea",` +
		`"content":[{"type":"text","text":"Steep it."}],"citations":{"enabled":true}},` +
		`{"type":"text","text":"How long?"}]}]}`))
	if err != nil {
		t.Fatal(err)
	}

	sent, err := For(Chat).Render(r, Options{Model: "m"})
	want := `Tea\nhttps://example.com/a\n\nSteep it.`

	if err != nil || !strings.Contains(string(sent), want) || !strings.Contains(string(sent), "How long?") {
		t.Errorf("sent %s %v", sent, err)
	}
}

// What a tool returned is said to be of that call, where chat has it apart, or knows no such block.
func TestResultsToChat(t *testing.T) {
	const picture = `{"type":"image","source":{"type":"base64","media_type":"image/png","data":"aGk="}}`

	r, err := For(Messages).Parse([]byte(`{"messages":[{"role":"user","content":"look"},` +
		`{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"see","input":{}},` +
		`{"type":"tool_use","id":"t2","name":"see","input":{}},{"type":"tool_use","id":"t3","name":"find","input":{}}]},` +
		`{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":[` + picture + `]},` +
		`{"type":"tool_result","tool_use_id":"t2","content":[` + picture + `]},{"type":"tool_result",` +
		`"tool_use_id":"t3","content":[{"type":"tool_reference","tool_name":"mcp__a__b"}]}]}]}`))
	if err != nil {
		t.Fatal(err)
	}

	sent, err := For(Chat).Render(r, Options{Model: "m"})
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{
		`"content":"What it returned follows, marked t1."`,
		`{"type":"text","text":"Returned by the tool call t2:"},{"type":"image_url"`,
		`"content":"The tool mcp__a__b is ready to be called."`,
	} {
		if !strings.Contains(string(sent), want) {
			t.Errorf("sent %s\nwithout %s", sent, want)
		}
	}
}

// A call comes back by the name the client gave its tool, and by an id no other call has.
func TestMend(t *testing.T) {
	name := "mcp__plugin_company-workflows_atlassian-cloud__getConfluencePageDescendants"

	r, err := For(Messages).Parse([]byte(`{"tools":[{"name":"` + name + `","input_schema":{}}],` +
		`"tool_choice":{"type":"tool","name":"` + name + `"},"messages":[{"role":"user","content":"go"},` +
		`{"role":"assistant","content":[{"type":"tool_use","id":"` + plainID("functions.Bash:0") + `","name":"` +
		name + `","input":{}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}

	sent, err := For(Chat).Render(r, Options{Model: "m"})
	if short := shortName(name); err != nil || len(short) != 64 ||
		strings.Contains(string(sent), name) || strings.Count(string(sent), short) != 3 {
		t.Errorf("sent %s %v", sent, err)
	}

	again, other := &Call{ID: "functions.Bash:0", Name: shortName(name)}, &Call{ID: "functions.Bash:1", Name: "x"}
	r.Mend(again)
	r.Mend(other)

	if again.Name != name || again.ID == "functions.Bash:0" ||
		other.ID != "functions.Bash:1" || other.Name != "x" {
		t.Errorf("mended to %+v and %+v", again, other)
	}
}

// Mistral's models that reason answer in parts, and in text once a stream is past them.
func TestMistralParts(t *testing.T) {
	const (
		parts = `[{"type":"thinking","thinking":[{"type":"text","text":"Hm."}]},` +
			`{"type":"text","text":"391"}]`
		want = "[{thinking Hm.} {text 391}]"
	)

	type said struct{ kind, text string }

	gather := func(events []Event) string {
		var all []said
		for _, e := range events {
			if e.Text != "" {
				all = append(all, said{e.Kind, e.Text})
			}
		}

		return fmt.Sprint(all)
	}

	whole, err := For(Chat).Decode([]byte(`{"choices":[{"message":{"content":` + parts + `}}]}`))
	if err != nil {
		t.Fatal(err)
	}

	if got := gather(whole); got != want {
		t.Errorf("whole: %s", got)
	}

	rd := For(Chat).Reader()
	streamed := rd.Read(Frame{Data: []byte(`{"choices":[{"delta":{"content":` + parts + `}}]}`)})
	streamed = append(streamed, rd.Read(Frame{Data: []byte(`{"choices":[{"delta":{"content":"."}}]}`)})...)

	if got := gather(streamed); got != "[{thinking Hm.} {text 391} {text .}]" {
		t.Errorf("streamed: %s", got)
	}
}

// TestNamespaces checks that the tools Codex groups by MCP server go elsewhere under names of
// their own, and that calls of them come back as it declared them.
func TestNamespaces(t *testing.T) {
	r, err := For(Responses).Parse([]byte(`{"tools":[{"type":"namespace","name":"mcp__git__",` +
		`"tools":[{"type":"function","name":"log"}]},{"type":"namespace","name":"crm","tools":[` +
		`{"type":"function","name":"log"}]},{"type":"tool_search"}],"input":[` +
		`{"role":"user","content":"hi"},{"type":"function_call","call_id":"c1","namespace":"crm",` +
		`"name":"log","arguments":"{}"},{"type":"function_call_output","call_id":"c1","output":"ok"},` +
		`{"type":"tool_search_call","call_id":"c2","execution":"client","arguments":{"goal":"eta"}},` +
		`{"type":"tool_search_output","call_id":"c2","tools":[{"type":"function","name":"eta"}]}]}`))
	if err != nil {
		t.Fatal(err)
	}

	sent, err := For(Chat).Render(r, Options{Model: "m"})
	if err != nil {
		t.Fatal(err)
	}

	var body struct {
		Messages []chatMessage `json:"messages"`
		Tools    []chatTool    `json:"tools"`
	}
	if err := json.Unmarshal(sent, &body); err != nil {
		t.Fatal(err)
	}

	var names []string
	for _, tool := range body.Tools {
		names = append(names, tool.Function.Name)
	}

	if got := fmt.Sprint(names); got != "[mcp__git__log crm__log eta]" {
		t.Errorf("tools are %s", got)
	}

	if got := body.Messages[1].ToolCalls[0].Function.Name; got != "crm__log" {
		t.Errorf("the earlier call is of %s", got)
	}

	answer := string(For(Responses).Encode(r, []Event{
		{Kind: "call", Call: &Call{ID: "c3", Name: "mcp__git__log"}}, {Kind: "stop", Stop: "tool"},
	}))
	if !strings.Contains(answer, `"name":"log","namespace":"mcp__git__"`) {
		t.Errorf("the call comes back as %s", answer)
	}

	if name := spaced(strings.Repeat("long", 20), "a.b"); len(name) != 64 {
		t.Errorf("a long name is %s", name)
	}
}

// TestToolChanges checks that tools Anthropic's messages offer and withdraw on the way go
// elsewhere as the list that stands at the end.
func TestToolChanges(t *testing.T) {
	r, err := For(Messages).Parse([]byte(`{"max_tokens":9,"tools":[` +
		`{"name":"kept","input_schema":{}},{"name":"gone","input_schema":{}},{"name":"back","input_schema":{}}],"messages":[` +
		`{"role":"user","content":"hi"},{"role":"system","content":[` +
		`{"type":"tool_removal","tool":{"type":"tool_reference","name":"gone"}},` +
		`{"type":"tool_removal","tool":{"type":"tool_reference","name":"back"}},` +
		`{"type":"tool_addition","tool":{"type":"tool_definition","definition":` +
		`{"name":"new","description":"first","input_schema":{}}}}]},` +
		`{"role":"assistant","content":"ok"},{"role":"user","content":"go on"},{"role":"system",` +
		`"content":[{"type":"text","text":"Tools changed."},` +
		`{"type":"tool_addition","tool":{"type":"tool_reference","name":"back"}},` +
		`{"type":"tool_addition","tool":{"type":"tool_definition","definition":` +
		`{"name":"new","description":"second","input_schema":{}}}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}

	var tools []string
	for _, tool := range r.Tools {
		tools = append(tools, tool.Name+tool.Description)
	}

	if got := fmt.Sprint(tools); got != "[kept back newsecond]" {
		t.Errorf("tools are %s", got)
	}

	if len(r.Messages) != 4 || len(r.Notes) != 0 {
		t.Errorf("messages %+v, notes %v", r.Messages, r.Notes)
	}
}

// TestPassingMessages checks that a system message of Anthropic's that holds for one turn is
// gone after it, and that one changing the effort does.
func TestPassingMessages(t *testing.T) {
	parse := func(thinking string) *Request {
		r, err := For(Messages).Parse([]byte(`{"max_tokens":9,` + thinking +
			`"output_config":{"effort":"low"},"messages":[{"role":"user","content":"hi"},` +
			`{"role":"system","clear_at":"next_user_message","content":"old"},` +
			`{"role":"assistant","content":"ok"},` +
			`{"role":"system","content":[],"output_config":{"effort":"high"}},` +
			`{"role":"user","content":"go on"},` +
			`{"role":"system","clear_at":"next_user_message","content":"new"}]}`))
		if err != nil {
			t.Fatal(err)
		}

		return r
	}

	r := parse("")

	var said []string
	for _, m := range r.Messages {
		said = append(said, m.Blocks[0].Text)
	}

	if got := fmt.Sprint(said); got != "[hi ok go on new]" || r.Effort.Level != "high" {
		t.Errorf("messages %s at %+v", got, r.Effort)
	}

	if r := parse(`"thinking":{"type":"disabled"},`); r.Effort.Level != "none" {
		t.Errorf("thinking turned off is at %+v", r.Effort)
	}
}

func TestImageDetail(t *testing.T) {
	const (
		chat = `{"messages":[{"role":"user","content":[{"type":"image_url",` +
			`"image_url":{"url":"https://example.com/a.png","detail":"original"}}]}]}`
		responses = `{"input":[{"role":"user","content":[{"type":"input_image",` +
			`"image_url":"https://example.com/a.png","detail":"original"}]}]}`
	)

	for from, body := range map[string]string{Chat: chat, Responses: responses} {
		r, err := For(from).Parse([]byte(body))
		if err != nil {
			t.Fatal(err)
		}

		for _, to := range []string{Chat, Responses} {
			sent, err := For(to).Render(r, Options{Model: "m"})
			if err != nil || !strings.Contains(string(sent), `"detail":"original"`) {
				t.Errorf("%s to %s: sent %s %v", from, to, sent, err)
			}
		}
	}
}

func TestBareImageLink(t *testing.T) {
	r, err := For(Chat).Parse([]byte(`{"messages":[{"role":"user","content":[` +
		`{"type":"text","text":"What is it?"},` +
		`{"type":"image_url","image_url":"data:image/png;base64,aGk="}]}]}`))
	if err != nil {
		t.Fatal(err)
	}

	sent, err := For(Messages).Render(r, Options{Model: "m"})
	if err != nil || !strings.Contains(string(sent), "What is it?") ||
		!strings.Contains(string(sent), `"media_type":"image/png","data":"aGk="`) {
		t.Errorf("sent %s %v", sent, err)
	}
}

func TestSpeakers(t *testing.T) {
	r, err := For(Chat).Parse([]byte(`{"messages":[{"role":"user","name":"Ada","content":"Tea?"},` +
		`{"role":"assistant","name":"host","content":"Who else?"},` +
		`{"role":"user","name":"Bob","content":"Me."}]}`))
	if err != nil {
		t.Fatal(err)
	}

	for to, want := range map[string][]string{
		Chat:      {`"name":"Ada","content":"Tea?"`, `"name":"host"`, `"name":"Bob","content":"Me."`},
		Messages:  {`"text":"Ada: Tea?"`, `"text":"Who else?"`, `"text":"Bob: Me."`},
		Responses: {`"text":"Ada: Tea?"`, `"text":"Who else?"`, `"text":"Bob: Me."`},
	} {
		sent, err := For(to).Render(r, Options{Model: "m"})
		if err != nil {
			t.Fatal(err)
		}

		for _, w := range want {
			if !strings.Contains(string(sent), w) {
				t.Errorf("%s has no %s: %s", to, w, sent)
			}
		}
	}
}

func TestCompacted(t *testing.T) {
	r, err := For(Messages).Parse([]byte(`{"messages":[{"role":"assistant","content":[` +
		`{"type":"compaction","content":"A recipe app.","signature":"x"}]},` +
		`{"role":"user","content":"Go on"}]}`))
	if err != nil {
		t.Fatal(err)
	}

	if b := r.Messages[0].Blocks; len(b) != 1 || b[0].Kind != "text" || b[0].Text != "A recipe app." {
		t.Errorf("the summary became %+v", b)
	}
}

func TestFormatChanges(t *testing.T) {
	const schema = `{"type":"json_schema","name":"%s","schema":{"type":"object"}}`

	first, second := fmt.Sprintf(schema, "first"), fmt.Sprintf(schema, "second")

	for _, tt := range []struct{ name, update, want string }{
		{"another schema", `"text":{"format":` + second + `}`, "second"},
		{"back to text", `"text":{"format":{"type":"text"}}`, ""},
		{"only the effort", `"reasoning":{"effort":"low"}`, "first"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r, err := For(Responses).Parse([]byte(`{"text":{"verbosity":"low","format":` + first +
				`},"input":[` +
				`{"type":"configuration_update",` + tt.update + `},{"role":"user","content":"hi"}]}`))
			if err != nil {
				t.Fatal(err)
			}

			var got string
			if r.Format != nil {
				got = r.Format.Name
			}

			if got != tt.want {
				t.Errorf("the format is %q, want %q", got, tt.want)
			}

			// Written anew for the same API, the client's own fields go back over it.
			out, err := For(Responses).Render(r, Options{Model: "m"})
			if err != nil {
				t.Fatal(err)
			}

			var sent responsesBody
			if err := json.Unmarshal(out, &sent); err != nil {
				t.Fatal(err)
			}

			if got := sent.Text.Format.Name; got != tt.want {
				t.Errorf("the format sent is %q, want %q", got, tt.want)
			}

			if !strings.Contains(string(out), `"verbosity":"low"`) {
				t.Errorf("the verbosity is lost: %s", out)
			}
		})
	}
}

func TestChatCustomTool(t *testing.T) {
	r, err := For(Chat).Parse([]byte(`{"model":"m","messages":[{"role":"user","content":"patch"},` +
		`{"role":"assistant","tool_calls":[{"id":"c1","type":"custom",` +
		`"custom":{"name":"apply_patch","input":"*** a"}}]},` +
		`{"role":"tool","tool_call_id":"c1","content":"done"}],` +
		`"tools":[{"type":"custom","custom":{"name":"apply_patch","format":{"type":"grammar",` +
		`"grammar":{"syntax":"lark","definition":"start: /.+/"}}}}],` +
		`"tool_choice":{"type":"custom","custom":{"name":"apply_patch"}}}`))
	if err != nil {
		t.Fatal(err)
	}

	if len(r.Tools) != 1 || !r.Tools[0].Custom || r.Choice.Name != "apply_patch" ||
		!strings.Contains(r.Tools[0].Description, "lark grammar:\nstart: /.+/") ||
		string(r.Messages[1].Blocks[0].Call.Args) != `{"input":"*** a"}` {
		t.Errorf("read %+v, choice %+v, call %s", r.Tools, r.Choice,
			r.Messages[1].Blocks[0].Call.Args)
	}

	events := []Event{{Kind: "call", Index: 0, Call: &Call{ID: "c2", Name: "apply_patch"}},
		{Kind: "args", Index: 0, Text: `{"input":"*** `}, {Kind: "args", Index: 0, Text: `b"}`},
		{Kind: "stop", Stop: "tool"}}

	const want = `"custom":{"name":"apply_patch","input":"*** b"}`

	if whole := string(For(Chat).Encode(r, events)); !strings.Contains(whole, want) {
		t.Errorf("whole: %s", whole)
	}

	w := For(Chat).Writer(r)

	var streamed []byte
	for _, e := range events {
		streamed = append(streamed, w.Write(e)...)
	}

	got := string(streamed)
	if !strings.Contains(got, want) || strings.Contains(got, `"function"`) {
		t.Errorf("streamed: %s", got)
	}
}

// Tools only the vendor runs are left out, and a choice among none with them.
func TestChoiceOfNoTools(t *testing.T) {
	r, err := For(Responses).Parse([]byte(`{"input":"hi","tools":[{"type":"web_search"}],` +
		`"tool_choice":"auto","parallel_tool_calls":true}`))
	if err != nil {
		t.Fatal(err)
	}

	for _, dialect := range dialects {
		body, _ := For(dialect).Render(r, Options{Model: "m"})
		if strings.Contains(string(body), "tool") {
			t.Errorf("%s: %s", dialect, body)
		}
	}
}

func TestNoneInTurn(t *testing.T) {
	r, err := For(Chat).Parse([]byte(`{"messages":[{"role":"user","content":"hi"}],` +
		`"tools":[{"type":"function","function":{"name":"f"}}],"tool_choice":"none",` +
		`"parallel_tool_calls":false}`))
	if err != nil {
		t.Fatal(err)
	}

	body, _ := For(Messages).Render(r, Options{Model: "m"})
	if !strings.Contains(string(body), `"tool_choice":{"type":"none"}`) {
		t.Errorf("%s", body)
	}
}

func TestMarkedResult(t *testing.T) {
	r, err := For(Messages).Parse([]byte(`{"max_tokens":9,"messages":[{"role":"user","content":"hi"},` +
		`{"role":"assistant","content":[{"type":"tool_use","id":"c","name":"f","input":{}}]},` +
		`{"role":"user","content":[{"type":"tool_result","tool_use_id":"c","content":"ok",` +
		`"cache_control":{"type":"ephemeral"}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}

	for marks, want := range map[bool]string{
		true:  `"content":[{"type":"text","text":"ok","cache_control":{"type":"ephemeral"}}]`,
		false: `"content":"ok"`,
	} {
		o := Options{Model: "m", Compat: config.Compat{CacheControl: marks}}
		if body, _ := For(Chat).Render(r, o); !strings.Contains(string(body), want) {
			t.Errorf("with marks %v: %s", marks, body)
		}
	}
}

// Pi marks its last tool for caching.
func TestMarkedTool(t *testing.T) {
	const mark = `"cache_control":{"type":"ephemeral"}`

	r, err := For(Chat).Parse([]byte(`{"messages":[{"role":"user","content":"hi"}],` +
		`"tools":[{"type":"function","function":{"name":"f"},` + mark + `}]}`))
	if err != nil {
		t.Fatal(err)
	}

	for _, to := range []string{Chat, Messages} {
		o := Options{Model: "m", Compat: config.Compat{CacheControl: true}}
		if body, _ := For(to).Render(r, o); strings.Count(string(body), mark) != 1 {
			t.Errorf("to %s: %s", to, body)
		}
	}
}

// It marks its last tool result too, on the part inside, and says how long to keep the cache.
func TestCacheAsPiAsks(t *testing.T) {
	r, err := For(Chat).Parse([]byte(`{"prompt_cache_retention":"24h","messages":[` +
		`{"role":"user","content":"hi"},{"role":"assistant","tool_calls":[` +
		`{"id":"c","type":"function","function":{"name":"f","arguments":"{}"}}]},` +
		`{"role":"tool","tool_call_id":"c","content":[` +
		`{"type":"text","text":"ok","cache_control":{"type":"ephemeral"}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}

	for to, want := range map[string]string{
		Messages:  `"content":"ok","cache_control":{"type":"ephemeral"}`,
		Responses: `"prompt_cache_retention":"24h"`,
	} {
		body, _ := For(to).Render(r, Options{Model: "m"})
		if !strings.Contains(string(body), want) {
			t.Errorf("to %s: %s", to, body)
		}
	}
}

// Azure may state the encrypted content of its reasoning only in the event that ends a stream.
// A client hands it back last, and it has to go upstream first.
func TestLateProof(t *testing.T) {
	rd := For(Responses).Reader()

	var got []Event
	for _, data := range []string{
		`{"type":"response.output_item.done","output_index":0,` +
			`"item":{"type":"reasoning","id":"rs_1"}}`,
		`{"type":"response.output_item.added","output_index":1,` +
			`"item":{"type":"function_call","call_id":"c","name":"f"}}`,
		`{"type":"response.completed","response":{"output":[` +
			`{"type":"reasoning","id":"rs_1","encrypted_content":"xyz"},` +
			`{"type":"function_call","call_id":"c","name":"f","arguments":"{}"}]}}`,
	} {
		got = append(got, rd.Read(Frame{Data: []byte(data)})...)
	}

	if len(got) != 3 || got[1].Kind != "signature" || got[1].Text != "rs_1:xyz" ||
		got[2].Kind != "stop" {
		t.Fatalf("read %+v", got)
	}

	items, err := responsesItems(Message{Role: "assistant", Blocks: []Block{
		{Kind: "call", Call: &Call{ID: "c", Name: "f"}},
		{Kind: "thinking", Signature: got[1].Text, Origin: Responses},
	}})
	if err != nil || len(items) != 2 || items[0].Type != "reasoning" ||
		items[1].Type != "function_call" {
		t.Errorf("sent back as %+v, %v", items, err)
	}
}

// A vendor names the thinking of a Chat answer as it likes.
func TestThoughtUnderAnyName(t *testing.T) {
	for _, name := range []string{"reasoning_content", "reasoning", "reasoning_text"} {
		said := `{"role":"assistant","` + name + `":"Hm."}`

		got := For(Chat).Reader().Read(Frame{Data: []byte(`{"choices":[{"delta":` + said + `}]}`)})
		if len(got) != 2 || got[1].Kind != "thinking" || got[1].Text != "Hm." {
			t.Errorf("streamed %s read as %+v", name, got)
		}

		r, err := For(Chat).Parse([]byte(`{"messages":[` + said + `]}`))
		if err != nil {
			t.Fatal(err)
		}

		if b := r.Messages[0].Blocks; len(b) != 1 || b[0].Kind != "thinking" || b[0].Text != "Hm." {
			t.Errorf("%s in a message read as %+v", name, b)
		}
	}
}

// OpenRouter may give thinking in its details alone, or in both places.
func TestThoughtInDetails(t *testing.T) {
	const (
		text    = `"reasoning_details":[{"type":"reasoning.text","text":"Hm.","signature":null}]`
		summary = `"reasoning_details":[{"type":"reasoning.summary","summary":"Hm."}]`
		signed  = `"reasoning_details":[{"type":"reasoning.text","text":"Hm.","signature":"s"}]`
	)

	for _, deltas := range [][]string{
		{text}, {summary}, {signed}, {`"reasoning":"Hm.",` + text}, {`"reasoning":"Hm."`, signed},
	} {
		rd := For(Chat).Reader()

		var thought string
		for _, delta := range deltas {
			for _, e := range rd.Read(Frame{Data: []byte(`{"choices":[{"delta":{` + delta + `}}]}`)}) {
				if e.Kind == "thinking" {
					thought += e.Text
				}
			}
		}

		if thought != "Hm." {
			t.Errorf("%s read as %q", deltas, thought)
		}
	}
}

// vLLM gives an open model's thinking as the content of a reasoning item, its summary empty.
func TestThoughtWithoutSummary(t *testing.T) {
	got, err := For(Responses).Decode([]byte(`{"id":"r","status":"completed","output":[` +
		`{"type":"reasoning","id":"rs_1","summary":[],` +
		`"content":[{"type":"reasoning_text","text":"Hm."}]}]}`))

	if err != nil || len(got) < 2 || got[1].Kind != "thinking" || got[1].Text != "Hm." {
		t.Errorf("read as %+v, %v", got, err)
	}
}

// DeepSeek wants its thinking back, and a messages client may keep only what is signed.
func TestUnsignedThoughtReturns(t *testing.T) {
	events := []Event{{Kind: "thinking", Text: "Hm."}, {Kind: "text", Text: "Hello"}}

	w := For(Messages).Writer(&Request{})

	var stream []byte
	for _, e := range events {
		stream = append(stream, w.Write(e)...)
	}

	whole := For(Messages).Encode(&Request{}, events)
	for _, got := range [][]byte{stream, whole} {
		if !strings.Contains(string(got), `"signature":"gy:chat:"`) {
			t.Errorf("thinking goes out unsigned: %s", got)
		}
	}

	r, err := For(Messages).Parse([]byte(`{"max_tokens":9,"messages":[{"role":"user","content":"hi"},` +
		string(whole) + `,{"role":"user","content":"and?"}]}`))
	if err != nil {
		t.Fatal(err)
	}

	back, err := For(Chat).Render(r, Options{Compat: config.Compat{ReplayReasoning: true}})
	if err != nil || !strings.Contains(string(back), `"reasoning_content":"Hm."`) {
		t.Errorf("sent back as %s, %v", back, err)
	}

	back, err = For(Messages).Render(r, Options{})
	if err != nil || strings.Contains(string(back), "Hm.") {
		t.Errorf("another vendor's thinking went to Anthropic: %s, %v", back, err)
	}
}

// An image sent without a caption may come with an empty one.
func TestEmptyCaption(t *testing.T) {
	r, err := For(Messages).Parse([]byte(`{"max_tokens":9,"messages":[{"role":"user","content":[` +
		`{"type":"text","text":""},` +
		`{"type":"image","source":{"type":"url","url":"https://x/a.png"}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}

	for _, dialect := range dialects {
		body, err := For(dialect).Render(r, Options{Model: "m"})
		got := string(body)

		if err != nil || strings.Contains(got, `text"`) || !strings.Contains(got, "a.png") {
			t.Errorf("%s: %s %v", dialect, got, err)
		}
	}
}

func TestUploadedFile(t *testing.T) {
	r, err := For(Chat).Parse([]byte(`{"messages":[{"role":"user","content":[` +
		`{"type":"file","file":{"file_id":"file-1"}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}

	for _, dialect := range []string{Chat, Responses} {
		body, err := For(dialect).Render(r, Options{Model: "m"})
		if err != nil || !strings.Contains(string(body), `"file_id":"file-1"`) {
			t.Errorf("%s: the upload is lost: %s %v", dialect, body, err)
		}
	}

	for dialect, body := range map[string]string{
		Responses: `{"input":[{"role":"user","content":[` +
			`{"type":"input_image","file_id":"file-1"}]}]}`,
		Messages: `{"messages":[{"role":"user","content":[` +
			`{"type":"image","source":{"type":"file","file_id":"file-1"}}]}]}`,
	} {
		r, err := For(dialect).Parse([]byte(body))
		if err != nil {
			t.Fatal(err)
		}

		out, err := For(dialect).Render(r, Options{Model: "m"})
		if err != nil || !strings.Contains(string(out), `"file_id":"file-1"`) {
			t.Errorf("%s: an uploaded image is lost: %s %v", dialect, out, err)
		}
	}
}

// TestPDFs checks that a PDF reaches Claude as a document however a chat client sends it.
func TestPDFs(t *testing.T) {
	const (
		inline = `"source":{"type":"base64","media_type":"application/pdf","data":"JVBERi0="}`
		linked = `"source":{"type":"url","url":"https://example.com/a.pdf"}`
	)

	for _, tt := range []struct{ part, want string }{
		{`{"type":"file","file":{"file_data":"data:application/pdf;base64,JVBERi0="}}`, inline},
		{`{"type":"file","file":{"file_data":"JVBERi0=","filename":"a.pdf"}}`, inline},
		{`{"type":"image_url","image_url":{"url":"data:application/pdf;base64,JVBERi0="}}`, inline},
		{`{"type":"file","file":{"file_data":"https://example.com/a.pdf"}}`, linked},
		{`{"type":"image_url","image_url":{"url":"https://example.com/a.pdf"}}`, linked},
		{`{"type":"image_url","image_url":{"url":"https://example.com/A.PDF?v=2"}}`,
			`"source":{"type":"url","url":"https://example.com/A.PDF?v=2"}`},
	} {
		t.Run(tt.part, func(t *testing.T) {
			r, err := For(Chat).Parse([]byte(`{"messages":[{"role":"user","content":[` + tt.part + `]}]}`))
			if err != nil {
				t.Fatal(err)
			}

			out, err := For(Messages).Render(r, Options{Model: "m"})
			if err != nil || !strings.Contains(string(out), `"type":"document",`+tt.want) {
				t.Errorf("%s %v", out, err)
			}
		})
	}
}

func TestLinkedFile(t *testing.T) {
	r, err := For(Messages).Parse([]byte(`{"messages":[{"role":"user","content":[{"type":"document",` +
		`"source":{"type":"url","url":"https://example.com/a.pdf"}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}

	const want = `"file":{"file_data":"https://example.com/a.pdf","filename":"document.pdf"}`

	out, err := For(Chat).Render(r, Options{Model: "m", Links: true})
	if err != nil || !strings.Contains(string(out), want) {
		t.Errorf("%s %v", out, err)
	}
}

func TestWordsOfExcel(t *testing.T) {
	for name, data := range map[string]string{
		"UTF-8": "caf\u00e9", "Windows-1252": "caf\xe9",
		"UTF-16": "\xff\xfec\x00a\x00f\x00\xe9\x00",
	} {
		m := &Media{MIME: "text/csv", Data: base64.StdEncoding.EncodeToString([]byte(data))}
		if got, ok := m.Words(); !ok || got != "café" {
			t.Errorf("%s was read as %q", name, got)
		}
	}
}

func TestUntitledFile(t *testing.T) {
	r, err := For(Messages).Parse([]byte(`{"messages":[{"role":"user","content":[{"type":` +
		`"document","source":{"type":"base64","media_type":"application/pdf",` +
		`"data":"JVBERi0="}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}

	for _, dialect := range []string{Chat, Responses} {
		body, err := For(dialect).Render(r, Options{Model: "m"})
		if err != nil || !strings.Contains(string(body), `"filename":"document.pdf"`) {
			t.Errorf("%s: a PDF went out with no name: %s %v", dialect, body, err)
		}
	}
}

func TestSmallCap(t *testing.T) {
	for asked, want := range map[string]string{
		`1`: `"max_output_tokens":16`, `100`: `"max_output_tokens":100`,
	} {
		r, err := For(Messages).Parse([]byte(`{"max_tokens":` + asked +
			`,"messages":[{"role":"user","content":"hi"}]}`))
		if err != nil {
			t.Fatal(err)
		}

		body, err := For(Responses).Render(r, Options{Model: "m"})
		if err != nil || !strings.Contains(string(body), want) {
			t.Errorf("a cap of %s went out as %s %v, want %s", asked, body, err, want)
		}
	}
}

func TestFileContents(t *testing.T) {
	cases := []struct{ from, to, body, want string }{
		{Chat, Messages, `{"messages":[{"role":"user","content":[` +
			`{"type":"file","file":{"file_data":"JVBERi0=","filename":"a.pdf"}}]}]}`,
			`"source":{"type":"base64","media_type":"application/pdf","data":"JVBERi0="}`},
		{Messages, Chat, `{"messages":[{"role":"user","content":[{"type":"document",` +
			`"source":{"type":"content","content":[{"type":"text","text":"Clause one."}]}}]}]}`,
			`"content":"Clause one."`},
		{Messages, Chat, `{"messages":[{"role":"user","content":[{"type":"document",` +
			`"title":"Lease","context":"Signed in May.",` +
			`"source":{"type":"text","data":"Rent."}}]}]}`,
			`"content":"Lease\nSigned in May.\n\nRent."`},
		{Responses, Messages, `{"input":[{"role":"user","content":[` +
			`{"type":"input_file","file_data":"JVBERi0=","filename":"a.pdf"}]}]}`,
			`"source":{"type":"base64","media_type":"application/pdf","data":"JVBERi0="}`},
		{Chat, Messages, `{"messages":[{"role":"user","content":[{"type":"file","file":` +
			`{"file_data":"data:text/plain;charset=utf-8;base64,dGVoIGVuZA=="}}]}]}`,
			`"source":{"type":"text","media_type":"text/plain","data":"teh end"}`},
		{Responses, Messages, `{"input":[{"role":"user","content":[{"type":"input_file",` +
			`"file_data":"data:text/csv;base64,YSxiCg==","filename":"t.csv"}]}]}`,
			`"source":{"type":"text","media_type":"text/plain","data":"a,b\n"},"title":"t.csv"`},
		{Chat, Messages, `{"messages":[{"role":"user","content":[` +
			`{"type":"file","file":{"file_data":"IyBOb3Rlcwo=","filename":"notes.md"}}]}]}`,
			`"source":{"type":"text","media_type":"text/plain","data":"# Notes\n"}`},
		{Chat, Messages, `{"messages":[{"role":"user","content":"Help me."},` +
			`{"role":"assistant","content":[{"type":"refusal","refusal":"I cannot."}]},` +
			`{"role":"user","content":"Why?"}]}`,
			`"text":"I cannot."`},
	}

	for _, c := range cases {
		r, err := For(c.from).Parse([]byte(c.body))
		if err != nil {
			t.Fatal(err)
		}

		out, err := For(c.to).Render(r, Options{Model: "m"})
		if err != nil || !strings.Contains(string(out), c.want) {
			t.Errorf("%s to %s: the file's contents are lost: %s %v", c.from, c.to, out, err)
		}
	}
}

func TestFailedResult(t *testing.T) {
	r, err := For(Messages).Parse([]byte(`{"model":"m","max_tokens":10,"messages":[` +
		`{"role":"user","content":"run it"},` +
		`{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"sh","input":{}}]},` +
		`{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","is_error":true}]}]}`))
	if err != nil {
		t.Fatal(err)
	}

	for _, dialect := range []string{Chat, Responses} {
		body, err := For(dialect).Render(r, Options{Model: "m"})
		if err != nil || !strings.Contains(string(body), "The tool call failed.") {
			t.Errorf("%s: a failed call reads as a quiet one: %s %v", dialect, body, err)
		}
	}
}

// read turns a recorded upstream stream into events.
func read(t *testing.T, dialect string) []Event {
	t.Helper()

	scan := NewScanner(bytes.NewReader(fixture(t, "stream."+dialect+".sse")))
	rd := For(dialect).Reader()

	var events []Event

	for {
		f, err := scan.Next()
		if err == io.EOF {
			return events
		}

		if err != nil {
			t.Fatal(err)
		}

		events = append(events, rd.Read(f)...)
	}
}

// TestStreams reads a stream recorded from a real upstream of each dialect and writes it
// for a client of each dialect, as a stream and as one answer.
func TestStreams(t *testing.T) {
	r := &Request{Model: "client-model", WantsUsage: true}

	for _, from := range dialects {
		events := read(t, from)

		for _, to := range dialects {
			t.Run(from+" to "+to, func(t *testing.T) {
				steady(t)

				w := For(to).Writer(r)

				var out []byte
				for _, e := range events {
					out = append(out, w.Write(e)...)
				}

				golden(t, "stream."+from+".to."+to+".sse", append(out, w.Close()...))
			})

			t.Run(from+" to "+to+" whole", func(t *testing.T) {
				steady(t)

				whole, err := For(from).Decode(fixture(t, "answer."+from+".json"))
				if err != nil {
					t.Fatal(err)
				}

				golden(t, "answer."+from+".to."+to+".json", indented(t, For(to).Encode(r, whole)))
			})
		}
	}
}

// TestStreamAndWholeAgree checks that an answer says the same whether it streamed or not:
// the events of a stream, encoded whole, are what a client reading the stream ends up with.
func TestStreamAndWholeAgree(t *testing.T) {
	for _, from := range dialects {
		for _, to := range dialects {
			t.Run(from+" to "+to, func(t *testing.T) {
				steady(t)

				events := read(t, from)
				whole := For(to).Encode(&Request{Model: "client-model"}, events)

				back, err := For(to).Decode(whole)
				if err != nil {
					t.Fatalf("%v\n%s", err, whole)
				}

				if got, want := gist(back), gist(events); got != want {
					t.Errorf("got\n%s\nwant\n%s", got, want)
				}
			})
		}
	}
}

// TestCallProof checks that Gemini gets the proof of its tool call back from a client of any
// dialect: it refuses the call without it.
func TestCallProof(t *testing.T) {
	const (
		calls = `"tool_calls":[{"index":0,"id":"c1","type":"function",` +
			`"function":{"name":"look","arguments":"{}"},` +
			`"extra_content":{"google":{"thought_signature":"SIG=="}}},{"index":1,"id":"c2",` +
			`"type":"function","function":{"name":"look","arguments":"{}"}}]`
		answer = `{"choices":[{"index":0,"message":{"role":"assistant",` + calls + `},` +
			`"finish_reason":"tool_calls"}]}`
		chunk = `{"choices":[{"index":0,"delta":{` + calls + `},"finish_reason":"tool_calls"}]}`
	)

	events, err := For(Chat).Decode([]byte(answer))
	if err != nil {
		t.Fatal(err)
	}

	for _, client := range dialects {
		t.Run(client, func(t *testing.T) {
			var whole struct {
				Choices []struct {
					Message jsontext.Value `json:"message"`
				} `json:"choices"`
				Content jsontext.Value `json:"content"`
				Output  jsontext.Value `json:"output"`
			}

			body := For(client).Encode(&Request{Model: "m"}, events)
			if err := json.Unmarshal(body, &whole); err != nil {
				t.Fatal(err)
			}

			var next string

			switch client {
			case Chat:
				next = fmt.Sprintf(`{"messages":[{"role":"user","content":"hi"},%s]}`, whole.Choices[0].Message)
			case Messages:
				next = fmt.Sprintf(`{"messages":[{"role":"user","content":"hi"},`+
					`{"role":"assistant","content":%s}]}`, whole.Content)
			case Responses:
				next = fmt.Sprintf(`{"input":%s}`, whole.Output)
			}

			r, err := For(client).Parse([]byte(next))
			if err != nil {
				t.Fatal(err)
			}

			sent, err := For(Chat).Render(r, Options{Model: "m"})
			if err != nil {
				t.Fatal(err)
			}

			var back struct {
				Messages []chatMessage `json:"messages"`
			}
			if err := json.Unmarshal(sent, &back); err != nil {
				t.Fatal(err)
			}

			var made []chatCall
			for _, m := range back.Messages {
				made = append(made, m.ToolCalls...)
			}

			if len(made) != 2 || made[0].Extra.Google.Signature != "SIG==" ||
				made[1].Extra.Google.Signature != "" {
				t.Errorf("Gemini gets %s", sent)
			}

			// A stream says the same.
			var stream []byte

			w := For(client).Writer(&Request{Model: "m"})
			for _, e := range For(Chat).Reader().Read(Frame{Data: []byte(chunk)}) {
				stream = append(stream, w.Write(e)...)
			}

			if !strings.Contains(string(stream), "SIG==") {
				t.Errorf("streamed without the proof: %s", stream)
			}
		})
	}
}

// gist is what an answer says, whatever pieces it arrived in.
func gist(events []Event) string {
	var (
		said, thought, stop string
		calls               []string
		args                []jsontext.Value
	)

	for _, e := range events {
		switch e.Kind {
		case "text":
			said += e.Text
		case "thinking":
			thought += e.Text
		case "call":
			calls = append(calls, e.Call.Name+" "+e.Call.ID)
			args = append(args, nil)
		case "args":
			args[e.Index] = append(args[e.Index], e.Text...)
		case "stop":
			stop = e.Stop
		}
	}

	for i := range calls {
		args[i].Compact()
		calls[i] += " " + string(args[i])
	}

	return fmt.Sprintf("said %q\nthought %q\ncalled %q\nstopped %s", said, thought, calls, stop)
}

// Claude may refuse with nothing said, which no client may take for an answer.
func TestRefusal(t *testing.T) {
	const answer = `{"type":"message","role":"assistant","content":[],"stop_reason":"refusal"}`

	events, err := For(Messages).Decode([]byte(answer))
	if err != nil {
		t.Fatal(err)
	}

	for to, want := range map[string]string{
		Chat: `"finish_reason":"content_filter"`, Messages: `"stop_reason":"refusal"`,
		Responses: `"incomplete_details":{"reason":"content_filter"}`,
	} {
		w := For(to).Writer(&Request{})

		var stream []byte
		for _, e := range events {
			stream = append(stream, w.Write(e)...)
		}
		stream = append(stream, w.Close()...)

		for _, got := range [][]byte{stream, For(to).Encode(&Request{}, events)} {
			if !strings.Contains(string(got), want) {
				t.Errorf("%s: the refusal is lost: %s", to, got)
			}
		}
	}
}

// TestParallelCalls reads parallel calls whose arguments an upstream interleaves, or that all have
// one index: the first streams, the second is told whole before the stop. An empty reason to
// stop is none.
func TestParallelCalls(t *testing.T) {
	const want = `call a|args 0 {"x":|args 0 1}|call b|args 1 {"y":2}|stop tool`

	calls := func(s string) string {
		return `{"choices":[{"index":0,"finish_reason":"","delta":{"tool_calls":[` + s + `]}}]}`
	}

	for name, chunks := range map[string][]string{
		"interleaved": {
			calls(`{"index":0,"id":"c0","function":{"name":"a","arguments":"{\"x\":"}}`),
			calls(`{"index":1,"id":"c1","function":{"name":"b","arguments":"{\"y\":"}}`),
			calls(`{"index":0,"function":{"arguments":"1}"}}`),
			calls(`{"index":1,"function":{"arguments":"2}"}}`),
		},
		"all at 0": {
			calls(`{"index":0,"id":"c0","function":{"name":"a","arguments":"{\"x\":"}}`),
			calls(`{"index":0,"id":"c0","function":{"arguments":"1}"}}`),
			calls(`{"index":0,"id":"c1","function":{"name":"b","arguments":"{\"y\":2}"}}`),
		},
	} {
		rd := For(Chat).Reader()
		var got []string

		for _, c := range append(chunks, `{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`) {
			for _, e := range rd.Read(Frame{Data: []byte(c)}) {
				switch e.Kind {
				case "call":
					got = append(got, "call "+e.Call.Name)
				case "args":
					got = append(got, fmt.Sprintf("args %d %s", e.Index, e.Text))
				case "stop":
					got = append(got, "stop "+e.Stop)
				}
			}
		}

		if strings.Join(got, "|") != want {
			t.Errorf("%s:\ngot  %s\nwant %s", name, strings.Join(got, "|"), want)
		}
	}
}

// TestBrokenOff checks that an answer its upstream could not finish is not taken for a whole one.
func TestBrokenOff(t *testing.T) {
	const cut = `"finish_reason":"insufficient_system_resource"}]}`

	events := For(Chat).Reader().Read(Frame{Data: []byte(`{"choices":[{"index":0,"delta":{},` + cut)})
	if last := events[len(events)-1]; last.Kind != "error" {
		t.Errorf("streamed, it ends with %+v", last)
	}

	if _, err := For(Chat).Decode([]byte(`{"choices":[{"message":{"content":"Hel"},` + cut)); err == nil {
		t.Error("whole, it is taken for an answer")
	}
}

// TestTwoMessages checks that two messages of one Responses answer do not run together.
func TestTwoMessages(t *testing.T) {
	rd := For(Responses).Reader()

	var streamed string
	for i, s := range []string{"Looking.", "Done."} {
		for _, frame := range []string{
			fmt.Sprintf(`{"type":"response.output_item.added","output_index":%d,"item":{"type":"message"}}`, i),
			fmt.Sprintf(`{"type":"response.output_text.delta","output_index":%d,"delta":%q}`, i, s),
		} {
			for _, e := range rd.Read(Frame{Data: []byte(frame)}) {
				streamed += e.Text
			}
		}
	}

	events, err := For(Responses).Decode([]byte(`{"output":[` +
		`{"type":"message","content":[{"type":"output_text","text":"Looking."}]},` +
		`{"type":"message","content":[{"type":"output_text","text":"Done."}]}]}`))
	if err != nil {
		t.Fatal(err)
	}

	var whole string
	for _, e := range events {
		whole += e.Text
	}

	if want := "Looking.\n\nDone."; streamed != want || whole != want {
		t.Errorf("streamed %q, whole %q", streamed, whole)
	}
}

// TestUnannouncedCall reads a call that some servers state only at its end.
func TestUnannouncedCall(t *testing.T) {
	rd := For(Responses).Reader()

	var got []Event
	for _, data := range []string{
		`{"type":"response.function_call_arguments.delta","output_index":1,"delta":"{\"a\""}`,
		`{"type":"response.output_item.done","output_index":1,` +
			`"item":{"type":"function_call","call_id":"c","name":"f","arguments":"{\"a\":1}"}}`,
		`{"type":"response.completed","response":{}}`,
	} {
		got = append(got, rd.Read(Frame{Data: []byte(data)})...)
	}

	answer := string(For(Chat).Encode(&Request{Model: "m"}, got))
	for _, want := range []string{`"id":"c"`, `"arguments":"{\"a\":1}"`, `"finish_reason":"tool_calls"`} {
		if !strings.Contains(answer, want) {
			t.Errorf("no %s in %s", want, answer)
		}
	}
}

// TestCallIDs checks that a call Kimi made reaches a client under an id Claude takes back.
func TestCallIDs(t *testing.T) {
	const kimis = "functions.read:0"

	call := Event{Kind: "call", Call: &Call{ID: kimis, Name: "read"}}
	r := &Request{Model: "m"}

	for _, to := range []string{Messages, Responses} {
		streamed := string(For(to).Writer(r).Write(call))
		whole := string(For(to).Encode(r, []Event{call}))

		for _, got := range []string{streamed, whole} {
			if strings.Contains(got, kimis) || !strings.Contains(got, plainID(kimis)) {
				t.Errorf("%s: %s", to, got)
			}
		}
	}
}

// TestCallEdges are tool calls at the edges of what upstreams send: more than one in a
// whole answer, a stream that ends with no reason given, and a call with no arguments.
func TestCallEdges(t *testing.T) {
	r := &Request{Model: "m"}

	same, err := For(Chat).Decode([]byte(`{"choices":[{"message":{"tool_calls":[` +
		`{"function":{"name":"a","arguments":"{}"}},{"function":{"name":"b","arguments":"{}"}}]}}]}`))
	if err != nil {
		t.Fatal(err)
	}

	if got := string(For(Chat).Encode(r, same)); !strings.Contains(got, `"name":"a"`) ||
		!strings.Contains(got, `"name":"b"`) {
		t.Errorf("calls without ids run into one: %s", got)
	}

	whole, err := For(Chat).Decode([]byte(`{"choices":[{"message":{"tool_calls":[` +
		`{"id":"c0","function":{"name":"a","arguments":"{}"}},` +
		`{"id":"c1","function":{"name":"b","arguments":"{\"y\":2}"}}]}}]}`))
	if err != nil {
		t.Fatal(err)
	}

	if got := string(For(Chat).Encode(r, whole)); !strings.Contains(got, `"name":"b"`) {
		t.Errorf("the second call of a whole answer is lost: %s", got)
	}

	rd := For(Chat).Reader()
	rd.Read(Frame{Data: []byte(`{"choices":[{"index":0,"delta":{"content":"Hi"}}]}`)})

	if done := rd.Read(Frame{Data: []byte("[DONE]")}); len(done) != 1 || done[0].Stop != "end" {
		t.Errorf("a stream that ends unexplained: %+v", done)
	}

	bare := []Event{{Kind: "call", Index: 0, Call: &Call{ID: "c0", Name: "now"}}, {Kind: "stop", Stop: "tool"}}

	w := For(Chat).Writer(r)

	var out []byte
	for _, e := range bare {
		out = append(out, w.Write(e)...)
	}

	if !strings.Contains(string(out), `"arguments":"{}"`) {
		t.Errorf("a call with no arguments, streamed: %s", out)
	}

	if got := string(For(Chat).Encode(r, bare)); !strings.Contains(got, `"arguments":"{}"`) {
		t.Errorf("a call with no arguments, whole: %s", got)
	}

	refused, err := For(Chat).Decode([]byte(`{"choices":[{"message":{"content":null,` +
		`"refusal":"I can't help with that."},"finish_reason":"stop"}]}`))
	if err != nil {
		t.Fatal(err)
	}

	if got := string(For(Messages).Encode(r, refused)); !strings.Contains(got, "can't help") {
		t.Errorf("a refusal is lost: %s", got)
	}

	replayed, err := For(Chat).Parse([]byte(`{"model":"m","messages":[{"role":"user","content":"hi"},` +
		`{"role":"assistant","content":null,"refusal":"I can't help with that."}]}`))
	if err != nil {
		t.Fatal(err)
	}

	if b := replayed.Messages[1].Blocks; len(b) != 1 || b[0].Text != "I can't help with that." {
		t.Errorf("a refusal the client replays is lost: %+v", b)
	}

	cut := []Event{{Kind: "text", Text: "Let me look."},
		{Kind: "call", Index: 0, Call: &Call{ID: "c0", Name: "weather"}},
		{Kind: "args", Index: 0, Text: `{"city":"Par`}, {Kind: "stop", Stop: "length"}}

	var answer struct {
		Output []struct {
			Status string `json:"status"`
		} `json:"output"`
	}
	if err := json.Unmarshal(For(Responses).Encode(r, cut), &answer); err != nil ||
		len(answer.Output) != 2 || answer.Output[1].Status != "incomplete" {
		t.Errorf("a call cut short by the cap reads as complete: %+v %v", answer, err)
	}

	unsaid := []Event{{Kind: "call", Index: 0, Call: &Call{ID: "c0", Name: "weather"}},
		{Kind: "stop", Stop: "length"}}
	if err := json.Unmarshal(For(Responses).Encode(r, unsaid), &answer); err != nil ||
		len(answer.Output) != 1 || answer.Output[0].Status != "incomplete" {
		t.Errorf("a call the cap left without arguments reads as complete: %+v %v", answer, err)
	}

	got := string(For(Messages).Encode(r, cut))
	if !strings.Contains(got, `"stop_reason":"max_tokens"`) || strings.Contains(got, "tool_use") {
		t.Errorf("a call cut short by the cap, whole: %s", got)
	}

	broken := []Event{{Kind: "call", Index: 0, Call: &Call{ID: "c0", Name: "weather"}},
		{Kind: "args", Index: 0, Text: `{"city":Paris}`}, {Kind: "stop", Stop: "tool"}}

	got = string(For(Messages).Encode(r, broken))
	if !strings.Contains(got, `"name":"weather","input":{}`) {
		t.Errorf("a call with broken arguments is lost: %s", got)
	}
}

// What some servers of the chat dialect write in a way of their own.
func TestLooseChat(t *testing.T) {
	const call = `"tool_calls":[{"index":0,"id":"c0","function":{"name":"weather",` +
		`"arguments":{"city":"Paris"}}}]`

	for _, tt := range []struct{ name, choice, args, stop string }{
		{"arguments as an object", `{"%s":{` + call + `},"finish_reason":"tool_calls"}`,
			`{"city":"Paris"}`, "tool"},
		{"a reason with more to it", `{"%s":{},"finish_reason":"content_filter: RECITATION"}`,
			"", "filter"},
		{"a filtered answer without a message", `{"finish_reason":"content_filter: RECITATION"}`,
			"", "filter"},
	} {
		body := func(message string) []byte {
			choice := strings.Replace(tt.choice, "%s", message, 1)

			return []byte(`{"created":1766000000.25,"choices":[` + choice + `]}`)
		}

		whole, err := For(Chat).Decode(body("message"))
		if err != nil {
			t.Errorf("%s: %v", tt.name, err)
		}

		streamed := For(Chat).Reader().Read(Frame{Data: body("delta")})

		for _, events := range [][]Event{whole, streamed} {
			var args, stop string
			for _, e := range events {
				if e.Kind == "args" {
					args += e.Text
				}

				stop = cmp.Or(e.Stop, stop)
			}

			if args != tt.args || stop != tt.stop {
				t.Errorf("%s: %q, %q", tt.name, args, stop)
			}
		}
	}
}

// What a client may keep in a conversation and an upstream would refuse it for, ever after.
func TestMendedHistory(t *testing.T) {
	for _, tt := range []struct{ name, from, body, chat, messages string }{
		{
			name: "a notice between a call and its result", from: Responses,
			body: `{"input":[{"role":"user","content":"go"},` +
				`{"type":"function_call","call_id":"c1","name":"f","arguments":"{}"},` +
				`{"role":"developer","content":"Saved."},` +
				`{"type":"function_call_output","call_id":"c1","output":"ok"}]}`,
			chat: `[{"role":"user","content":"go"},{"role":"assistant","content":null,"tool_calls":[` +
				`{"id":"c1","type":"function","function":{"name":"f","arguments":"{}"}}]},` +
				`{"role":"tool","content":"ok","tool_call_id":"c1"},{"role":"system","content":"Saved."}]`,
			messages: `{"type":"tool_result","tool_use_id":"c1","content":`,
		},
		{
			name: "a turn stopped while thinking", from: Responses,
			body: `{"input":[{"role":"user","content":"hi"},{"type":"reasoning","id":"r1",` +
				`"summary":[{"type":"summary_text","text":"Hm."}]},{"role":"user","content":"stop"}]}`,
			chat:     `[{"role":"user","content":"hi"},{"role":"user","content":"stop"}]`,
			messages: `"stop"`,
		},
		{
			name: "a blank reply", from: Chat,
			body: `{"messages":[{"role":"user","content":"hi"},{"role":"assistant","content":"\n\n"},` +
				`{"role":"user","content":"and?"}]}`,
			chat: `[{"role":"user","content":"hi"},{"role":"assistant","content":"\n\n"},` +
				`{"role":"user","content":"and?"}]`,
			messages: `"and?"`,
		},
	} {
		r, err := For(tt.from).Parse([]byte(tt.body))
		if err != nil {
			t.Fatal(err)
		}

		chat, _ := For(Chat).Render(r, Options{Model: "m", Compat: config.Compat{ReplayReasoning: true}})
		if !strings.Contains(string(chat), `"messages":`+tt.chat) {
			t.Errorf("%s: chat gets %s\nwant %s", tt.name, chat, tt.chat)
		}

		messages, _ := For(Messages).Render(r, Options{Model: "m"})
		if got := string(messages); !strings.Contains(got, tt.messages) ||
			strings.Contains(got, "is_error") || strings.Contains(got, `\n\n`) {
			t.Errorf("%s: messages gets %s", tt.name, got)
		}
	}
}

func TestParameters(t *testing.T) {
	for schema, want := range map[string]string{
		`{}`:                `{"type":"object","properties":{}}`,
		`{"type":"object"}`: `{"type":"object","properties":{}}`,
		`{"type": "object", "properties": {"a": {}}}`: `{"type": "object", "properties": {"a": {}}}`,
		`{"anyOf": [{"type":"object"}]}`:              `{"anyOf": [{"type":"object"}]}`,
	} {
		if got := string(Tool{Schema: jsontext.Value(schema)}.Parameters()); got != want {
			t.Errorf("%s became %s", schema, got)
		}
	}

	if got := string(Tool{}.Parameters()); got != `{"type":"object","properties":{}}` {
		t.Errorf("none became %s", got)
	}
}
