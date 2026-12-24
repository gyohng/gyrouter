package dialect

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/gyohng/gyrouter/internal/effort"
	"github.com/gyohng/gyrouter/internal/shallow"
)

// messagesCodec is Anthropic Messages.
type messagesCodec struct{}

type messagesBody struct {
	Model         string            `json:"model"`
	MaxTokens     int               `json:"max_tokens"`
	System        jsontext.Value    `json:"system,omitzero"` // text or blocks
	Messages      []messagesMessage `json:"messages"`
	Tools         []messagesTool    `json:"tools,omitempty"`
	ToolChoice    *messagesChoice   `json:"tool_choice,omitzero"`
	Temperature   *float64          `json:"temperature,omitzero"`
	TopP          *float64          `json:"top_p,omitzero"`
	TopK          *int              `json:"top_k,omitzero"`
	StopSequences []string          `json:"stop_sequences,omitempty"`
	Stream        bool              `json:"stream,omitzero"`
	OutputConfig  *messagesOutput   `json:"output_config,omitzero"`
}

type messagesMessage struct {
	Role    string         `json:"role"`
	Content jsontext.Value `json:"content"` // text or blocks

	ClearAt string `json:"clear_at,omitzero"` // when a system message stops holding
}

// messagesBlock is a content block of any type; each type uses its own few fields.
type messagesBlock struct {
	Type string `json:"type"`
	Text string `json:"text,omitzero"`

	Source  *messagesSource `json:"source,omitzero"` // image, document
	Title   string          `json:"title,omitzero"`
	Context string          `json:"context,omitzero"`

	Thinking  *string `json:"thinking,omitzero"` // sent even empty, as an omitted thinking is
	Signature string  `json:"signature,omitzero"`
	Data      string  `json:"data,omitzero"` // redacted_thinking

	ID    string         `json:"id,omitzero"` // tool_use
	Name  string         `json:"name,omitzero"`
	Input jsontext.Value `json:"input,omitzero"`

	ToolUseID string         `json:"tool_use_id,omitzero"` // tool_result
	Content   jsontext.Value `json:"content,omitzero"`     // text or blocks
	IsError   bool           `json:"is_error,omitzero"`
	ToolName  string         `json:"tool_name,omitzero"` // tool_reference

	CacheControl *cacheControl `json:"cache_control,omitzero"`

	Tool *messagesToolChange `json:"tool,omitzero"` // tool_addition, tool_removal
}

// messagesToolChange is the tool a later message offers or withdraws: by name, or defined.
type messagesToolChange struct {
	Name       string        `json:"name"`
	Definition *messagesTool `json:"definition"`
}

type messagesSource struct {
	Type      string         `json:"type"` // base64 | url | text | file | content
	MediaType string         `json:"media_type,omitzero"`
	Data      string         `json:"data,omitzero"`
	URL       string         `json:"url,omitzero"`
	FileID    string         `json:"file_id,omitzero"`
	Content   jsontext.Value `json:"content,omitzero"` // the client's own blocks
}

// UnmarshalJSON also takes the source of a search result, which is only its link.
func (s *messagesSource) UnmarshalJSON(b []byte) error {
	if link := str(b); link != "" {
		s.URL = link
		return nil
	}

	type source messagesSource

	return json.Unmarshal(b, (*source)(s))
}

type messagesTool struct {
	Type         string         `json:"type,omitzero"`
	Name         string         `json:"name"`
	Description  string         `json:"description,omitzero"`
	InputSchema  jsontext.Value `json:"input_schema"`
	CacheControl *cacheControl  `json:"cache_control,omitzero"`
}

type messagesChoice struct {
	Type            string `json:"type"` // auto | any | tool | none
	Name            string `json:"name,omitzero"`
	DisableParallel bool   `json:"disable_parallel_tool_use,omitzero"`
}

type messagesOutput struct {
	Format *messagesFormat `json:"format,omitzero"`
}

type messagesFormat struct {
	Type   string         `json:"type"`
	Schema jsontext.Value `json:"schema,omitzero"`
}

func (messagesCodec) Parse(body []byte) (*Request, error) {
	o, err := shallow.Parse(body)
	if err != nil {
		return nil, errors.New("the body has to be a JSON object")
	}

	// A continued thread sends only what is new; the rest is where Anthropic keeps it. The word
	// thread tells a client to send it whole.
	if thread, err := shallow.Parse(o.Get("thread")); err == nil && thread.Text("type") == "continue" {
		return nil, errors.New("thread: the request continues a conversation the upstream stored, " +
			"and this model's upstream stores none: send the conversation itself")
	}

	r := &Request{From: Messages}

	var (
		messages []messagesMessage
		tools    []messagesTool
		choice   messagesChoice
		output   messagesOutput
		system   jsontext.Value
	)

	take(o, "model", &r.Model)
	r.Effort = effort.Read(o) // before the messages are taken: a change of level sits in them

	if !take(o, "messages", &messages) {
		return nil, errors.New("messages has to be a list of messages")
	}

	take(o, "max_tokens", &r.MaxTokens)
	take(o, "temperature", &r.Temperature)
	take(o, "top_p", &r.TopP)
	take(o, "top_k", &r.TopK)
	take(o, "stop_sequences", &r.Stop)
	take(o, "stream", &r.Stream)

	if take(o, "system", &system) {
		r.System = messagesBlocks(system, r)
	}

	// output_config also holds the effort, which is not this function's to read.
	if json.Unmarshal(o.Get("output_config"), &output) == nil && output.Format != nil {
		r.Format = &Format{Schema: output.Format.Schema}
	}

	if take(o, "tools", &tools) {
		for _, t := range tools {
			t.offer(r)
		}
	}

	if take(o, "tool_choice", &choice) {
		modes := map[string]string{"auto": "auto", "any": "required", "tool": "tool", "none": "none"}
		r.Choice = Choice{Mode: modes[choice.Type], Name: choice.Name}

		if choice.DisableParallel {
			r.Parallel = new(bool)
		}
	}

	ofUser := func(m messagesMessage) bool { return m.Role == "user" }

	for i, m := range messages {
		if m.ClearAt == "next_user_message" && slices.ContainsFunc(messages[i:], ofUser) {
			continue
		}

		blocks := messagesBlocks(m.Content, r)
		if m.Role == "system" && len(blocks) == 0 { // it only changed the tools or the effort
			continue
		}

		r.Messages = append(r.Messages, Message{Role: m.Role, Blocks: blocks})
	}

	r.Tools = slices.DeleteFunc(r.Tools, func(t Tool) bool { return t.withdrawn })

	r.Extra = o
	r.settle()

	return r, nil
}

func (t *messagesTool) offer(r *Request) {
	if t.Type != "" && t.Type != "custom" {
		r.Notes = append(r.Notes, "dropped the "+t.Type+" tool, which only its own API has")
		return
	}

	r.offer(Tool{
		Name: t.Name, Description: t.Description, Schema: t.InputSchema,
		Cache: cacheOf(t.CacheControl),
	})
}

// apply offers or withdraws a tool from here on. Elsewhere the tools are one list, so what
// stands at the end is what is sent.
func (c *messagesToolChange) apply(r *Request, withdrawn bool) {
	if c == nil {
		return
	}

	if c.Definition != nil {
		c.Definition.offer(r)
		return
	}

	for i := range r.Tools {
		if r.Tools[i].Name == c.Name {
			r.Tools[i].withdrawn = withdrawn
		}
	}
}

// messagesBlocks reads content: a string, or a list of blocks.
func messagesBlocks(content jsontext.Value, r *Request) []Block {
	if s := str(content); s != "" {
		return []Block{text(s)}
	}

	var wire []messagesBlock
	_ = json.Unmarshal(content, &wire)

	var blocks []Block

	for _, w := range wire {
		b := Block{Kind: w.Type, Text: w.Text, Cache: cacheOf(w.CacheControl)}

		switch w.Type {
		case "text":
		case "image":
			b.Media = w.Source.media()
		case "document":
			blocks = append(blocks, w.document(r)...)
			continue
		case "search_result":
			said, _ := plain(messagesBlocks(w.Content, r))
			head := strings.TrimSpace(w.Title + "\n" + w.Source.media().URL)
			b.Kind, b.Text = "text", head+"\n\n"+said
		case "compaction": // the summary of all that came before
			if b.Kind, b.Text = "text", str(w.Content); b.Text == "" {
				continue
			}
		case "tool_addition", "tool_removal":
			w.Tool.apply(r, w.Type == "tool_removal")
			continue
		case "tool_reference": // what Claude Code's own search for tools found
			b.Kind, b.Text = "text", "The tool "+w.ToolName+" is ready to be called."
		case "thinking":
			b.Text = w.thought()
			b.Signature, b.Origin = unproof(w.Signature, Messages)
		case "redacted_thinking":
			b.Kind, b.Text, b.Origin = "redacted", w.Data, Messages
		case "tool_use":
			b.Kind, b.Call = "call", &Call{ID: w.ID, Name: w.Name, Args: w.Input}
		case "tool_result":
			b.Kind = "result"
			b.Result = &Result{ID: w.ToolUseID, Blocks: messagesBlocks(w.Content, r), IsError: w.IsError}
		default:
			r.Notes = append(r.Notes, "dropped a "+w.Type+" block, which only its own API has")
			continue
		}

		blocks = append(blocks, b)
	}

	return blocks
}

// document is a document's file, or the words it was given as, after its title and context
// where only words can carry them.
func (w *messagesBlock) document(r *Request) []Block {
	var blocks []Block

	src, about := cmp.Or(w.Source, &messagesSource{}), w.Context
	if src.Type == "text" || src.Type == "content" {
		about = strings.TrimSpace(w.Title + "\n" + about)
	}

	if about != "" {
		blocks = append(blocks, text(about))
	}

	switch src.Type {
	case "text":
		return append(blocks, Block{Kind: "text", Text: src.Data, Cache: cacheOf(w.CacheControl)})
	case "content":
		return append(blocks, messagesBlocks(src.Content, r)...)
	}

	b := Block{Kind: "file", Media: src.media(), Cache: cacheOf(w.CacheControl)}
	b.Media.Name = w.Title

	return append(blocks, b)
}

func (s *messagesSource) media() *Media {
	if s == nil {
		return &Media{}
	}

	m := &Media{URL: s.URL, MIME: s.MediaType, Data: s.Data, FileID: s.FileID}
	if m.FileID != "" {
		m.Vendor = "Anthropic"
	}

	return m
}

func sourceOf(m *Media) *messagesSource {
	if m.FileID != "" {
		return &messagesSource{Type: "file", FileID: m.FileID}
	}

	if m.Data == "" {
		return &messagesSource{Type: "url", URL: m.URL}
	}

	// Anthropic takes plain text as words; base64 is for PDFs and images.
	if s, ok := m.Words(); ok {
		return &messagesSource{Type: "text", MediaType: "text/plain", Data: s}
	}

	return &messagesSource{Type: "base64", MediaType: m.MIME, Data: m.Data}
}

func (messagesCodec) Render(r *Request, o Options) ([]byte, error) {
	if r.Several() {
		return nil, errSeveral
	}

	if err := r.foreign("Anthropic"); err != nil {
		return nil, err
	}

	body := messagesBody{
		Model:         o.Model,
		MaxTokens:     cmp.Or(r.MaxTokens, o.MaxOutput, 32000),
		Temperature:   r.Temperature,
		TopP:          r.TopP,
		TopK:          r.TopK,
		StopSequences: r.Stop,
		Stream:        r.Stream,
	}

	system := r.System

	if f := r.Format; f != nil && f.Schema != nil {
		format := &messagesFormat{Type: "json_schema", Schema: f.Schema}
		body.OutputConfig = &messagesOutput{Format: format}
	} else if f != nil {
		system = append(slices.Clip(system), text("Answer with one JSON object and nothing else."))
	}

	blocks, err := messagesContent(system)
	if err != nil {
		return nil, err
	}

	turns, err := messagesTurns(r.Messages)
	if err != nil {
		return nil, err
	}

	for _, t := range r.Tools {
		body.Tools = append(body.Tools, messagesTool{
			Name: t.Name, Description: t.Description, InputSchema: t.Parameters(),
			CacheControl: cacheMark(t.Cache),
		})
	}

	// Anthropic caches only up to where it is told. A request that says nowhere — it came
	// from a dialect that caches by itself — is marked at the three ends that hold still
	// from turn to turn: the system text, the tools, and what the user said last.
	if !o.Compat.NoAutoCache && !r.marked() {
		mark := cacheMark(cmp.Or(o.Compat.CacheTTL, "5m"))

		if n := len(blocks); n > 0 {
			blocks[n-1].CacheControl = mark
		}

		if n := len(body.Tools); n > 0 {
			body.Tools[n-1].CacheControl = mark
		}

		if n := len(turns); n > 0 && turns[n-1].role == "user" {
			said := turns[n-1].blocks
			said[len(said)-1].CacheControl = mark
		}
	}

	if len(blocks) > 0 {
		body.System = raw(blocks)
	}

	for _, t := range turns {
		body.Messages = append(body.Messages, messagesMessage{Role: t.role, Content: raw(t.blocks)})
	}

	modes := map[string]string{"auto": "auto", "required": "any", "tool": "tool", "none": "none"}
	serial := r.Parallel != nil && !*r.Parallel

	if r.Choice.Mode != "" || serial && len(r.Tools) > 0 {
		body.ToolChoice = &messagesChoice{
			Type: cmp.Or(modes[r.Choice.Mode], "auto"), Name: r.Choice.Name,
			DisableParallel: serial && r.Choice.Mode != "none",
		}
	}

	return withExtra(raw(body), r, Messages), nil
}

type messagesTurn struct {
	role   string
	blocks []messagesBlock
}

// messagesTurns lays a conversation out the way Messages insists on: turns alternating,
// and a tool's result before anything else the user says.
func messagesTurns(messages []Message) ([]messagesTurn, error) {
	var turns []messagesTurn

	for _, m := range messages {
		role := m.Role
		if role == "system" {
			role = "user" // Messages has no system turn inside a conversation
		}

		blocks, err := messagesContent(m.Spoken())
		if err != nil {
			return nil, err
		}

		if n := len(turns); n > 0 && turns[n-1].role == role {
			turns[n-1].blocks = append(turns[n-1].blocks, blocks...)
		} else if len(blocks) > 0 {
			turns = append(turns, messagesTurn{role, blocks})
		}
	}

	for _, t := range turns {
		slices.SortStableFunc(t.blocks, func(a, b messagesBlock) int {
			return cmp.Compare(btoi(b.Type == "tool_result"), btoi(a.Type == "tool_result"))
		})
	}

	return turns, nil
}

func btoi(b bool) int {
	if b {
		return 1
	}

	return 0
}

func (b messagesBlock) thought() string {
	if b.Thinking == nil {
		return ""
	}

	return *b.Thinking
}

// messagesContent is blocks as Messages writes them. Thinking goes only with a proof
// Anthropic issued; without one it would be rejected.
func messagesContent(blocks []Block) ([]messagesBlock, error) {
	var out []messagesBlock

	for _, b := range blocks {
		w := messagesBlock{Type: b.Kind, CacheControl: cacheMark(b.Cache)}

		switch b.Kind {
		case "text":
			if w.Text = b.Text; strings.TrimSpace(b.Text) == "" { // it takes no blank text
				continue
			}

		case "image":
			w.Source = sourceOf(b.Media)

		case "file":
			w.Type, w.Source, w.Title = "document", sourceOf(b.Media), b.Media.Name

		case "thinking":
			if b.Origin != Messages || b.Signature == "" {
				continue
			}

			w.Thinking, w.Signature = &b.Text, b.Signature

		case "redacted":
			if b.Origin != Messages {
				continue
			}

			w.Type, w.Data = "redacted_thinking", b.Text

		case "call":
			w.Type, w.ID, w.Name = "tool_use", plainID(b.Call.ID), b.Call.Name
			w.Input = jsontext.Value(cmp.Or(string(b.Call.Args), "{}"))

		case "result":
			inner, err := messagesContent(b.Result.Blocks)
			if err != nil {
				return nil, err
			}

			w.Type, w.ToolUseID, w.IsError = "tool_result", plainID(b.Result.ID), b.Result.IsError
			w.Content = raw(inner)

			if said, only := plain(b.Result.Blocks); only {
				w.Content = raw(said)
			}

		default:
			return nil, fmt.Errorf("messages cannot carry %s", b.Kind)
		}

		out = append(out, w)
	}

	return out, nil
}
