package dialect

import (
	"strings"
	"testing"
)

func TestLook(t *testing.T) {
	type want struct {
		output, end, bare, err bool
		usage                  *Usage
	}

	tests := []struct {
		name      string
		dialect   string
		event     string // the event: field
		data      string
		committed bool
		want      want
	}{
		{name: "chat role only", dialect: Chat,
			data: `{"choices":[{"index":0,"delta":{"role":"assistant","content":""}}]}`},
		{name: "chat nulls", dialect: Chat,
			data: `{"choices":[{"delta":{"role":"assistant","content":null,"tool_calls":[]}}]}`},
		{name: "chat text", dialect: Chat,
			data: `{"choices":[{"delta":{"content":"Hi"},"finish_reason":null}]}`,
			want: want{output: true}},
		{name: "chat reasoning under any name", dialect: Chat,
			data: `{"choices":[{"delta":{"reasoning_content":"hm"}}]}`, want: want{output: true}},
		{name: "chat tool call", dialect: Chat,
			data: `{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1"}]}}]}`,
			want: want{output: true}},
		{name: "chat finish", dialect: Chat,
			data: `{"choices":[{"delta":{},"finish_reason":"stop"}]}`,
			want: want{output: true, end: true}},
		{name: "chat done", dialect: Chat, data: `[DONE]`, want: want{end: true}},
		{name: "chat usage alone", dialect: Chat,
			data: `{"choices":[],"usage":{"prompt_tokens":100,"completion_tokens":20,` +
				`"prompt_tokens_details":{"cached_tokens":60},` +
				`"completion_tokens_details":{"reasoning_tokens":5}}}`,
			want: want{bare: true, usage: &Usage{Input: 40, Output: 20, CacheRead: 60, Reasoning: 5}}},
		{name: "chat usage with the finish", dialect: Chat, committed: true,
			data: `{"choices":[{"delta":{},"finish_reason":"stop"}],` +
				`"usage":{"prompt_tokens":9,"completion_tokens":3,"prompt_cache_hit_tokens":4}}`,
			want: want{output: true, end: true, usage: &Usage{Input: 5, Output: 3, CacheRead: 4}}},
		{name: "chat usage where moonshot puts it", dialect: Chat,
			data: `{"choices":[{"delta":{},"finish_reason":"stop",` +
				`"usage":{"prompt_tokens":7,"completion_tokens":2}}]}`,
			want: want{output: true, end: true, usage: &Usage{Input: 7, Output: 2}}},
		{name: "chat error", dialect: Chat,
			data: `{"error":{"message":"overloaded","type":"server_error"}}`, want: want{err: true}},
		{name: "chat text once committed is not read", dialect: Chat, committed: true,
			data: `{"choices":[{"delta":{"content":"Hi"},"finish_reason": null}],"usage":null}`},
		{name: "chat text that quotes a key", dialect: Chat, committed: true,
			data: `{"choices":[{"delta":{"content":"say \"usage\": 5"}}]}`},
		{name: "legacy completion text", dialect: Chat,
			data: `{"choices":[{"text":"Hi","finish_reason":null}]}`, want: want{output: true}},

		{name: "messages start", dialect: Messages, event: "message_start",
			data: `{"type":"message_start","message":{"usage":{"input_tokens":12,` +
				`"cache_read_input_tokens":300,"cache_creation_input_tokens":40,"output_tokens":1}}}`,
			want: want{usage: &Usage{Input: 12, Output: 1, CacheRead: 300, CacheWrite: 40}}},
		{name: "messages ping", dialect: Messages, event: "ping", data: `{"type":"ping"}`},
		{name: "messages block", dialect: Messages, event: "content_block_start",
			data: `{"type":"content_block_start"}`, want: want{output: true}},
		{name: "messages delta", dialect: Messages, event: "message_delta",
			data: `{"type":"message_delta","usage":{"output_tokens":90,` +
				`"output_tokens_details":{"thinking_tokens":30}}}`,
			want: want{output: true, usage: &Usage{Output: 90, Reasoning: 30}}},
		{name: "messages stop", dialect: Messages, event: "message_stop",
			data: `{"type":"message_stop"}`, want: want{output: true, end: true}},
		{name: "messages error", dialect: Messages, event: "error",
			data: `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`,
			want: want{err: true}},
		{name: "messages without the event line", dialect: Messages,
			data: `{"type":"message_stop"}`, want: want{output: true, end: true}},

		{name: "responses created", dialect: Responses, event: "response.created",
			data: `{"type":"response.created","response":{}}`},
		{name: "responses item", dialect: Responses, event: "response.output_item.added",
			data: `{"type":"response.output_item.added"}`, want: want{output: true}},
		{name: "responses completed", dialect: Responses, event: "response.completed",
			data: `{"type":"response.completed","response":{"usage":{"input_tokens":50,` +
				`"output_tokens":8,` +
				`"input_tokens_details":{"cached_tokens":30,"cache_write_tokens":5},` +
				`"output_tokens_details":{"reasoning_tokens":2}}}}`,
			want: want{output: true, end: true,
				usage: &Usage{Input: 15, Output: 8, CacheRead: 30, CacheWrite: 5, Reasoning: 2}}},
		{name: "responses failed", dialect: Responses, event: "response.failed",
			data: `{"type":"response.failed","response":{"error":{"code":"server_error",` +
				`"message":"boom"}}}`,
			want: want{output: true, end: true, err: true}},

		{name: "a comment", dialect: Chat},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := Frame{Name: tt.event}
			if tt.data != "" {
				f.Data = []byte(tt.data)
			}

			g := Look(tt.dialect, f, tt.committed)

			got := want{output: g.Output, end: g.End, bare: g.Bare, err: g.Err != nil, usage: g.Usage}
			if got.usage != nil && tt.want.usage != nil && *got.usage == *tt.want.usage {
				got.usage = tt.want.usage
			}

			if got != tt.want {
				t.Errorf("got %+v (usage %+v), want %+v", got, g.Usage, tt.want)
			}
		})
	}
}

func TestLookBody(t *testing.T) {
	g := LookBody(Messages, []byte(`{"type":"message","content":[],"usage":{"input_tokens":3,`+
		`"output_tokens":4,"cache_read_input_tokens":5}}`))
	if g.Err != nil || g.Usage == nil || *g.Usage != (Usage{Input: 3, Output: 4, CacheRead: 5}) {
		t.Errorf("messages: %+v %+v", g.Usage, g.Err)
	}

	g = LookBody(Responses, []byte(`{"status":"completed","error":null,"usage":{"input_tokens":3}}`))
	if g.Err != nil || g.Usage == nil || g.Usage.Input != 3 {
		t.Errorf("responses: %+v %+v", g.Usage, g.Err)
	}

	g = LookBody(Chat, []byte(`{"error":{"message":"The server is busy","code":"busy"}}`))
	if g.Err == nil || g.Err.Message != "The server is busy" {
		t.Errorf("an error with a status of 200: %+v", g.Err)
	}
}

func TestParseError(t *testing.T) {
	tests := []struct {
		name, body string
		want       Error
	}{
		{"openai", `{"error":{"message":"No such model","type":"invalid_request_error",` +
			`"code":"model_not_found"}}`,
			Error{"invalid_request_error", "model_not_found", "No such model"}},
		{"anthropic", `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`,
			Error{"overloaded_error", "", "Overloaded"}},
		{"anthropic with a code", `{"type":"error","error":{"type":"not_found_error",` +
			`"message":"No thread","details":{"error_code":"thread_not_found"}}}`,
			Error{"not_found_error", "thread_not_found", "No thread"}},
		{"without a message", `{"error":{"type":"overloaded_error","message":""}}`,
			Error{"overloaded_error", "", `{"error":{"type":"overloaded_error","message":""}}`}},
		{"google", `[{"error":{"code":429,"message":"Quota exceeded","status":"RESOURCE_EXHAUSTED"}}]`,
			Error{"RESOURCE_EXHAUSTED", "429", "Quota exceeded"}},
		{"a string", `{"error":"model is loading"}`, Error{"", "", "model is loading"}},
		{"fastapi", `{"detail":"Not authenticated"}`, Error{"", "", "Not authenticated"}},
		{"minimax", `{"choices":null,"base_resp":{"status_code":1008,"status_msg":"insufficient balance"}}`,
			Error{"", "1008", "insufficient balance"}},
		{"not json", "upstream connect error", Error{"", "", "upstream connect error"}},
		{"a web page", "<html><head>\n<title>\n 502 Bad Gateway &amp; so on</title></head><h1>x</h1></html>",
			Error{"", "", "502 Bad Gateway & so on"}},
		{"cut", strings.Repeat("忙", 200), Error{"", "", strings.Repeat("忙", 166)}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := *ParseError([]byte(tt.body)); got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}
