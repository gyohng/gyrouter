package dialect

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"

	"github.com/gyohng/gyrouter/internal/effort"
	"github.com/gyohng/gyrouter/internal/shallow"
)

// chatCodec is OpenAI Chat Completions.
type chatCodec struct{}

type chatMessage struct {
	Role             string         `json:"role,omitzero"`
	Name             string         `json:"name,omitzero"`
	Content          jsontext.Value `json:"content,omitzero"` // text, parts, or null
	Refusal          string         `json:"refusal,omitzero"`
	ReasoningContent string         `json:"reasoning_content,omitzero"`
	Reasoning        jsontext.Value `json:"reasoning,omitzero"`      // text, where a vendor names it so
	ReasoningText    string         `json:"reasoning_text,omitzero"` // Copilot's name for it
	ReasoningDetails []chatProof    `json:"reasoning_details,omitempty"`
	ToolCalls        []chatCall     `json:"tool_calls,omitempty"`
	ToolCallID       string         `json:"tool_call_id,omitzero"`

	Audio *struct { // an answer spoken before, which OpenAI keeps
		ID string `json:"id"`
	} `json:"audio,omitzero"`
}

type chatCall struct {
	Index    *int   `json:"index,omitzero"` // in a stream
	ID       string `json:"id,omitzero"`
	Type     string `json:"type,omitzero"`
	Function struct {
		Name      string   `json:"name,omitzero"`
		Arguments chatArgs `json:"arguments"`
	} `json:"function,omitzero"`
	Custom *chatCustom `json:"custom,omitzero"`
	Extra  chatExtra   `json:"extra_content,omitzero"`
}

// chatArgs is the arguments of a call, JSON inside a string. Some servers send the object itself.
type chatArgs string

func (a *chatArgs) UnmarshalJSON(b []byte) error {
	switch jsontext.Value(b).Kind() {
	case 'n':
		*a = ""
	case '"':
		return json.Unmarshal(b, (*string)(a))
	default:
		*a = chatArgs(b)
	}

	return nil
}

// chatExtra is where Gemini puts the proof of a call.
type chatExtra struct {
	Google struct {
		Signature string `json:"thought_signature,omitzero"`
	} `json:"google,omitzero"`
}

// chatCustom is a call of a tool that takes free text.
type chatCustom struct {
	Name  string `json:"name"`
	Input string `json:"input"`
}

// chatProof is OpenRouter's reasoning_details entry, the one way a chat message carries
// the proof of its thinking.
type chatProof struct {
	Type      string `json:"type"` // reasoning.text | reasoning.summary | reasoning.encrypted
	Text      string `json:"text,omitzero"`
	Summary   string `json:"summary,omitzero"`
	Signature string `json:"signature,omitzero"`
	Data      string `json:"data,omitzero"`
	Format    string `json:"format,omitzero"`
	Index     int    `json:"index"`
}

var proofFormats = map[string]string{
	Messages: "anthropic-claude-v1", Responses: "openai-responses-v1",
}

// origin is the dialect a proof came from.
func (p chatProof) origin() string {
	for dialect, format := range proofFormats {
		if p.Format == format {
			return dialect
		}
	}

	return Chat
}

type chatPart struct {
	Type         string         `json:"type"`
	Text         string         `json:"text,omitzero"`
	Refusal      string         `json:"refusal,omitzero"`
	Thinking     jsontext.Value `json:"thinking,omitzero"` // Mistral's, in parts of its own
	ImageURL     *chatLink      `json:"image_url,omitzero"`
	VideoURL     *chatLink      `json:"video_url,omitzero"`
	InputAudio   *chatAudio     `json:"input_audio,omitzero"`
	File         *chatFile      `json:"file,omitzero"`
	CacheControl *cacheControl  `json:"cache_control,omitzero"`
}

type chatLink struct {
	URL    string `json:"url"`
	Detail string `json:"detail,omitzero"` // of an image
}

// UnmarshalJSON also takes a bare link, as Mistral's clients send it.
func (l *chatLink) UnmarshalJSON(b []byte) error {
	if l.URL = str(b); l.URL != "" {
		return nil
	}

	type link chatLink

	return json.Unmarshal(b, (*link)(l))
}

type chatAudio struct {
	Data   string `json:"data"`
	Format string `json:"format"`
}

type chatFile struct {
	FileData string `json:"file_data,omitzero"`
	FileID   string `json:"file_id,omitzero"`
	Filename string `json:"filename,omitzero"`
}

type chatTool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string         `json:"name"`
		Description string         `json:"description,omitzero"`
		Parameters  jsontext.Value `json:"parameters,omitzero"`
		Strict      *bool          `json:"strict,omitzero"`
	} `json:"function,omitzero"`
	Custom *struct {
		Name        string `json:"name"`
		Description string `json:"description,omitzero"`
		Format      struct {
			Grammar struct {
				Syntax     string `json:"syntax"`
				Definition string `json:"definition"`
			} `json:"grammar"`
		} `json:"format,omitzero"`
	} `json:"custom,omitzero"` // a tool that takes free text
	CacheControl *cacheControl `json:"cache_control,omitzero"`
}

type chatFormat struct {
	Type       string `json:"type"`
	JSONSchema *struct {
		Name   string         `json:"name"`
		Schema jsontext.Value `json:"schema,omitzero"`
		Strict *bool          `json:"strict,omitzero"`
	} `json:"json_schema,omitzero"`
}

// cacheControl is Anthropic's breakpoint, which OpenRouter also takes inside chat content.
type cacheControl struct {
	Type string `json:"type"`
	TTL  string `json:"ttl,omitzero"`
}

func cacheOf(c *cacheControl) string {
	switch {
	case c == nil:
		return ""
	case c.TTL == "1h":
		return "1h"
	}

	return "5m"
}

func cacheMark(cache string) *cacheControl {
	switch cache {
	case "":
		return nil
	case "1h":
		return &cacheControl{Type: "ephemeral", TTL: "1h"}
	}

	return &cacheControl{Type: "ephemeral"}
}

// take moves a field out of o into v, and reports whether it was there with a value.
func take(o *shallow.Object, key string, v any) bool {
	val := o.Get(key)
	o.Delete(key)

	return val != nil && val.Kind() != 'n' && json.Unmarshal(val, v) == nil
}

func (chatCodec) Parse(body []byte) (*Request, error) {
	o, err := shallow.Parse(body)
	if err != nil {
		return nil, errors.New("the body has to be a JSON object")
	}

	HoistTools(o)

	r := &Request{From: Chat}

	var (
		messages     []chatMessage
		modalities   []string
		tools        []chatTool
		choice, stop jsontext.Value
		format       chatFormat
		options      struct {
			IncludeUsage bool `json:"include_usage"`
		}
	)

	take(o, "model", &r.Model)

	if !take(o, "messages", &messages) {
		return nil, errors.New("messages has to be a list of messages")
	}

	if take(o, "modalities", &modalities) {
		for _, kind := range modalities {
			if kind != "text" {
				return nil, fmt.Errorf("the request asks for %s, and a translated answer holds only text", kind)
			}
		}
	}

	for _, m := range messages {
		if m.Audio != nil {
			return nil, errors.New("the conversation has a spoken answer that only its own upstream keeps: " +
				"send its transcript instead")
		}
	}

	take(o, "max_tokens", &r.MaxTokens)
	take(o, "max_completion_tokens", &r.MaxTokens)
	take(o, "temperature", &r.Temperature)
	take(o, "top_p", &r.TopP)
	take(o, "stream", &r.Stream)
	take(o, "user", &r.User)
	take(o, "prompt_cache_key", &r.CacheKey)
	take(o, "prompt_cache_retention", &r.CacheFor)
	take(o, "prompt_cache_options", &r.CacheOptions)
	take(o, "parallel_tool_calls", &r.Parallel)

	if take(o, "stream_options", &options) {
		r.WantsUsage = options.IncludeUsage
	}

	if take(o, "stop", &stop) {
		r.Stop = oneOrMany(stop)
	}

	if take(o, "response_format", &format) && format.Type != "text" {
		r.Format = &Format{}

		if s := format.JSONSchema; s != nil {
			r.Format = &Format{Name: s.Name, Schema: s.Schema, Strict: s.Strict}
		}
	}

	if take(o, "tools", &tools) {
		for _, t := range tools {
			f, c := t.Function, t.Custom

			switch {
			case t.Type == "function":
				r.Tools = append(r.Tools, Tool{Name: f.Name, Description: f.Description,
					Schema: f.Parameters, Strict: f.Strict, Cache: cacheOf(t.CacheControl)})
			case t.Type == "custom" && c != nil:
				g := c.Format.Grammar
				r.Tools = append(r.Tools, Tool{Name: c.Name, Custom: true,
					Description: grammar(c.Description, g.Syntax, g.Definition)})
			default:
				r.Notes = append(r.Notes, "dropped the "+t.Type+" tool, which only its own API has")
			}
		}
	}

	if take(o, "tool_choice", &choice) {
		type name struct {
			Name string `json:"name"`
		}

		var named struct {
			Function name `json:"function"`
			Custom   name `json:"custom"`
		}

		switch {
		case r.allow(choice):
		case json.Unmarshal(choice, &named) == nil && named.Function.Name+named.Custom.Name != "":
			r.Choice = Choice{Mode: "tool", Name: cmp.Or(named.Function.Name, named.Custom.Name)}
		default:
			r.Choice = Choice{Mode: str(choice)}
		}
	}

	for _, m := range messages {
		switch m.Role {
		case "system", "developer":
			blocks := chatBlocks(m.Content)
			if len(r.Messages) == 0 {
				r.System = append(r.System, blocks...)
			} else {
				r.Messages = append(r.Messages, Message{Role: "system", Name: m.Name, Blocks: blocks})
			}

		case "assistant":
			r.Messages = append(r.Messages, Message{Role: "assistant", Name: m.Name, Blocks: m.blocks()})

		case "tool", "function":
			said := chatBlocks(m.Content)
			result := Block{Kind: "result", Result: &Result{ID: m.ToolCallID, Blocks: said}}

			// A mark on the last part of a result is a mark on the result.
			if n := len(said); n > 0 {
				result.Cache, said[n-1].Cache = said[n-1].Cache, ""
			}

			r.addResult(result)

		default:
			said := chatBlocks(m.Content)
			r.Messages = append(r.Messages, Message{Role: "user", Name: m.Name, Blocks: said})
		}
	}

	r.Effort = effort.Read(o)
	r.Extra = o
	r.settle()

	return r, nil
}

// addResult adds the result of a tool call. Those that follow one another are one turn.
func (r *Request) addResult(result Block) {
	if n := len(r.Messages); n > 0 && r.Messages[n-1].isResults() {
		r.Messages[n-1].Blocks = append(r.Messages[n-1].Blocks, result)
		return
	}

	r.Messages = append(r.Messages, Message{Role: "user", Blocks: []Block{result}})
}

func (m Message) isResults() bool {
	return m.Role == "user" && len(m.Blocks) > 0 && m.Blocks[len(m.Blocks)-1].Kind == "result"
}

// oneOrMany reads a field that is a string or a list of them.
func oneOrMany(v jsontext.Value) []string {
	var many []string
	if json.Unmarshal(v, &many) != nil {
		many = []string{str(v)}
	}

	return many
}

// chatBlocks reads content: a string, or a list of parts.
func chatBlocks(content jsontext.Value) []Block {
	if s := str(content); s != "" {
		return []Block{text(s)}
	}

	var parts []chatPart
	_ = json.Unmarshal(content, &parts)

	var blocks []Block

	for _, p := range parts {
		b := Block{Kind: "text", Text: p.Text, Cache: cacheOf(p.CacheControl)}

		switch {
		case p.ImageURL != nil:
			b.Kind, b.Media = "image", mediaFrom(p.ImageURL.URL)
			b.Media.Detail = p.ImageURL.Detail

			if b.Media.isPDF() { // as Gemini is given one
				b.Kind = "file"
			}
		case p.VideoURL != nil:
			b.Kind, b.Media = "video", mediaFrom(p.VideoURL.URL)
		case p.InputAudio != nil:
			b.Kind, b.Media = "audio", &Media{MIME: "audio/" + p.InputAudio.Format, Data: p.InputAudio.Data}
		case p.File != nil:
			b.Kind, b.Media = "file", fileMedia(p.File.FileData, p.File.Filename, p.File.FileID)
		case p.Type == "refusal":
			b.Text = p.Refusal
		case p.Type != "text" && p.Type != "":
			continue
		}

		blocks = append(blocks, b)
	}

	return blocks
}

// thought is the thinking of a message, by whichever name the vendor gives it.
func (m chatMessage) thought() string {
	return cmp.Or(m.ReasoningContent, str(m.Reasoning), m.ReasoningText)
}

// blocks is an assistant message as thinking, then text, then tool calls.
func (m chatMessage) blocks() []Block {
	var blocks []Block

	said := m.thought()

	for _, p := range m.ReasoningDetails {
		origin := p.origin()

		switch {
		case p.Type == "reasoning.encrypted" && origin == Messages:
			blocks = append(blocks, Block{Kind: "redacted", Text: p.Data, Origin: origin})
		case p.Type == "reasoning.encrypted":
			blocks = append(blocks, Block{Kind: "thinking", Text: said, Signature: p.Data, Origin: origin})
			said = ""
		case p.Type == "reasoning.text":
			blocks = append(blocks, Block{
				Kind: "thinking", Text: cmp.Or(p.Text, said), Signature: p.Signature, Origin: origin,
			})
			said = ""
		}
	}

	if said != "" {
		blocks = append(blocks, Block{Kind: "thinking", Text: said, Origin: Chat})
	}

	blocks = append(blocks, chatBlocks(m.Content)...)
	if m.Refusal != "" && str(m.Content) == "" {
		blocks = append(blocks, Block{Kind: "text", Text: m.Refusal})
	}

	for _, c := range m.ToolCalls {
		args := jsontext.Value(c.Function.Arguments)
		if !args.IsValid() || args.Kind() != '{' {
			args = jsontext.Value("{}")
		}

		call := &Call{ID: c.ID, Name: c.Function.Name, Args: args}
		if c.Custom != nil {
			call.Name, call.Args = c.Custom.Name, raw(map[string]string{"input": c.Custom.Input})
		}

		if s := c.Extra.Google.Signature; s != "" {
			blocks = append(blocks, Block{Kind: "thinking", Signature: s, Origin: Google})
		}

		blocks = append(blocks, Block{Kind: "call", Call: call})
	}

	return blocks
}

type chatBody struct {
	Model               string         `json:"model"`
	Messages            []chatMessage  `json:"messages"`
	Tools               []chatTool     `json:"tools,omitempty"`
	ToolChoice          any            `json:"tool_choice,omitzero"`
	ParallelToolCalls   *bool          `json:"parallel_tool_calls,omitzero"`
	MaxTokens           int            `json:"max_tokens,omitzero"`
	MaxCompletionTokens int            `json:"max_completion_tokens,omitzero"`
	Temperature         *float64       `json:"temperature,omitzero"`
	TopP                *float64       `json:"top_p,omitzero"`
	Stop                []string       `json:"stop,omitempty"`
	Stream              bool           `json:"stream,omitzero"`
	StreamOptions       *streamOptions `json:"stream_options,omitzero"`
	ResponseFormat      *chatFormat    `json:"response_format,omitzero"`
	User                string         `json:"user,omitzero"`
	PromptCacheKey      string         `json:"prompt_cache_key,omitzero"`
	CacheRetention      string         `json:"prompt_cache_retention,omitzero"`
	CacheOptions        jsontext.Value `json:"prompt_cache_options,omitzero"`
}

type streamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

func (chatCodec) Render(r *Request, o Options) ([]byte, error) {
	if r.Several() {
		return nil, errSeveral
	}

	if err := r.foreign("OpenAI"); err != nil {
		return nil, err
	}

	// Chat takes an upload only as a file, and a file mostly only as data or an upload.
	for _, b := range r.attached() {
		switch m := b.Media; {
		case b.Kind == "image" && m.FileID != "":
			return nil, errors.New("chat takes an image as a link or as data, not by its file_id")
		case b.Kind == "file" && m.FileID == "" && m.Data == "" && !o.Links:
			return nil, errors.New("chat takes a file as data or by its file_id, not as a link")
		}
	}

	body := chatBody{
		Model:             o.Model,
		ParallelToolCalls: r.Parallel,
		Temperature:       r.Temperature,
		TopP:              r.TopP,
		Stop:              r.Stop,
		Stream:            r.Stream,
		User:              r.User,
		PromptCacheKey:    cacheKey(r, o),
		CacheRetention:    r.CacheFor,
		CacheOptions:      r.CacheOptions,
	}

	if o.Compat.MaxTokens == "max_completion_tokens" {
		body.MaxCompletionTokens = r.MaxTokens
	} else {
		body.MaxTokens = r.MaxTokens
	}

	if r.Stream && !o.Compat.NoStreamUsage {
		body.StreamOptions = &streamOptions{IncludeUsage: true}
	}

	if len(r.System) > 0 {
		body.Messages = append(body.Messages, chatMessage{
			Role: "system", Content: chatContent(r.System, o.Compat.CacheControl),
		})
	}

	for _, m := range r.Messages {
		body.Messages = append(body.Messages, chatTurn(m, o)...)
	}

	for _, t := range r.Tools {
		tool := chatTool{Type: "function"}
		tool.Function.Name, tool.Function.Description = shortName(t.Name), t.Description
		tool.Function.Parameters, tool.Function.Strict = t.Parameters(), t.Strict

		if o.Compat.CacheControl {
			tool.CacheControl = cacheMark(t.Cache)
		}

		body.Tools = append(body.Tools, tool)
	}

	switch r.Choice.Mode {
	case "":
	case "tool":
		named := fmt.Sprintf(`{"type":"function","function":{"name":%s}}`, raw(shortName(r.Choice.Name)))
		body.ToolChoice = jsontext.Value(named)
	default:
		body.ToolChoice = r.Choice.Mode
	}

	if f := r.Format; f != nil {
		body.ResponseFormat = &chatFormat{Type: "json_object"}

		if f.Schema != nil {
			body.ResponseFormat.Type = "json_schema"
			body.ResponseFormat.JSONSchema = &struct {
				Name   string         `json:"name"`
				Schema jsontext.Value `json:"schema,omitzero"`
				Strict *bool          `json:"strict,omitzero"`
			}{cmp.Or(f.Name, "answer"), f.Schema, f.Strict}
		}
	}

	return withExtra(raw(body), r, Chat), nil
}

// withExtra lays the fields a request had beyond the known ones back over a body of the
// dialect they came in.
func withExtra(body jsontext.Value, r *Request, dialect string) []byte {
	if r.From != dialect || r.Extra == nil || len(r.Extra.Keys()) == 0 {
		return body
	}

	o, _ := shallow.Parse(body)
	for _, key := range r.Extra.Keys() {
		o.Set(key, r.Extra.Get(key))
	}

	return o.Bytes()
}

// chatTurn is one turn as chat messages: a user turn's tool results become tool messages,
// and whatever else it holds follows them as the user's own.
func chatTurn(m Message, o Options) []chatMessage {
	if m.Role == "assistant" {
		said := chatAssistant(m, o)

		// Stopped while it was still thinking: DeepSeek and Kimi refuse a reply with nothing in it.
		if c := string(said.Content); len(said.ToolCalls) == 0 && (c == "null" || c == `""`) {
			return nil
		}

		return []chatMessage{said}
	}

	var (
		out  []chatMessage
		rest []Block
	)

	for _, b := range m.Blocks {
		if b.Kind != "result" {
			rest = append(rest, b)
			continue
		}

		id := shortID(b.Result.ID)

		said, only := plain(b.Result.Said())
		if !only && said == "" {
			said = "What it returned follows, marked " + id + "."
		}

		content := raw(said)

		if o.Compat.CacheControl && b.Cache != "" && said != "" {
			content = raw([]chatPart{{Type: "text", Text: said, CacheControl: cacheMark(b.Cache)}})
		}

		out = append(out, chatMessage{
			Role: "tool", ToolCallID: id, Content: content,
		})

		// A tool message is text. What else a tool returned goes to the model as the user's.
		if !only {
			rest = append(rest, text("Returned by the tool call "+id+":"))
			for _, inner := range b.Result.Blocks {
				if inner.Kind != "text" {
					rest = append(rest, inner)
				}
			}
		}
	}

	if len(rest) > 0 {
		said := chatContent(rest, o.Compat.CacheControl)
		out = append(out, chatMessage{Role: m.Role, Name: m.Name, Content: said})
	}

	return out
}

func chatAssistant(m Message, o Options) chatMessage {
	out := chatMessage{Role: "assistant", Name: m.Name}

	var (
		said, thought []string
		sign          chatExtra // the proof of the call to come
	)

	for _, b := range m.Blocks {
		switch b.Kind {
		case "text":
			said = append(said, b.Text)
		case "thinking":
			if b.Text != "" {
				thought = append(thought, b.Text)
			}

			if b.Origin == Google {
				sign.Google.Signature = b.Signature
			}
		case "call":
			call := chatCall{ID: shortID(b.Call.ID), Type: "function", Extra: sign}
			sign = chatExtra{}
			call.Function.Name = shortName(b.Call.Name)
			call.Function.Arguments = chatArgs(b.Call.Args)
			out.ToolCalls = append(out.ToolCalls, call)
		}
	}

	out.Content = raw(strings.Join(said, ""))
	if len(said) == 0 {
		out.Content = jsontext.Value("null")
	}

	if o.Compat.ReplayReasoning {
		out.ReasoningContent = strings.Join(thought, "\n\n")
	}

	return out
}

// chatContent is blocks as a string when they are only text, and as parts otherwise.
func chatContent(blocks []Block, cacheControl bool) jsontext.Value {
	marked := false
	for _, b := range blocks {
		marked = marked || b.Cache != ""
	}

	if said, only := plain(blocks); only && !(marked && cacheControl) {
		return raw(said)
	}

	var parts []chatPart

	for _, b := range blocks {
		p := chatPart{Type: "text", Text: b.Text}

		switch b.Kind {
		case "image":
			p = chatPart{Type: "image_url", ImageURL: &chatLink{b.Media.dataURL(), b.Media.Detail}}
		case "video":
			p = chatPart{Type: "video_url", VideoURL: &chatLink{URL: b.Media.dataURL()}}
		case "audio":
			_, format, _ := strings.Cut(b.Media.MIME, "/")
			p = chatPart{Type: "input_audio", InputAudio: &chatAudio{b.Media.Data, audioFormat(format)}}
		case "file":
			file := &chatFile{b.Media.dataURL(), b.Media.FileID, b.Media.filename()}
			if b.Media.URL != "" {
				file.Filename = cmp.Or(file.Filename, "document.pdf")
			}

			p = chatPart{Type: "file", File: file}

			// Chat takes a file only as a PDF: one of words is given as them.
			if s, ok := b.Media.titled(); ok {
				p = chatPart{Type: "text", Text: s}
			}
		case "text":
			if b.Text == "" {
				continue
			}
		default:
			continue
		}

		if cacheControl {
			p.CacheControl = cacheMark(b.Cache)
		}

		parts = append(parts, p)
	}

	return raw(parts)
}

func audioFormat(subtype string) string {
	switch subtype {
	case "mpeg":
		return "mp3"
	case "x-wav", "wave":
		return "wav"
	}

	return subtype
}
